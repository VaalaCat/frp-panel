package models_test

import (
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/glebarez/sqlite"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Agent 无反向外键；WireGuard 和 Endpoint 的 agent_id 指向真实 Agent。
func TestAutoMigrate_CleanForeignKeyGraph(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)

	// 与 models/db.go dbManagerImpl.Init() 相同的迁移顺序;不复用 Init() 本身是因为它在失败时
	// logger.Fatalf -> os.Exit,测试里要的是可断言的 error。
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	require.NoError(t, db.AutoMigrate(&models.User{}))
	require.NoError(t, db.AutoMigrate(&models.Cert{}))
	require.NoError(t, db.AutoMigrate(&models.Worker{}))
	require.NoError(t, db.AutoMigrate(&models.UserGroup{}))
	require.NoError(t, db.AutoMigrate(&models.WireGuard{}))
	require.NoError(t, db.AutoMigrate(&models.Network{}))
	require.NoError(t, db.AutoMigrate(&models.Endpoint{}))
	require.NoError(t, db.AutoMigrate(&models.WireGuardLink{}))
	require.NoError(t, db.AutoMigrate(&models.WGRouteEvent{}))

	var agentFKs []map[string]any
	require.NoError(t, db.Raw("PRAGMA foreign_key_list(agents)").Scan(&agentFKs).Error)
	assert.Empty(t, agentFKs, "agents 表不应有反向外键")

	assertHasAgentIDFK := func(table string) {
		var fks []map[string]any
		require.NoError(t, db.Raw("PRAGMA foreign_key_list("+table+")").Scan(&fks).Error)
		found := false
		for _, fk := range fks {
			if fmtStr(fk["from"]) == "agent_id" && fmtStr(fk["table"]) == "agents" && fmtStr(fk["to"]) == "agent_id" {
				found = true
			}
		}
		assert.True(t, found, "%s 应有一条 agent_id -> agents.agent_id 的正向外键, got %+v", table, fks)
	}
	assertHasAgentIDFK("wireguards")
	assertHasAgentIDFK("endpoints")

	// Agent、Network 和引用两者的 managed WireGuard 能成功插入。
	require.NoError(t, db.Create(&models.Agent{
		AgentID: "c1", Secret: "s1",
	}).Error)
	require.NoError(t, db.Create(&models.Network{NetworkEntity: &models.NetworkEntity{
		Name: "n1", CIDR: "10.0.0.0/24",
	}}).Error)

	net := &models.Network{}
	require.NoError(t, db.Where("name = ?", "n1").First(net).Error)

	require.NoError(t, db.Create(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "wg1", DisplayName: "wg1", AgentID: lo.ToPtr("c1"), NetworkID: net.ID, LocalAddress: "10.0.0.1/32",
	}}).Error, "managed wireguard referencing an existing agent must insert cleanly")

}

// TestAutoMigrate_AccessPointSelfReferenceFK 锁定 D-ap 的 DB 层兜底:access_point_wg_id 是
// wireguards 表的自引用外键,指向不存在的行必须被拒绝;managed 成员(NULL)插入不受影响。
func TestAutoMigrate_AccessPointSelfReferenceFK(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.Network{}, &models.WireGuard{}))

	require.NoError(t, db.Create(&models.Network{NetworkEntity: &models.NetworkEntity{Name: "n1", CIDR: "10.0.0.0/24"}}).Error)
	net := &models.Network{}
	require.NoError(t, db.Where("name = ?", "n1").First(net).Error)

	require.NoError(t, db.Create(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "managed1", DisplayName: "managed1", NetworkID: net.ID, LocalAddress: "10.0.0.1/32",
	}}).Error, "managed member with nil AccessPointWGID must insert cleanly")

	bogusAP := uint(9999)
	err = db.Create(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "ext1", DisplayName: "ext1", NetworkID: net.ID, LocalAddress: "10.0.0.2/32", AccessPointWGID: &bogusAP,
	}}).Error
	assert.Error(t, err, "AccessPointWGID pointing at a nonexistent wireguard row must be rejected by the self-reference FK")
}

// TestAutoMigrate_WireGuardLinkSymmetricCascade 锁定 D-link:from_wire_guard_id 与
// to_wire_guard_id 必须对称 CASCADE,否则删除处于 link "from" 端的节点会被 NO ACTION 拦下
// (已实测的存量 bug)。
func TestAutoMigrate_WireGuardLinkSymmetricCascade(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.Network{}, &models.WireGuard{}, &models.Endpoint{}, &models.WireGuardLink{}))

	require.NoError(t, db.Create(&models.Network{NetworkEntity: &models.NetworkEntity{Name: "n1", CIDR: "10.0.0.0/24"}}).Error)
	net := &models.Network{}
	require.NoError(t, db.Where("name = ?", "n1").First(net).Error)

	from := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{Name: "from1", DisplayName: "from1", NetworkID: net.ID, LocalAddress: "10.0.0.1/32"}}
	require.NoError(t, db.Create(from).Error)
	to := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{Name: "to1", DisplayName: "to1", NetworkID: net.ID, LocalAddress: "10.0.0.2/32"}}
	require.NoError(t, db.Create(to).Error)

	link := &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
		NetworkID: net.ID, FromWireGuardID: from.ID, ToWireGuardID: to.ID,
	}}
	require.NoError(t, db.Create(link).Error)

	// 删除 link 的 "from" 端节点(此前会被 NO ACTION 拦下)必须成功,且 link 行随之级联消失。
	require.NoError(t, db.Unscoped().Delete(&models.WireGuard{}, from.ID).Error,
		"deleting the FROM side of an outgoing link must succeed via symmetric CASCADE")

	var linkCount int64
	require.NoError(t, db.Model(&models.WireGuardLink{}).Where("id = ?", link.ID).Count(&linkCount).Error)
	assert.Equal(t, int64(0), linkCount, "link row must be cascade-deleted along with its FROM-side node")
}

// 有 managed 成员引用的 Agent 不允许硬删除。
func TestAutoMigrate_AgentDeleteRestrictsManagedMembers(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.Agent{}, &models.Network{}, &models.WireGuard{}))

	require.NoError(t, db.Create(&models.Agent{AgentID: "cascli1", Secret: "s"}).Error)
	require.NoError(t, db.Create(&models.Network{NetworkEntity: &models.NetworkEntity{Name: "n1", CIDR: "10.0.0.0/24"}}).Error)
	net := &models.Network{}
	require.NoError(t, db.Where("name = ?", "n1").First(net).Error)

	cid := "cascli1"
	member := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "m1", DisplayName: "m1", AgentID: &cid, NetworkID: net.ID, LocalAddress: "10.0.0.1/32",
	}}
	require.NoError(t, db.Create(member).Error)

	require.Error(t, db.Unscoped().Delete(&models.Agent{AgentID: "cascli1"}).Error)

	var count int64
	require.NoError(t, db.Model(&models.WireGuard{}).Where("id = ?", member.ID).Count(&count).Error)
	assert.Equal(t, int64(1), count, "agent deletion must not orphan a managed member")
}

func fmtStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func TestSplitMigrationRoles(t *testing.T) {
	// 1. 登记两个独立的 SQLite 连接，统计库使用独立的驱动键。
	open := func() *gorm.DB {
		db, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		pool.SetMaxOpenConns(1)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	core, logDB := open(), open()
	var manager app.DBManager = models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, core)
	manager.SetDB(defs.DBTypePostgres, defs.DBRoleLogDB, logDB)
	require.Same(t, core, manager.GetDefaultDB())
	require.Same(t, logDB, manager.GetLogDB())

	// 2. 迁移已有用户的核心库，核对两库的表、关联和外键。
	require.NoError(t, core.AutoMigrate(&models.User{}))
	user := &models.User{UserEntity: &models.UserEntity{
		UserName: "existing-user",
		Email:    "existing@example.com",
		TenantID: 42,
	}}
	require.NoError(t, core.Create(user).Error)
	require.NoError(t, manager.InitSplit())
	require.NoError(t, manager.InitSplit())
	var existing models.User
	require.NoError(t, core.First(&existing, user.UserID).Error)
	require.Equal(t, user.UserName, existing.UserName)
	require.Equal(t, user.TenantID, existing.TenantID)
	tables, err := logDB.Migrator().GetTables()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"frp_traffic", "wg_route_events", "sqlite_sequence"}, tables)
	require.False(t, core.Migrator().HasTable(&models.FRPTraffic{}))
	require.False(t, core.Migrator().HasTable(&models.WGRouteEvent{}))
	require.True(t, core.Migrator().HasTable("worker_agents"))
	require.True(t, core.Migrator().HasTable("user_group_memberships"))

	var foreignKeys []struct{ Table, From, To string }
	require.NoError(t, core.Raw("PRAGMA foreign_key_list(wireguards)").Scan(&foreignKeys).Error)
	require.Contains(t, foreignKeys, struct{ Table, From, To string }{"agents", "agent_id", "agent_id"})

	// 3. 验证仅核心库可读取新建的 Agent。
	require.NoError(t, core.Create(&models.Agent{AgentID: "core-agent", Secret: "secret"}).Error)
	var agent models.Agent
	require.NoError(t, core.Where("agent_id = ?", "core-agent").First(&agent).Error)
	require.ErrorContains(t, logDB.Where("agent_id = ?", "core-agent").First(&agent).Error, "no such table")

	// 4. 保存和读取 API Token，拒绝重复哈希。
	token := models.APIToken{
		ID:          "a468a7f5-98a0-4037-9d97-61a2ecb61b2f",
		Name:        "sidecar",
		TenantID:    user.TenantID,
		OwnerUserID: user.UserID,
		TokenHash:   strings.Repeat("a", 64),
		Permissions: []defs.APIPermission{{
			Method: "POST",
			Path:   "^/api/v2/agent/create$",
		}},
	}
	require.NoError(t, core.Create(&token).Error)
	var stored models.APIToken
	require.NoError(t, core.First(&stored, "id = ?", token.ID).Error)
	require.Equal(t, token.Permissions, stored.Permissions)
	require.Nil(t, stored.ExpiresAt)
	require.Nil(t, stored.RevokedAt)
	require.Nil(t, stored.LastUsedAt)
	token.ID = "d7219bda-1c4d-4710-9f2a-020e9c2c2871"
	require.ErrorContains(t, core.Create(&token).Error, "api_tokens.token_hash")
}
