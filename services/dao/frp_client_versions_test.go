package dao

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestFRPClientVersionsScopeAndLightweightList(t *testing.T) {
	ctx, owner := newFRPClientTestContext(t)
	agent, err := NewQuery(ctx).GetAgent(owner, "a1")
	require.NoError(t, err)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	for _, record := range []*models.FRPClient{
		{FRPClientID: "one", AgentID: lo.ToPtr("a1"), TenantID: agent.TenantID, OwnerUserID: agent.OwnerUserID, Version: 7, RawConfig: []byte("raw")},
		{FRPClientID: "unbound", TenantID: agent.TenantID, OwnerUserID: agent.OwnerUserID, Version: 1},
		{FRPClientID: "other", AgentID: lo.ToPtr("a2"), TenantID: agent.TenantID, OwnerUserID: agent.OwnerUserID, Version: 1},
		{FRPClientID: "owner", AgentID: lo.ToPtr("a1"), TenantID: agent.TenantID, OwnerUserID: agent.OwnerUserID + 1, Version: 1},
		{FRPClientID: "tenant", AgentID: lo.ToPtr("a1"), TenantID: agent.TenantID + 1, OwnerUserID: agent.OwnerUserID, Version: 1},
	} {
		require.NoError(t, db.Create(record).Error)
	}
	clients, err := NewQuery(ctx).ListFRPClientVersions(agent)
	require.NoError(t, err)
	require.Len(t, clients, 1)
	require.Equal(t, "one", clients[0].FRPClientID)
	require.EqualValues(t, 7, clients[0].Version)
	require.Nil(t, clients[0].RawConfig, "list must not load configuration contents")
	one, err := NewQuery(ctx).GetFRPClientForAgent(agent, "one")
	require.NoError(t, err)
	require.Equal(t, []byte("raw"), one.RawConfig)
	for _, id := range []string{"unbound", "other", "owner", "tenant", "missing"} {
		_, err := NewQuery(ctx).GetFRPClientForAgent(agent, id)
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	}
	empty, err := NewQuery(ctx).ListFRPClientVersions(&models.Agent{AgentID: "empty"})
	require.NoError(t, err)
	require.Empty(t, empty)
}

func TestFRPClientVersionsRejectInvalidQueriesAndDBErrors(t *testing.T) {
	ctx, owner := newFRPClientTestContext(t)
	for _, agent := range []*models.Agent{nil, {}} {
		_, err := NewQuery(ctx).ListFRPClientVersions(agent)
		require.Error(t, err)
		_, err = NewQuery(ctx).GetFRPClientForAgent(agent, "one")
		require.Error(t, err)
	}
	agent, err := NewQuery(ctx).GetAgent(owner, "a1")
	require.NoError(t, err)
	_, err = NewQuery(ctx).GetFRPClientForAgent(agent, "")
	require.Error(t, err)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	canceledCtx := app.NewContext(canceled, ctx.GetApp())
	_, err = NewQuery(canceledCtx).ListFRPClientVersions(agent)
	require.ErrorIs(t, err, context.Canceled)
	_, err = NewQuery(canceledCtx).GetFRPClientForAgent(agent, "one")
	require.ErrorIs(t, err, context.Canceled)
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Migrator().DropTable(&models.FRPClient{}))
	clients, err := NewQuery(ctx).ListFRPClientVersions(agent)
	require.Error(t, err)
	require.Nil(t, clients)
	record, err := NewQuery(ctx).GetFRPClientForAgent(agent, "one")
	require.Error(t, err)
	require.Nil(t, record)
}

func TestFRPClientTargetSnapshotIncludesVersionAndMembers(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	client := structuredFRPClient("snapshot", v1.ClientCommonConfig{})
	client.AgentID = lo.ToPtr("a1")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, client))
	_, err := NewMutation(ctx).CreateFRPClientProxy(owner, client.FRPClientID, 1, structuredFRPProxy(t, "proxy", "proxy"))
	require.NoError(t, err)
	agent, err := NewQuery(ctx).GetAgent(owner, "a1")
	require.NoError(t, err)
	parent, proxies, visitors, err := NewQuery(ctx).GetFRPClientTargetSnapshot(agent, client.FRPClientID)
	require.NoError(t, err)
	require.EqualValues(t, 2, parent.Version)
	require.Len(t, proxies, 1)
	require.Empty(t, visitors)
	foreign := *agent
	foreign.AgentID = "a2"
	_, _, _, err = NewQuery(ctx).GetFRPClientTargetSnapshot(&foreign, client.FRPClientID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
