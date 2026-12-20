package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func generatedDB(t *testing.T) (string, *gorm.DB, Manifest) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "target.sqlite")
	require.NoError(t, generateTemplate(path, "test-commit", true))
	db, err := openSQLite(path, false)
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, connection.Close()) })
	raw, err := os.ReadFile(manifestPath(path))
	require.NoError(t, err)
	var manifest Manifest
	require.NoError(t, json.Unmarshal(raw, &manifest))
	return path, db, manifest
}

func TestTemplateIsEmptyAndMatchesCurrentInitialization(t *testing.T) {
	_, db, manifest := generatedDB(t)
	require.Equal(t, "test-commit", manifest.SourceCommit)
	require.True(t, manifest.SourceDirty)
	require.Len(t, manifest.SchemaSHA256, 64)
	require.NoError(t, checkTemplate(db, manifest.SchemaSHA256))
	for _, table := range []string{"agents", "frp_clients", "frp_client_proxies", "frp_client_visitors", "frp_servers", "users", "user_groups", "user_group_memberships", "workers", "worker_agents", "networks", "wireguards", "endpoints", "wireguard_links", "certs", "casbin_rule", "api_tokens"} {
		require.True(t, db.Migrator().HasTable(table), table)
	}
	for _, table := range []string{"clients", "servers", "proxy_config", "worker_clients", "frp_traffic", "wg_route_events"} {
		require.False(t, db.Migrator().HasTable(table), table)
	}
	_, fresh, other := generatedDB(t)
	require.Equal(t, manifest.SchemaSHA256, other.SchemaSHA256)
	require.NoError(t, checkTemplate(fresh, manifest.SchemaSHA256))

	// 数据库本身完好但结构漂移，也必须拒绝作为模板。
	require.NoError(t, db.Exec("ALTER TABLE agents ADD COLUMN stale_column TEXT").Error)
	require.ErrorContains(t, checkTemplate(db, manifest.SchemaSHA256), "schema")
}

func TestTemplateEnforcesIdentityAndJoinConstraints(t *testing.T) {
	_, db, manifest := generatedDB(t)
	require.Error(t, db.Exec("INSERT INTO worker_agents(worker_id, agent_agent_id) VALUES (?, ?)", "missing-worker", "missing-agent").Error)
	require.NoError(t, db.Exec("INSERT INTO agents(agent_id, name, secret, tenant_id, owner_user_id) VALUES (?, ?, ?, ?, ?)", "agent-1", "test", "synthetic-secret", 1, 7).Error)
	require.Error(t, db.Exec("INSERT INTO agents(agent_id, name, secret, tenant_id, owner_user_id) VALUES (?, ?, ?, ?, ?)", "agent-1", "duplicate", "synthetic-secret", 1, 7).Error)
	require.NoError(t, db.Exec("INSERT INTO workers(id, name) VALUES (?, ?)", "worker-1", "test").Error)
	require.NoError(t, db.Exec("INSERT INTO worker_agents(worker_id, agent_agent_id) VALUES (?, ?)", "worker-1", "agent-1").Error)
	require.Error(t, db.Exec("INSERT INTO worker_agents(worker_id, agent_agent_id) VALUES (?, ?)", "worker-1", "agent-1").Error)
	require.NoError(t, db.Exec("INSERT INTO users(user_id, user_name, email) VALUES (?, ?, ?)", 7, "test-user", "test@example.invalid").Error)
	require.Error(t, db.Exec("INSERT INTO users(user_id, user_name, email) VALUES (?, ?, ?)", 8, "test-user", "other@example.invalid").Error)
	require.NoError(t, db.Exec("INSERT INTO user_groups(group_id, group_name, tenant_id) VALUES (?, ?, ?)", "group-1", "test", 1).Error)
	require.NoError(t, db.Exec("INSERT INTO user_group_memberships(user_group_group_id, user_user_id) VALUES (?, ?)", "group-1", 7).Error)
	require.Error(t, db.Exec("INSERT INTO user_group_memberships(user_group_group_id, user_user_id) VALUES (?, ?)", "group-1", 999).Error)
	require.ErrorContains(t, checkTemplate(db, manifest.SchemaSHA256), "empty")
}

func TestGenerationPreservesExistingData(t *testing.T) {
	path, db, _ := generatedDB(t)
	require.NoError(t, db.Exec("INSERT INTO agents(agent_id, name, secret, tenant_id, owner_user_id) VALUES (?, ?, ?, ?, ?)", "existing-agent", "existing", "synthetic-secret", 1, 7).Error)
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	require.ErrorContains(t, generateTemplate(path, "other-commit", false), "empty")
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
	var count int64
	require.NoError(t, db.Table("agents").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestGenerationRefusesUnmarkedDatabaseAndSidecars(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.sqlite")
	original := []byte("unrelated data")
	require.NoError(t, os.WriteFile(path, original, 0600))
	require.ErrorContains(t, generateTemplate(path, "test", false), "manifest")
	actual, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, original, actual)

	path, _, _ = generatedDB(t)
	require.NoError(t, os.WriteFile(path+"-wal", []byte("unrelated WAL"), 0600))
	require.ErrorContains(t, generateTemplate(path, "test", false), "sidecar")
	actual, err = os.ReadFile(path + "-wal")
	require.NoError(t, err)
	require.Equal(t, []byte("unrelated WAL"), actual)
}

func TestPublishedTemplateMatchesCurrentModels(t *testing.T) {
	db, err := openSQLite("../target.sqlite", true)
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	defer connection.Close()
	raw, err := os.ReadFile("../target-schema.json")
	require.NoError(t, err)
	var manifest Manifest
	require.NoError(t, json.Unmarshal(raw, &manifest))
	_, _, fresh := generatedDB(t)
	databaseBytes, err := os.ReadFile("../target.sqlite")
	require.NoError(t, err)
	require.Equal(t, manifest.SQLiteSHA256, fmt.Sprintf("%x", sha256.Sum256(databaseBytes)))
	require.Equal(t, fresh.SchemaSHA256, manifest.SchemaSHA256, "regenerate the template after model changes")
	require.NoError(t, checkTemplate(db, fresh.SchemaSHA256))
}

func TestPublishedFRPFieldsMatchCurrentTypes(t *testing.T) {
	raw, err := os.ReadFile("../frp-fields.json")
	require.NoError(t, err)
	var actual any
	require.NoError(t, json.Unmarshal(raw, &actual))
	expected, err := json.Marshal(configFieldShapes())
	require.NoError(t, err)
	var current any
	require.NoError(t, json.Unmarshal(expected, &current))
	require.Equal(t, current, actual, "regenerate FRP field shapes when current config types change")
}

func TestNormalizeDDLRetainsDefaultsAndCompositeKeys(t *testing.T) {
	a := "CREATE TABLE `example` (`id` integer,`label` text DEFAULT 'literal,CONSTRAINT a''b',CONSTRAINT `fk_b` FOREIGN KEY (`id`,`label`) REFERENCES `b`(`id`,`label`),CONSTRAINT `fk_a` FOREIGN KEY (`id`) REFERENCES `a`(`id`))"
	b := "CREATE TABLE `example` (`id` integer,`label` text DEFAULT 'literal,CONSTRAINT a''b',CONSTRAINT `fk_a` FOREIGN KEY (`id`) REFERENCES `a`(`id`),CONSTRAINT `fk_b` FOREIGN KEY (`id`,`label`) REFERENCES `b`(`id`,`label`))"
	require.Equal(t, normalizeDDL(a), normalizeDDL(b))
	require.Contains(t, normalizeDDL(a), "DEFAULT 'literal,CONSTRAINT a''b'")
	require.NotEqual(t, normalizeDDL(a), normalizeDDL("CREATE TABLE `example` (`id` integer,`label` text DEFAULT 'different')"))
}
