package dao

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestAgentOwnerScope(t *testing.T) {
	ctx, _ := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	owner := &models.UserEntity{UserID: 1, TenantID: 0}
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{
		AgentID: "a1", Name: "home", Secret: "full-secret", TenantID: 99, OwnerUserID: 99,
	}))
	for _, tc := range []struct {
		name string
		user models.UserInfo
		id   string
		deny bool
	}{
		{"owned in zero tenant", owner, "a1", false},
		{"foreign owner", &models.UserEntity{UserID: 2, TenantID: 0}, "a1", true},
		{"foreign tenant", &models.UserEntity{UserID: 1, TenantID: 2}, "a1", true},
		{"zero owner", &models.UserEntity{UserID: 0, TenantID: 0}, "a1", true},
		{"missing", owner, "missing", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent, err := NewQuery(ctx).GetAgent(tc.user, tc.id)
			if tc.deny {
				require.ErrorIs(t, err, gorm.ErrRecordNotFound)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 0, agent.TenantID)
			require.Equal(t, 1, agent.OwnerUserID)
		})
	}
	auth, err := NewQuery(ctx).GetAgentForAuthentication("a1")
	require.NoError(t, err)
	require.Equal(t, "full-secret", auth.Secret)
	_, err = NewQuery(ctx).GetAgentForAuthentication("missing")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestAgentListPaginationAndLiteralSearch(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().AutoMigrate(&models.Agent{}))
	for _, row := range []models.Agent{
		{AgentID: "a", Name: "home", Secret: "a"},
		{AgentID: "b", Name: "home_100%", Secret: "b"},
		{AgentID: "c", Name: "office", Secret: "c"},
	} {
		require.NoError(t, NewMutation(ctx).CreateAgent(owner, &row))
	}
	require.NoError(t, NewMutation(ctx).CreateAgent(&models.UserEntity{UserID: 2, TenantID: 1},
		&models.Agent{AgentID: "foreign", Name: "home", Secret: "f"}))
	for _, tc := range []struct {
		name, keyword string
		page, size    int
		total         int64
		ids           []string
	}{
		{"default", "", 0, 0, 3, []string{"a", "b", "c"}},
		{"second page", "", 2, 1, 3, []string{"b"}},
		{"last boundary", "", 4, 1, 3, []string{}},
		{"name search", "home", 1, 20, 2, []string{"a", "b"}},
		{"literal wildcard", "_%", 1, 20, 0, []string{}},
		{"literal percent", "%", 1, 20, 1, []string{"b"}},
		{"max size", "", 1, 100, 3, []string{"a", "b", "c"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, total, err := NewQuery(ctx).ListAgents(owner, tc.page, tc.size, tc.keyword, false, nil)
			require.NoError(t, err)
			require.Equal(t, tc.total, total)
			ids := make([]string, 0, len(rows))
			for _, row := range rows {
				ids = append(ids, row.AgentID)
			}
			require.Equal(t, tc.ids, ids)
		})
	}
	for _, tc := range [][2]int{{-1, 20}, {1, -1}, {1, 101}} {
		_, _, err := NewQuery(ctx).ListAgents(owner, tc[0], tc[1], "", false, nil)
		require.Error(t, err)
	}
}

func TestAgentDAOErrors(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	require.Error(t, NewMutation(ctx).CreateAgent(owner, nil))
	require.Error(t, NewMutation(ctx).CreateAgent(nil, &models.Agent{AgentID: "a"}))
	_, err := NewQuery(ctx).GetAgent(nil, "a")
	require.Error(t, err)
	_, _, err = NewQuery(ctx).ListAgents(nil, 1, 20, "", false, nil)
	require.Error(t, err)
	_, err = NewQuery(ctx).GetAgentForAuthentication("")
	require.Error(t, err)
	require.NoError(t, db.Migrator().DropTable(&models.Agent{}))
	require.Error(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a", Name: "home", Secret: "h"}))
	_, _, err = NewQuery(ctx).ListAgents(owner, 1, 20, "", false, nil)
	require.Error(t, err)
}

func TestAgentStateUpdatesCompareVersionsAndKeepOtherFields(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	record := &models.Agent{AgentID: "agent", Name: "original", Secret: "secret"}
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, record))
	require.EqualValues(t, 1, record.Version)
	require.Equal(t, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, record.DesiredState)
	workers := pool.NewWithResults[error]()
	for range 2 {
		workers.Go(func() error {
			return NewMutation(ctx).UpdateAgentState(owner, 1, &models.Agent{AgentID: "agent", DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED, Name: "must not save", Secret: "must not save"})
		})
	}
	results := workers.Wait()
	successes, conflicts := 0, 0
	for _, err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrAgentVersionConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, conflicts)
	saved, err := NewQuery(ctx).GetAgent(owner, "agent")
	require.NoError(t, err)
	require.Equal(t, "original", saved.Name)
	require.Equal(t, "secret", saved.Secret)
	require.EqualValues(t, 2, saved.Version)
	require.Equal(t, pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED, saved.DesiredState)
}

func TestAgentStateUpdateFailureBoundaries(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "agent", Name: "one", Secret: "secret"}))
	good := &models.Agent{AgentID: "agent", DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED}
	for _, test := range []struct {
		user    models.UserInfo
		version int64
		record  *models.Agent
		want    error
	}{
		{owner, 1, nil, nil}, {nil, 1, good, nil}, {owner, 0, good, nil}, {owner, 1, &models.Agent{AgentID: "agent"}, nil},
		{owner, 1, &models.Agent{AgentID: "missing", DesiredState: good.DesiredState}, gorm.ErrRecordNotFound},
		{&models.UserEntity{UserID: 99, TenantID: 1}, 1, good, gorm.ErrRecordNotFound},
		{&models.UserEntity{UserID: 1, TenantID: 99}, 1, good, gorm.ErrRecordNotFound},
	} {
		err := NewMutation(ctx).UpdateAgentState(test.user, test.version, test.record)
		require.Error(t, err)
		if test.want != nil {
			require.ErrorIs(t, err, test.want)
		}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, NewMutation(app.NewContext(canceled, ctx.GetApp())).UpdateAgentState(owner, 1, good), context.Canceled)
	saved, err := NewQuery(ctx).GetAgent(owner, "agent")
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Version)
	require.NoError(t, db.Migrator().DropTable(&models.Agent{}))
	require.Error(t, NewMutation(ctx).UpdateAgentState(owner, 1, good))
}

func TestAgentListSortsByLastSeenWithNeverConnectedLast(t *testing.T) {
	ctx, owner := newDaoTestCtx(t)
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().AutoMigrate(&models.Agent{}))
	t0 := time.Now().Add(-time.Minute)
	for _, id := range []string{"n0", "n1", "n2", "n3"} {
		require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: id, Name: id, Secret: id}))
	}
	for i, id := range []string{"n1", "n2", "n3"} {
		require.NoError(t, NewMutation(ctx).UpdateAgentLastSeenAt(id, t0.Add(time.Duration(i+1)*time.Second)))
	}
	ids := func(sort *pb.ListSort) []string {
		rows, _, err := NewQuery(ctx).ListAgents(owner, 1, 20, "", false, sort)
		require.NoError(t, err)
		out := make([]string, 0, len(rows))
		for _, row := range rows {
			out = append(out, row.AgentID)
		}
		return out
	}
	require.Equal(t, []string{"n3", "n2", "n1", "n0"}, ids(&pb.ListSort{Field: "last_seen", Desc: true}))
	require.Equal(t, []string{"n1", "n2", "n3", "n0"}, ids(&pb.ListSort{Field: "last_seen"}))
}
