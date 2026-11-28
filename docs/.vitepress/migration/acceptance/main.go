// 开发验收工具只读取并检查浏览器导出的库；所有写入在临时副本中完成。
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	gormadapter "github.com/casbin/gorm-adapter/v3"
	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func main() {
	input := flag.String("db", "", "actual exported database")
	fixture := flag.Bool("fixture", false, "check the public synthetic fixture password and expected counts")
	flag.Parse()
	if *input == "" {
		must(fmt.Errorf("-db is required"))
	}
	raw, err := os.ReadFile(*input)
	must(err)
	temp, err := os.MkdirTemp("", "frpp-db-acceptance-")
	must(err)
	defer os.RemoveAll(temp)
	path := filepath.Join(temp, "check.db")
	must(os.WriteFile(path, raw, 0600))
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(err)
	connection, err := db.DB()
	must(err)
	defer connection.Close()
	connection.SetMaxOpenConns(1)
	must(db.Exec("PRAGMA foreign_keys=ON").Error)
	var integrity string
	must(db.Raw("PRAGMA integrity_check").Scan(&integrity).Error)
	if integrity != "ok" {
		must(fmt.Errorf("integrity check failed"))
	}
	var foreignKeys []map[string]any
	must(db.Raw("PRAGMA foreign_key_check").Scan(&foreignKeys).Error)
	if len(foreignKeys) > 0 {
		must(fmt.Errorf("foreign key check failed"))
	}
	var users []*models.User
	must(db.Find(&users).Error)
	if *fixture {
		for _, u := range users {
			must(bcrypt.CompareHashAndPassword([]byte(u.Password), []byte("migration-fixture-password")))
		}
	}
	var agents []*models.Agent
	must(db.Find(&agents).Error)
	for _, a := range agents {
		if a.AgentID == "" || a.Secret == "" || a.Version != 1 || a.OwnerUserID == 0 {
			must(fmt.Errorf("invalid Agent identity"))
		}
	}
	var servers []*models.FRPServer
	must(db.Find(&servers).Error)
	for _, s := range servers {
		must(s.Validate())
		validation := frpconfig.ValidateServer(s.ServerConfig.Data())
		if s.ConfigMode == models.FRPConfigModeRaw {
			_, validation = frpconfig.ParseServerRaw(s.RawConfig)
		}
		if !validation.Valid {
			must(fmt.Errorf("server config validation failed for %s", s.FRPServerID))
		}
	}
	var clients []*models.FRPClient
	must(db.Find(&clients).Error)
	for _, c := range clients {
		must(c.Validate())
		var proxies []*models.FRPClientProxy
		must(db.Where("frp_client_id = ?", c.FRPClientID).Find(&proxies).Error)
		var visitors []*models.FRPClientVisitor
		must(db.Where("frp_client_id = ?", c.FRPClientID).Find(&visitors).Error)
		for _, p := range proxies {
			if p.TypedConfig.Data().Name() != p.Name || p.TypedConfig.Data().Type() != p.ProxyType {
				must(fmt.Errorf("proxy identity differs from typed config"))
			}
		}
		_, err := frpconfig.ClientConfigFromModels(c, proxies, visitors)
		must(err)
		_, err = frpconfig.ClientRuntimeConfigFromModels(c, proxies, visitors)
		must(err)
	}
	var workers []*models.Worker
	must(db.Preload("Agents").Find(&workers).Error)
	for _, w := range workers {
		if w.Version != 1 || w.Socket.Data == nil || w.Socket.Data.GetAddress() == "" {
			must(fmt.Errorf("invalid worker"))
		}
	}
	var networks []*models.Network
	must(db.Find(&networks).Error)
	for _, n := range networks {
		_, err = netip.ParsePrefix(n.CIDR)
		must(err)
	}
	var wireguards []*models.WireGuard
	must(db.Find(&wireguards).Error)
	for _, w := range wireguards {
		_, err = wgtypes.ParseKey(w.PrivateKey)
		must(err)
		_, err = netip.ParsePrefix(w.LocalAddress)
		must(err)
		if w.AgentID == nil || w.UUID == "" {
			must(fmt.Errorf("unbound WireGuard member"))
		}
	}
	var endpoints []*models.Endpoint
	must(db.Find(&endpoints).Error)
	var links []*models.WireGuardLink
	must(db.Find(&links).Error)
	var groups []*models.UserGroup
	must(db.Preload("Users").Find(&groups).Error)
	var before []map[string]any
	must(db.Raw("SELECT type,name,sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY type,name").Scan(&before).Error)
	manager := models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	manager.Init()
	_, err = gormadapter.NewAdapterByDB(db)
	must(err)
	var after []map[string]any
	must(db.Raw("SELECT type,name,sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY type,name").Scan(&after).Error)
	b, _ := json.Marshal(before)
	a, _ := json.Marshal(after)
	if !bytes.Equal(a, b) {
		must(fmt.Errorf("normal initialization changed the exported database schema"))
	}
	var maxUser, maxWG uint
	must(db.Raw("SELECT max(user_id) FROM users").Scan(&maxUser).Error)
	must(db.Raw("SELECT max(id) FROM wireguards").Scan(&maxWG).Error)
	must(db.Exec("INSERT INTO users(user_name,email) VALUES('acceptance-new','acceptance@example.invalid')").Error)
	var nextUser uint
	must(db.Raw("SELECT max(user_id) FROM users").Scan(&nextUser).Error)
	if nextUser <= maxUser {
		must(fmt.Errorf("user autoincrement collision"))
	}
	must(db.Exec("INSERT INTO wireguards(name,display_name) VALUES('wg-test','acceptance-new')").Error)
	var nextWG uint
	must(db.Raw("SELECT max(id) FROM wireguards").Scan(&nextWG).Error)
	if nextWG <= maxWG {
		must(fmt.Errorf("WireGuard autoincrement collision"))
	}
	counts := map[string]int{"users": len(users), "agents": len(agents), "frp_clients": len(clients), "frp_servers": len(servers), "workers": len(workers), "groups": len(groups), "networks": len(networks), "wireguards": len(wireguards), "endpoints": len(endpoints), "links": len(links)}
	if *fixture && (counts["users"] != 2 || counts["agents"] != 5 || counts["frp_clients"] != 4 || counts["frp_servers"] != 2 || counts["wireguards"] != 2) {
		must(fmt.Errorf("unexpected fixture counts"))
	}
	output, _ := json.Marshal(counts)
	fmt.Println("GORM/config/integrity/schema/autoincrement checks passed:", string(output))
}
