package master

import (
	"context"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestCleanEphemeralAgents(t *testing.T) {
	// 1. 准备不同离线时间、归属和绑定的节点。
	instance := newControlServerTestApp(t)
	instance.GetDBManager().Init()
	db := instance.GetDBManager().GetDefaultDB()
	ctx := app.NewContext(context.Background(), instance)
	connections := instance.GetControlConnections()
	metrics := NewAgentMetricsCache(connections)
	instance.SetAgentMetricsCache(metrics)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	network := &models.Network{NetworkEntity: &models.NetworkEntity{
		Name: "network",
		CIDR: "10.0.0.0/24",
	}}
	require.NoError(t, db.Create(network).Error)
	require.NoError(t, db.Create(&models.Worker{WorkerEntity: &models.WorkerEntity{ID: "worker"}}).Error)
	cases := []struct {
		id      string
		minutes int
		binding any
		deleted bool
	}{
		{"expired", 61, nil, true},
		{"cutoff", 60, nil, false},
		{"recent", 59, nil, false},
		{"not-ephemeral", 61, nil, false},
		{"online", 61, nil, false},
		{"never-connected", 61, nil, true},
		{"new-never-connected", 59, nil, false},
		{"frpc", 61, &models.FRPClient{
			FRPClientID: "frpc",
			AgentID:     lo.ToPtr("frpc"),
		}, false},
		{"frps", 61, &models.FRPServer{
			FRPServerID: "frps",
			AgentID:     lo.ToPtr("frps"),
		}, false},
		{"wireguard", 61, &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			Name:      "wg0",
			AgentID:   lo.ToPtr("wireguard"),
			NetworkID: network.ID,
		}}, false},
		{"endpoint", 61, &models.Endpoint{EndpointEntity: &models.EndpointEntity{AgentID: "endpoint"}}, false},
		{"worker", 61, nil, false},
	}
	for index, tc := range cases {
		lastSeen := now.Add(-time.Duration(tc.minutes) * time.Minute)
		agent := &models.Agent{
			AgentID:     tc.id,
			Secret:      "secret",
			TenantID:    index + 1,
			OwnerUserID: index + 2,
			Ephemeral:   tc.id != "not-ephemeral",
			LastSeenAt:  lastSeen,
			CreatedAt:   lastSeen,
		}
		require.NoError(t, db.Create(agent).Error)
		if tc.id == "never-connected" || tc.id == "new-never-connected" {
			require.NoError(t, db.Model(agent).Update("last_seen_at", nil).Error)
		}
		if tc.binding != nil {
			require.NoError(t, db.Create(tc.binding).Error)
		}
	}
	require.NoError(t, db.Exec("INSERT INTO worker_agents (worker_id, agent_agent_id) VALUES (?, ?)", "worker", "worker").Error)
	connections.Publish(defs.NewConnector("online", "session", nil))
	collector := defs.NewConnector("expired", "old-session", nil)
	connections.Publish(collector)
	require.NoError(t, metrics.Save("expired", "old-session", 1, &pb.AgentMetrics{}))
	connections.RemoveIfCurrent("expired", collector)

	// 2. 让一轮查询失败，然后恢复数据库并再次清理。
	manager := instance.GetDBManager()
	unavailable, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, cleanEphemeralAgents(app.NewContext(unavailable, instance), now), context.Canceled)
	require.Same(t, db, manager.GetDefaultDB())
	require.NotNil(t, metrics.Latest("expired"))
	require.NoError(t, cleanEphemeralAgents(ctx, now))

	// 3. 仅无绑定且确实离线超过一小时的节点被删除。
	for _, tc := range cases {
		var agent models.Agent
		err := db.Take(&agent, "agent_id = ?", tc.id).Error
		if tc.deleted {
			require.ErrorIs(t, err, gorm.ErrRecordNotFound, tc.id)
		} else {
			require.NoError(t, err, tc.id)
		}
	}
	require.Nil(t, metrics.Latest("expired"))
	require.True(t, connections.AgentConnection("online").GetOnline())
}
