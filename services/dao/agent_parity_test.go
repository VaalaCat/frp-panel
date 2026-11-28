package dao

import (
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestAgentEphemeralVisibilityKeepsIdentityAndPagination(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	for _, record := range []*models.Agent{
		{AgentID: "a-persistent", Name: "office", Secret: "secret"},
		{AgentID: "b-hidden", Name: "office", Secret: "secret", Ephemeral: true},
		{AgentID: "c-recent", Name: "office", Secret: "secret", Ephemeral: true},
	} {
		require.NoError(t, NewMutation(ctx).CreateAgent(owner, record))
	}
	// 创建时间也属于可见窗口：b-hidden 要创建和联系都早于五分钟才会被隐藏，c-recent 刚创建仍然可见。
	stale := time.Now().Add(-6 * time.Minute)
	require.NoError(t, db.Model(&models.Agent{}).Where("agent_id = ?", "b-hidden").Updates(map[string]any{"last_seen_at": stale, "created_at": stale}).Error)
	rows, total, err := NewQuery(ctx).ListAgents(owner, 2, 1, "office", false, nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, rows, 1)
	require.Equal(t, "c-recent", rows[0].AgentID)
	rows, total, err = NewQuery(ctx).ListAgents(owner, 1, 20, "office", true, nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
	require.Len(t, rows, 3)
	_, err = NewQuery(ctx).GetAgent(owner, "b-hidden")
	require.NoError(t, err)
	_, err = NewQuery(ctx).GetAgentForAuthentication("b-hidden")
	require.NoError(t, err)
	require.NoError(t, NewMutation(ctx).UpdateAgentLastSeenAt("b-hidden", time.Now()))
	_, total, err = NewQuery(ctx).ListAgents(owner, 1, 20, "office", false, nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
	agent, err := NewQuery(ctx).GetAgent(owner, "b-hidden")
	require.NoError(t, err)
	require.EqualValues(t, 1, agent.Version, "heartbeat does not change desired version")
	require.Equal(t, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, agent.DesiredState)
}

func TestCreateAgentLeavesLastSeenEmpty(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	for _, record := range []*models.Agent{
		{AgentID: "fresh", Name: "office", Secret: "secret"},
		{AgentID: "temp", Name: "office", Secret: "secret", Ephemeral: true},
	} {
		require.NoError(t, NewMutation(ctx).CreateAgent(owner, record))
		// 零值时间在 MySQL 严格模式下会被拒绝，所以库里必须是 NULL。
		var isNull bool
		require.NoError(t, db.Raw("SELECT last_seen_at IS NULL FROM agents WHERE agent_id = ?", record.AgentID).Scan(&isNull).Error)
		require.True(t, isNull, "%s must store last_seen_at as NULL, not a zero time", record.AgentID)
		agent, err := NewQuery(ctx).GetAgent(owner, record.AgentID)
		require.NoError(t, err)
		require.True(t, agent.LastSeenAt.IsZero(), "%s has never connected", record.AgentID)
		require.Zero(t, agent.ToPB().GetLastSeenAtMs(), "%s must not report a last-seen time", record.AgentID)
	}
}

func TestAgentEphemeralNeverConnectedVisibilityFollowsCreation(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	for _, record := range []*models.Agent{
		{AgentID: "a-regular", Name: "office", Secret: "secret"},
		{AgentID: "b-temp-old", Name: "office", Secret: "secret", Ephemeral: true},
		{AgentID: "c-temp-new", Name: "office", Secret: "secret", Ephemeral: true},
	} {
		require.NoError(t, NewMutation(ctx).CreateAgent(owner, record))
	}
	require.NoError(t, db.Model(&models.Agent{}).Where("agent_id = ?", "b-temp-old").Update("created_at", time.Now().Add(-10*time.Minute)).Error)
	rows, total, err := NewQuery(ctx).ListAgents(owner, 1, 20, "", false, nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Equal(t, []string{"a-regular", "c-temp-new"}, lo.Map(rows, func(agent *models.Agent, _ int) string { return agent.AgentID }))
	_, total, err = NewQuery(ctx).ListAgents(owner, 1, 20, "", true, nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, total, "hidden agents stay reachable on explicit request")
}

func TestAgentDeleteRejectsBindingsAndUnauthorizedOrStaleRequests(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}, &models.FRPClient{}, &models.FRPServer{}, &models.Worker{}))
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "agent", Name: "office", Secret: "secret"}))
	for _, user := range []models.UserInfo{
		&models.UserEntity{UserID: 2, TenantID: 1},
		&models.UserEntity{UserID: 1, TenantID: 2},
	} {
		require.ErrorIs(t, NewMutation(ctx).DeleteAgent(user, "agent", 1), gorm.ErrRecordNotFound)
	}
	require.ErrorIs(t, NewMutation(ctx).DeleteAgent(owner, "agent", 2), ErrAgentVersionConflict)
	for _, binding := range []any{
		&models.FRPClient{FRPClientID: "client", AgentID: lo.ToPtr("agent")},
		&models.FRPServer{FRPServerID: "server", AgentID: lo.ToPtr("agent")},
		&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{AgentID: lo.ToPtr("agent")}},
		&models.Endpoint{EndpointEntity: &models.EndpointEntity{AgentID: "agent"}},
	} {
		require.NoError(t, db.Create(binding).Error)
		require.ErrorIs(t, NewMutation(ctx).DeleteAgent(owner, "agent", 1), ErrAgentHasBindings)
		require.NoError(t, db.Unscoped().Delete(binding).Error)
	}
	worker := &models.Worker{WorkerEntity: &models.WorkerEntity{ID: "worker"}, Agents: []models.Agent{{AgentID: "agent"}}}
	require.NoError(t, db.Omit("Agents.*").Create(worker).Error)
	require.ErrorIs(t, NewMutation(ctx).DeleteAgent(owner, "agent", 1), ErrAgentHasBindings)
	require.NoError(t, db.Model(worker).Association("Agents").Clear())
	require.NoError(t, NewMutation(ctx).DeleteAgent(owner, "agent", 1), "offline and unbound agents can be deleted")
	_, err := NewQuery(ctx).GetAgentForAuthentication("agent")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.ErrorIs(t, NewMutation(ctx).UpdateAgentLastSeenAt("agent", time.Now()), gorm.ErrRecordNotFound)
	require.NoError(t, db.First(&models.Worker{}, "id = ?", "worker").Error, "delete must not cascade to business resources")
}
