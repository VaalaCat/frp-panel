package dao

import (
	"fmt"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

func TestPlatformAgentCountMatchesVisibleList(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}, &models.FRPClient{}, &models.FRPServer{}))
	for _, record := range []*models.Agent{
		{AgentID: "normal", Name: "office", Secret: "secret"},
		{AgentID: "temp-new", Name: "office", Secret: "secret", Ephemeral: true},
		{AgentID: "temp-old", Name: "office", Secret: "secret", Ephemeral: true},
	} {
		require.NoError(t, NewMutation(ctx).CreateAgent(owner, record))
	}
	require.NoError(t, db.Model(&models.Agent{}).Where("agent_id = ?", "temp-old").Update("created_at", time.Now().Add(-10*time.Minute)).Error)

	counts, err := NewQuery(ctx).GetPlatformResourceCounts(owner)
	require.NoError(t, err)
	_, total, err := NewQuery(ctx).ListAgents(owner, 1, 20, "", false, nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, total, "created-just-now ephemeral node stays visible, never-connected old one is hidden")
	require.Equal(t, total, counts.GetTotalAgentCount(), "overview counts the same nodes the list shows")

	require.NoError(t, NewMutation(ctx).UpdateAgentLastSeenAt("temp-old", time.Now().Add(-10*time.Minute)))
	counts, err = NewQuery(ctx).GetPlatformResourceCounts(owner)
	require.NoError(t, err)
	require.EqualValues(t, 2, counts.GetTotalAgentCount())

	require.NoError(t, NewMutation(ctx).UpdateAgentLastSeenAt("temp-old", time.Now()))
	counts, err = NewQuery(ctx).GetPlatformResourceCounts(owner)
	require.NoError(t, err)
	require.EqualValues(t, 3, counts.GetTotalAgentCount(), "an old ephemeral node that connected just now is counted")
}

func TestPlatformOverviewResourceScopes(t *testing.T) {
	// 1. 创建隐藏节点、归属不同的 FRP 和组网资源，以及多节点部署的 Worker。
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}, &models.FRPClient{}, &models.FRPClientProxy{}, &models.FRPServer{}, &models.Worker{}))
	agents := []models.Agent{
		{AgentID: "a", OwnerUserID: 1, TenantID: 1},
		{AgentID: "b", OwnerUserID: 1, TenantID: 1},
		{AgentID: "hidden", OwnerUserID: 1, TenantID: 1, Ephemeral: true, CreatedAt: time.Now().Add(-10 * time.Minute)},
		{AgentID: "other", OwnerUserID: 2, TenantID: 1},
	}
	require.NoError(t, db.Omit("LastSeenAt").Create(&agents).Error)
	require.NoError(t, db.Create(&models.FRPServer{FRPServerID: "gateway", OwnerUserID: 1, TenantID: 1}).Error)
	clients := []models.FRPClient{
		{FRPClientID: "structured", FRPServerID: proto.String("gateway"), OwnerUserID: 1, TenantID: 1, ConfigMode: models.FRPConfigModeStructured, AgentID: proto.String("hidden"), Version: 2},
		{FRPClientID: "raw", OwnerUserID: 1, TenantID: 1, ConfigMode: models.FRPConfigModeRaw},
		{FRPClientID: "foreign", OwnerUserID: 2, TenantID: 1, ConfigMode: models.FRPConfigModeStructured},
	}
	require.NoError(t, db.Create(&clients).Error)
	workers := []models.Worker{
		{WorkerEntity: &models.WorkerEntity{ID: "published", UserId: 1, TenantId: 1}, Version: 1},
		{WorkerEntity: &models.WorkerEntity{ID: "draft", UserId: 1, TenantId: 1}},
		{WorkerEntity: &models.WorkerEntity{ID: "other", UserId: 2, TenantId: 1}, Version: 1},
	}
	require.NoError(t, db.Create(&workers).Error)
	require.NoError(t, db.Model(&workers[0]).Association("Agents").Append(agents[:3]))
	for _, id := range []string{"structured", "raw", "foreign"} {
		require.NoError(t, db.Create(&models.FRPClientProxy{
			FRPClientProxyID: id, FRPClientID: id, TenantID: 1, Name: "web", ProxyType: "tcp", WorkerID: proto.String("published"),
		}).Error)
	}
	for _, userID := range []uint32{1, 2} {
		network := &models.Network{NetworkEntity: &models.NetworkEntity{UserId: userID, TenantId: 1}}
		require.NoError(t, db.Create(network).Error)
		require.NoError(t, db.Create(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			UUID: fmt.Sprint(userID), NetworkID: network.ID, UserId: userID, TenantId: 1, MemberKind: "external",
		}}).Error)
	}

	// 2. 校验分母与各类查询次数。
	var queries int
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:overview_queries", func(*gorm.DB) { queries++ }))
	query := NewQuery(ctx)
	result, err := query.GetOverviewResources(owner)
	require.NoError(t, err)
	require.Equal(t, 7, queries)
	require.Len(t, result.Agents, 2)
	require.Len(t, result.Clients, 2)
	for _, client := range result.Clients {
		if client.FrpClientId == "structured" {
			require.Equal(t, "hidden", client.GetAgentId())
			require.Equal(t, "gateway", client.GetFrpServerId())
			require.EqualValues(t, 2, client.Version)
		} else {
			require.Nil(t, client.FrpServerId)
		}
	}
	require.EqualValues(t, 1, result.ServiceCount)
	require.EqualValues(t, 1, result.WorkerCount)
	require.EqualValues(t, 1, result.NetworkCount)
	require.EqualValues(t, 1, result.InterfaceCount)
	for i := range 10 {
		require.NoError(t, db.Create(&models.FRPServer{
			FRPServerID: fmt.Sprintf("server-%d", i), OwnerUserID: 1, TenantID: 1,
		}).Error)
	}
	queries = 0
	result, err = query.GetOverviewResources(owner)
	require.NoError(t, err)
	require.Len(t, result.Servers, 11)
	require.Equal(t, 7, queries)
}
