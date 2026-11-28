package dao

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func newFRPServerTestContext(t *testing.T) (*app.Context, models.UserInfo) {
	t.Helper()
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}, &models.FRPServer{}, &models.FRPClient{}))
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a1", Name: "home", Secret: "secret"}))
	return ctx, owner
}

func frpServerRecord(id string) *models.FRPServer {
	return &models.FRPServer{ConfigMode: models.FRPConfigModeRaw, FRPServerID: id, Name: "server", ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, RawConfig: []byte("# preserved\r\n invalid")}
}

func TestFRPServerBindingAndOwnership(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	for _, tc := range []struct {
		name  string
		agent *string
		user  models.UserInfo
		ok    bool
	}{
		{"unbound", nil, owner, true}, {"owned", lo.ToPtr("a1"), owner, true},
		{"empty", lo.ToPtr(""), owner, false}, {"missing", lo.ToPtr("missing"), owner, false},
		{"foreign owner", lo.ToPtr("a1"), &models.UserEntity{UserID: 2, TenantID: 1}, false},
		{"foreign tenant", lo.ToPtr("a1"), &models.UserEntity{UserID: 1, TenantID: 2}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := frpServerRecord(tc.name)
			record.AgentID = tc.agent
			record.OwnerUserID = 999
			record.TenantID = 999
			record.Version = 99
			err := NewMutation(ctx).CreateFRPServer(tc.user, record)
			if !tc.ok {
				require.Error(t, err)
				_, err = NewQuery(ctx).GetFRPServer(tc.user, record.FRPServerID)
				require.ErrorIs(t, err, gorm.ErrRecordNotFound)
				return
			}
			require.NoError(t, err)
			got, err := NewQuery(ctx).GetFRPServer(owner, record.FRPServerID)
			require.NoError(t, err)
			require.Equal(t, owner.GetUserID(), got.OwnerUserID)
			require.Equal(t, owner.GetTenantID(), got.TenantID)
			require.EqualValues(t, 1, got.Version)
			require.Equal(t, record.RawConfig, got.RawConfig)
			require.Equal(t, tc.agent, got.AgentID)
			for _, other := range []models.UserInfo{&models.UserEntity{UserID: 2, TenantID: 1}, &models.UserEntity{UserID: 1, TenantID: 2}} {
				_, err = NewQuery(ctx).GetFRPServer(other, record.FRPServerID)
				require.ErrorIs(t, err, gorm.ErrRecordNotFound)
				require.ErrorIs(t, NewMutation(ctx).UpdateFRPServer(other, 1, record), gorm.ErrRecordNotFound)
			}
		})
	}
	zero := &models.UserEntity{UserID: 3, TenantID: 0}
	require.NoError(t, NewMutation(ctx).CreateAgent(zero, &models.Agent{AgentID: "zero", Name: "zero", Secret: "secret"}))
	record := frpServerRecord("zero")
	record.AgentID = lo.ToPtr("zero")
	require.NoError(t, NewMutation(ctx).CreateFRPServer(zero, record))
	got, err := NewQuery(ctx).GetFRPServer(zero, "zero")
	require.NoError(t, err)
	require.Zero(t, got.TenantID)
}

func TestFRPServerConcurrentVersionAndUpdateWhitelist(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	record := frpServerRecord("one")
	record.AgentID = lo.ToPtr("a1")
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, record))
	workers := pool.NewWithResults[error]().WithMaxGoroutines(4)
	for i := range 4 {
		workers.Go(func() error {
			changed := *record
			changed.Name = fmt.Sprintf("winner-%d", i)
			changed.RawConfig = []byte(changed.Name)
			changed.AgentID = nil
			changed.OwnerUserID = 99
			changed.TenantID = 99
			return NewMutation(ctx).UpdateFRPServer(owner, 1, &changed)
		})
	}
	successes := 0
	for _, err := range workers.Wait() {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrFRPServerVersionConflict)
		}
	}
	require.Equal(t, 1, successes)
	got, err := NewQuery(ctx).GetFRPServer(owner, "one")
	require.NoError(t, err)
	require.EqualValues(t, 2, got.Version)
	require.Equal(t, got.Name, string(got.RawConfig))
	require.Nil(t, got.AgentID)
	require.Equal(t, owner.GetUserID(), got.OwnerUserID)
	require.Equal(t, owner.GetTenantID(), got.TenantID)
}

func TestFRPServerUpdateBinding(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a2", Name: "other", Secret: "secret"}))
	record := frpServerRecord("binding")
	record.AgentID = lo.ToPtr("a1")
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, record))

	record.AgentID = lo.ToPtr("a2")
	require.NoError(t, NewMutation(ctx).UpdateFRPServer(owner, 1, record))
	saved, err := NewQuery(ctx).GetFRPServer(owner, record.FRPServerID)
	require.NoError(t, err)
	require.NotNil(t, saved.AgentID)
	require.Equal(t, "a2", *saved.AgentID)
	require.EqualValues(t, 2, saved.Version)

	record.AgentID = nil
	require.NoError(t, NewMutation(ctx).UpdateFRPServer(owner, 2, record))
	saved, err = NewQuery(ctx).GetFRPServer(owner, record.FRPServerID)
	require.NoError(t, err)
	require.Nil(t, saved.AgentID)
	require.EqualValues(t, 3, saved.Version)

	record.AgentID = lo.ToPtr("missing")
	require.Error(t, NewMutation(ctx).UpdateFRPServer(owner, 3, record))
	saved, err = NewQuery(ctx).GetFRPServer(owner, record.FRPServerID)
	require.NoError(t, err)
	require.Nil(t, saved.AgentID)
	require.EqualValues(t, 3, saved.Version)
}

func TestFRPServerDeleteComparesVersionAndOwner(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	record := frpServerRecord("delete")
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, record))

	require.ErrorIs(t, NewMutation(ctx).DeleteFRPServer(owner, record.FRPServerID, 2), ErrFRPServerVersionConflict)
	_, err := NewQuery(ctx).GetFRPServer(owner, record.FRPServerID)
	require.NoError(t, err)

	other := &models.UserEntity{UserID: owner.GetUserID() + 1, TenantID: owner.GetTenantID(), Status: models.STATUS_NORMAL}
	require.ErrorIs(t, NewMutation(ctx).DeleteFRPServer(other, record.FRPServerID, 1), gorm.ErrRecordNotFound)
	require.NoError(t, NewMutation(ctx).DeleteFRPServer(owner, record.FRPServerID, 1))
	_, err = NewQuery(ctx).GetFRPServer(owner, record.FRPServerID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.ErrorIs(t, NewMutation(ctx).DeleteFRPServer(owner, record.FRPServerID, 1), gorm.ErrRecordNotFound)

	for _, args := range []struct {
		user    models.UserInfo
		id      string
		version int64
	}{{nil, "delete", 1}, {owner, "", 1}, {owner, "delete", 0}} {
		require.Error(t, NewMutation(ctx).DeleteFRPServer(args.user, args.id, args.version))
	}
}

func TestFRPServerUpdateAndDeleteUseOneVersion(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	record := frpServerRecord("race")
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, record))

	workers := pool.NewWithResults[error]().WithMaxGoroutines(2)
	workers.Go(func() error {
		changed := *record
		changed.Name = "updated"
		return NewMutation(ctx).UpdateFRPServer(owner, 1, &changed)
	})
	workers.Go(func() error {
		return NewMutation(ctx).DeleteFRPServer(owner, record.FRPServerID, 1)
	})
	errs := workers.Wait()
	require.Len(t, errs, 2)
	require.Equal(t, 1, lo.CountBy(errs, func(err error) bool { return err == nil }))

	saved, err := NewQuery(ctx).GetFRPServer(owner, record.FRPServerID)
	if err == nil {
		require.Equal(t, "updated", saved.Name)
		require.EqualValues(t, 2, saved.Version)
		require.Contains(t, errs, ErrFRPServerVersionConflict)
		return
	}
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.True(t, lo.SomeBy(errs, func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }))
}

func TestFRPServerPaginationAndErrors(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	for _, id := range []string{"a", "b", "c"} {
		require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, frpServerRecord(id)))
	}
	require.NoError(t, NewMutation(ctx).CreateFRPServer(&models.UserEntity{UserID: 2, TenantID: 1}, frpServerRecord("foreign")))
	for _, tc := range []struct{ page, size, count int }{{0, 0, 3}, {2, 1, 1}, {4, 1, 0}, {1, 100, 3}} {
		rows, total, err := NewQuery(ctx).ListFRPServers(owner, tc.page, tc.size, "", nil, nil, nil)
		require.NoError(t, err)
		require.EqualValues(t, 3, total)
		require.Len(t, rows, tc.count)
		if tc.page == 2 {
			require.Equal(t, "b", rows[0].FRPServerID)
		}
	}
	for _, tc := range [][2]int{{-1, 20}, {1, -1}, {1, 101}} {
		_, _, err := NewQuery(ctx).ListFRPServers(owner, tc[0], tc[1], "", nil, nil, nil)
		require.Error(t, err)
	}
	require.Error(t, NewMutation(ctx).CreateFRPServer(owner, nil))
	require.Error(t, NewMutation(ctx).CreateFRPServer(nil, frpServerRecord("invalid")))
	require.Error(t, NewMutation(ctx).UpdateFRPServer(owner, 0, frpServerRecord("a")))
	require.Error(t, NewMutation(ctx).UpdateFRPServer(owner, 1, nil))
	_, err := NewQuery(ctx).GetFRPServer(nil, "a")
	require.Error(t, err)
	_, _, err = NewQuery(ctx).ListFRPServers(nil, 0, 0, "", nil, nil, nil)
	require.Error(t, err)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Exec("CREATE TRIGGER reject_frp_update BEFORE UPDATE ON frp_servers BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	changed := frpServerRecord("a")
	changed.Name = "not saved"
	changed.Version = 1
	require.Error(t, NewMutation(ctx).UpdateFRPServer(owner, 1, changed))
	require.EqualValues(t, 1, changed.Version)
	got, err := NewQuery(ctx).GetFRPServer(owner, "a")
	require.NoError(t, err)
	require.Equal(t, "server", got.Name)
	require.EqualValues(t, 1, got.Version)
	require.NoError(t, db.Migrator().DropTable(&models.FRPServer{}))
	failed := frpServerRecord("failed")
	failed.AgentID = lo.ToPtr("a1")
	require.Error(t, NewMutation(ctx).CreateFRPServer(owner, failed))
	_, _, err = NewQuery(ctx).ListFRPServers(owner, 0, 0, "", nil, nil, nil)
	require.Error(t, err)
	agent, err := NewQuery(ctx).GetAgent(owner, "a1")
	require.NoError(t, err)
	require.Equal(t, "secret", agent.Secret)
}

func TestFRPServerDAOUsesRequestCancellation(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	record := frpServerRecord("saved")
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, record))
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	httpCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	httpCtx.Request = httptest.NewRequest("POST", "/", nil).WithContext(canceled)
	requestCtx := app.NewContext(httpCtx, ctx.GetApp())
	require.ErrorIs(t, NewMutation(requestCtx).CreateFRPServer(owner, frpServerRecord("canceled")), context.Canceled)
	require.ErrorIs(t, NewMutation(requestCtx).UpdateFRPServer(owner, 1, record), context.Canceled)
	_, err := NewQuery(requestCtx).GetFRPServer(owner, "saved")
	require.ErrorIs(t, err, context.Canceled)
	_, _, err = NewQuery(requestCtx).ListFRPServers(owner, 0, 0, "", nil, nil, nil)
	require.ErrorIs(t, err, context.Canceled)
}

func TestFRPServerExternalFilterKeepsTotal(t *testing.T) {
	ctx, owner := newFRPServerTestContext(t)
	for i := 0; i < 4; i++ {
		record := frpServerRecord(fmt.Sprintf("entry-%d", i))
		if i < 2 {
			record.AgentID = lo.ToPtr("a1")
		}
		require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, record))
	}
	for _, tc := range []struct {
		external *bool
		agents   []string
		count    int64
	}{{nil, nil, 4}, {lo.ToPtr(false), nil, 2}, {lo.ToPtr(true), nil, 2}, {lo.ToPtr(true), []string{"a1"}, 0}, {lo.ToPtr(false), []string{"a1"}, 2}} {
		rows, total, err := NewQuery(ctx).ListFRPServers(owner, 1, 1, "", tc.agents, tc.external, nil)
		require.NoError(t, err)
		require.Equal(t, tc.count, total)
		require.Len(t, rows, int(min(tc.count, 1)))
		for _, row := range rows {
			if tc.external != nil {
				require.Equal(t, *tc.external, row.AgentID == nil || *row.AgentID == "")
			}
		}
	}
}
