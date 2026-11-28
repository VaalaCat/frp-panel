package dao

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestFRPServerVersionsScopeAndLightweightList(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	agent, err := NewQuery(ctx).GetAgent(owner, "a1")
	require.NoError(t, err)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	for _, record := range []*models.FRPServer{
		{FRPServerID: "one", AgentID: lo.ToPtr("a1"), TenantID: agent.TenantID, OwnerUserID: agent.OwnerUserID, Version: 7, RawConfig: []byte("raw")},
		{FRPServerID: "unbound", TenantID: agent.TenantID, OwnerUserID: agent.OwnerUserID, Version: 1},
		{FRPServerID: "other", AgentID: lo.ToPtr("a2"), TenantID: agent.TenantID, OwnerUserID: agent.OwnerUserID, Version: 1},
		{FRPServerID: "owner", AgentID: lo.ToPtr("a1"), TenantID: agent.TenantID, OwnerUserID: agent.OwnerUserID + 1, Version: 1},
		{FRPServerID: "tenant", AgentID: lo.ToPtr("a1"), TenantID: agent.TenantID + 1, OwnerUserID: agent.OwnerUserID, Version: 1},
	} {
		require.NoError(t, db.Create(record).Error)
	}

	servers, err := NewQuery(ctx).ListFRPServerVersions(agent)
	require.NoError(t, err)
	require.Len(t, servers, 1)
	require.Equal(t, "one", servers[0].FRPServerID)
	require.EqualValues(t, 7, servers[0].Version)
	require.Nil(t, servers[0].RawConfig, "list must not load configuration contents")

	one, err := NewQuery(ctx).GetFRPServerForAgent(agent, "one")
	require.NoError(t, err)
	require.Equal(t, []byte("raw"), one.RawConfig)
	for _, id := range []string{"unbound", "other", "owner", "tenant", "missing"} {
		_, err := NewQuery(ctx).GetFRPServerForAgent(agent, id)
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	}

	empty, err := NewQuery(ctx).ListFRPServerVersions(&models.Agent{AgentID: "empty"})
	require.NoError(t, err)
	require.Empty(t, empty)
}

func TestFRPServerVersionsRejectInvalidQueriesAndDBErrors(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	for _, agent := range []*models.Agent{nil, {}} {
		_, err := NewQuery(ctx).ListFRPServerVersions(agent)
		require.Error(t, err)
		_, err = NewQuery(ctx).GetFRPServerForAgent(agent, "one")
		require.Error(t, err)
	}
	agent, err := NewQuery(ctx).GetAgent(owner, "a1")
	require.NoError(t, err)
	_, err = NewQuery(ctx).GetFRPServerForAgent(agent, "")
	require.Error(t, err)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	canceledCtx := app.NewContext(canceled, ctx.GetApp())
	_, err = NewQuery(canceledCtx).ListFRPServerVersions(agent)
	require.ErrorIs(t, err, context.Canceled)
	_, err = NewQuery(canceledCtx).GetFRPServerForAgent(agent, "one")
	require.ErrorIs(t, err, context.Canceled)

	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Migrator().DropTable(&models.FRPServer{}))
	servers, err := NewQuery(ctx).ListFRPServerVersions(agent)
	require.Error(t, err)
	require.Nil(t, servers)
	record, err := NewQuery(ctx).GetFRPServerForAgent(agent, "one")
	require.Error(t, err)
	require.Nil(t, record)
}
