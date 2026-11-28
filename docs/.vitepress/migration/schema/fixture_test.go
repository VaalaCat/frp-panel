package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestLegacyFixturePreservesImportantMigrationCases(t *testing.T) {
	path := "../fixtures/legacy-main.sqlite"
	db, err := openSQLite(path, true)
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	defer connection.Close()
	counts := map[string]int64{"users": 2, "user_groups": 1, "user_group_memberships": 2, "clients": 5, "servers": 2, "proxy_config": 4, "workers": 1, "worker_clients": 2, "networks": 1, "wireguards": 2, "endpoints": 2, "wireguard_links": 2}
	for table, expected := range counts {
		var count int64
		require.NoError(t, db.Table(table).Count(&count).Error)
		require.Equal(t, expected, count, table)
	}
	var password string
	require.NoError(t, db.Raw("SELECT password FROM users WHERE user_id = 7").Scan(&password).Error)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(password), []byte("migration-fixture-password")))
	var config []byte
	require.NoError(t, db.Raw("SELECT config_content FROM clients WHERE client_id = ?", "shadow-root-1").Row().Scan(&config))
	require.Empty(t, config)
	var children int64
	require.NoError(t, db.Table("clients").Where("origin_client_id = ?", "shadow-root-1").Count(&children).Error)
	require.EqualValues(t, 2, children)
	require.NoError(t, db.Raw("SELECT config_content FROM clients WHERE client_id = ?", "normal-root").Row().Scan(&config))
	require.NotContains(t, string(config), "stopped-tcp")
	var stopped int64
	require.NoError(t, db.Raw("SELECT count(*) FROM proxy_config WHERE name = 'stopped-tcp' AND stopped = 1").Scan(&stopped).Error)
	require.EqualValues(t, 1, stopped)
	var sharedOwners int64
	require.NoError(t, db.Raw("SELECT count(DISTINCT user_id) FROM clients WHERE server_id = 'shared-frps'").Scan(&sharedOwners).Error)
	require.EqualValues(t, 2, sharedOwners)
	var visitors []byte
	require.NoError(t, db.Raw("SELECT config_content FROM clients WHERE client_id = ?", "shadow-root-1@2").Row().Scan(&visitors))
	var decoded map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(visitors, &decoded))
	require.NotEmpty(t, decoded["visitors"])
	var ingress int64
	require.NoError(t, db.Raw("SELECT count(*) FROM proxy_config WHERE worker_id = 'worker-fixture'").Scan(&ingress).Error)
	require.EqualValues(t, 1, ingress)
	var autoEndpoint int64
	require.NoError(t, db.Raw("SELECT count(*) FROM wireguard_links WHERE to_endpoint_id = 0").Scan(&autoEndpoint).Error)
	require.EqualValues(t, 1, autoEndpoint)
	// 旧模型存在声明方向错误的外键，按业务关系检查实际记录，不能改写旧 DDL。
	for _, query := range []string{
		"SELECT count(*) FROM clients c LEFT JOIN users u ON c.user_id=u.user_id AND c.tenant_id=u.tenant_id WHERE u.user_id IS NULL",
		"SELECT count(*) FROM clients c LEFT JOIN clients root ON c.origin_client_id=root.client_id AND c.user_id=root.user_id AND c.tenant_id=root.tenant_id WHERE c.origin_client_id<>'' AND root.client_id IS NULL",
		"SELECT count(*) FROM proxy_config p LEFT JOIN clients c ON p.client_id=c.client_id AND p.server_id=c.server_id WHERE c.client_id IS NULL",
		"SELECT count(*) FROM worker_clients w LEFT JOIN clients c ON w.client_client_id=c.client_id LEFT JOIN workers worker ON w.worker_id=worker.id WHERE c.client_id IS NULL OR worker.id IS NULL",
		"SELECT count(*) FROM wireguards w LEFT JOIN clients c ON w.client_id=c.client_id LEFT JOIN networks n ON w.network_id=n.id WHERE c.client_id IS NULL OR n.id IS NULL",
		"SELECT count(*) FROM endpoints e LEFT JOIN wireguards w ON e.wire_guard_id=w.id AND e.client_id=w.client_id WHERE w.id IS NULL",
		"SELECT count(*) FROM wireguard_links l LEFT JOIN wireguards f ON l.from_wire_guard_id=f.id LEFT JOIN wireguards target ON l.to_wire_guard_id=target.id LEFT JOIN endpoints e ON l.to_endpoint_id=e.id WHERE f.id IS NULL OR target.id IS NULL OR (l.to_endpoint_id<>0 AND e.id IS NULL)",
	} {
		var orphanCount int64
		require.NoError(t, db.Raw(query).Scan(&orphanCount).Error)
		require.Zero(t, orphanCount, query)
	}
	var integrity string
	require.NoError(t, db.Raw("PRAGMA integrity_check").Scan(&integrity).Error)
	require.Equal(t, "ok", integrity)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	metadata, err := os.ReadFile("../fixtures/legacy-main.json")
	require.NoError(t, err)
	var manifest struct {
		SourceCommit   string           `json:"source_commit"`
		DatabaseSHA256 string           `json:"database_sha256"`
		Counts         map[string]int64 `json:"counts"`
	}
	require.NoError(t, json.Unmarshal(metadata, &manifest))
	require.Equal(t, "1a58b856d7de19de8669b7072872986d2fa1604a", manifest.SourceCommit)
	require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(raw)), manifest.DatabaseSHA256)
	for table, count := range counts {
		require.Equal(t, count, manifest.Counts[table], table)
	}
}
