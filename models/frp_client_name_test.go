package models

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/glebarez/sqlite"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

func TestFRPServiceClientNameKeepsNodeAndSequence(t *testing.T) {
	require.Equal(t, "上海节点@1", FRPServiceClientName("上海节点", 1))
	require.Equal(t, "上海节点@123", FRPServiceClientName("上海节点", 123))
	name := FRPServiceClientName(strings.Repeat("节点", 130), 123)
	require.Equal(t, 255, utf8.RuneCountInString(name))
	require.True(t, strings.HasPrefix(name, "节点"))
	require.True(t, strings.HasSuffix(name, "…@123"))
	require.True(t, utf8.ValidString(name))
}

func TestDBInitializationPreservesFRPClientNames(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Agent{}, &FRPServer{}, &FRPClient{}))
	require.NoError(t, db.Create(&Agent{AgentID: "sh", Name: "上海节点", TenantID: 1, OwnerUserID: 1}).Error)
	require.NoError(t, db.Create(&FRPServer{FRPServerID: "hk", Name: "香港网关", TenantID: 1, OwnerUserID: 1}).Error)
	updatedAt := make(map[string]time.Time)
	for _, sample := range []struct {
		id, name  string
		automatic bool
	}{
		{"legacy", "services", true},
		{"old-format", "上海节点 → 香港网关 · WSS", true},
		{"custom", "专用连接器", true},
		{"manual", "services", false},
	} {
		client := &FRPClient{
			FRPClientID: sample.id, Name: sample.name, CreatedByService: sample.automatic,
			TenantID: 1, OwnerUserID: 1, AgentID: lo.ToPtr("sh"), FRPServerID: lo.ToPtr("hk"),
			ConfigMode: FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
			CommonConfig: datatypes.NewJSONType(v1.ClientCommonConfig{
				ServerAddr: "hk.test", ServerPort: 7000, Transport: v1.ClientTransportConfig{Protocol: "wss"},
			}),
			DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, Version: 7,
		}
		require.NoError(t, db.Omit("Agent", "FRPServer").Create(client).Error)
		updatedAt[sample.id] = client.UpdatedAt
	}
	require.NoError(t, migrateCore(db))
	require.NoError(t, migrateCore(db))
	for id, name := range map[string]string{
		"legacy": "services", "old-format": "上海节点 → 香港网关 · WSS",
		"custom": "专用连接器", "manual": "services",
	} {
		var client FRPClient
		require.NoError(t, db.Where("frp_client_id = ?", id).First(&client).Error)
		require.Equal(t, name, client.Name)
		require.EqualValues(t, 7, client.Version)
		require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, client.DesiredState)
		require.Equal(t, "wss", client.CommonConfig.Data().Transport.Protocol)
		require.True(t, client.UpdatedAt.Equal(updatedAt[id]))
	}
}
