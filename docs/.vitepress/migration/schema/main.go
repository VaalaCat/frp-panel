// 此开发工具生成文档转换器使用的空库，不参与 Master 启动或用户迁移。
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	gormadapter "github.com/casbin/gorm-adapter/v3"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Manifest struct {
	Target       string `json:"target"`
	SourceCommit string `json:"source_commit"`
	SourceDirty  bool   `json:"source_dirty"`
	SchemaSHA256 string `json:"schema_sha256"`
	SQLiteSHA256 string `json:"sqlite_sha256"`
}

func main() {
	out := flag.String("out", "docs/.vitepress/migration/target.sqlite", "empty template output path")
	flag.Parse()
	commit, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		fail(err)
	}
	status, err := exec.Command("git", "status", "--porcelain", "--untracked-files=normal").Output()
	if err != nil {
		fail(err)
	}
	if err := generateTemplate(*out, strings.TrimSpace(string(commit)), len(status) != 0); err != nil {
		fail(err)
	}
	fields, err := json.MarshalIndent(configFieldShapes(), "", "  ")
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(*out), "frp-fields.json"), append(fields, '\n'), 0644); err != nil {
		fail(err)
	}
	fmt.Println("Generated empty SQLite template:", *out)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func manifestPath(path string) string {
	return strings.TrimSuffix(path, filepath.Ext(path)) + "-schema.json"
}

func openSQLite(path string, readOnly bool) (*gorm.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: absolute}
	params := url.Values{"_pragma": {"foreign_keys(1)"}}
	if readOnly {
		params.Set("mode", "ro")
	}
	dsn.RawQuery = params.Encode()
	db, err := gorm.Open(sqlite.Open(dsn.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	connection, err := db.DB()
	if err != nil {
		return nil, err
	}
	connection.SetMaxOpenConns(1)
	return db, nil
}

func generateTemplate(out, commit string, dirty bool) error {
	if err := checkExisting(out); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(out), ".sqlite-template-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	path := filepath.Join(stage, "template.sqlite")
	db, err := openSQLite(path, false)
	if err != nil {
		return err
	}
	connection, err := db.DB()
	if err != nil {
		return err
	}
	defer connection.Close()
	manager := models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	manager.Init()
	if _, err := gormadapter.NewAdapterByDB(db); err != nil {
		return err
	}
	fingerprint, err := schemaFingerprint(db)
	if err != nil {
		return err
	}
	if err := checkTemplate(db, fingerprint); err != nil {
		return err
	}
	if err := connection.Close(); err != nil {
		return err
	}
	manifest := Manifest{Target: "Agent/FRP refactor", SourceCommit: commit, SourceDirty: dirty, SchemaSHA256: fingerprint}
	databaseBytes, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	manifest.SQLiteSHA256 = fmt.Sprintf("%x", sha256.Sum256(databaseBytes))
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	manifestStage := filepath.Join(stage, "manifest.json")
	if err := os.WriteFile(manifestStage, append(raw, '\n'), 0644); err != nil {
		return err
	}
	// 两个资产无法一起原子替换；中断后的指纹不一致必须阻断使用。
	if err := os.Rename(path, out); err != nil {
		return err
	}
	return os.Rename(manifestStage, manifestPath(out))
}

func checkExisting(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("output must be a regular empty template")
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("output has SQLite sidecar %s; refusing replacement", suffix)
		}
	}
	raw, err := os.ReadFile(manifestPath(path))
	if err != nil {
		return fmt.Errorf("refusing to replace a database without its template manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return err
	}
	db, err := openSQLite(path, true)
	if err != nil {
		return err
	}
	connection, err := db.DB()
	if err != nil {
		return err
	}
	defer connection.Close()
	return checkTemplate(db, manifest.SchemaSHA256)
}

func schemaFingerprint(db *gorm.DB) (string, error) {
	var entries []struct {
		Type    string `json:"type"`
		Name    string `json:"name"`
		TblName string `json:"table"`
		SQL     string `json:"sql"`
	}
	if err := db.Raw("SELECT type, name, tbl_name, sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY type, name").Scan(&entries).Error; err != nil {
		return "", err
	}
	for i := range entries {
		entries[i].SQL = normalizeDDL(entries[i].SQL)
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}

func normalizeDDL(sql string) string {
	sql = strings.TrimSpace(sql)
	if !strings.HasPrefix(sql, "CREATE TABLE ") {
		return sql
	}
	start, end := strings.IndexByte(sql, '('), strings.LastIndexByte(sql, ')')
	if start < 0 || end < start {
		return sql
	}
	body := sql[start+1 : end]
	var columns, constraints []string
	appendClause := func(clause string) {
		clause = strings.TrimSpace(clause)
		if strings.HasPrefix(clause, "CONSTRAINT ") {
			constraints = append(constraints, clause)
		} else {
			columns = append(columns, clause)
		}
	}
	depth, offset := 0, 0
	var quote byte
	for i := 0; i < len(body); i++ {
		c := body[i]
		if quote != 0 {
			if c == quote {
				if i+1 < len(body) && body[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '[':
			quote = ']'
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				appendClause(body[offset:i])
				offset = i + 1
			}
		}
	}
	appendClause(body[offset:])
	// GORM 的关系 map 会改变外键声明顺序；只排序表约束，保留列序、默认值和索引列序。
	sort.Strings(constraints)
	return sql[:start+1] + strings.Join(append(columns, constraints...), ",") + sql[end:]
}

func checkTemplate(db *gorm.DB, expected string) error {
	actual, err := schemaFingerprint(db)
	if err != nil {
		return err
	}
	if expected == "" || actual != expected {
		return fmt.Errorf("template schema fingerprint mismatch")
	}
	var checks []string
	if err := db.Raw("PRAGMA integrity_check").Scan(&checks).Error; err != nil {
		return err
	}
	if len(checks) != 1 || checks[0] != "ok" {
		return fmt.Errorf("template integrity check failed")
	}
	rows, err := db.Raw("PRAGMA foreign_key_check").Rows()
	if err != nil {
		return err
	}
	hasViolation := rows.Next()
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if hasViolation {
		return fmt.Errorf("template foreign key check failed")
	}
	var tables []string
	if err := db.Raw("SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name").Scan(&tables).Error; err != nil {
		return err
	}
	for _, table := range tables {
		var count int64
		quoted := `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
		if err := db.Raw("SELECT count(*) FROM " + quoted).Scan(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("template must be empty: table %s has records", table)
		}
	}
	return nil
}
