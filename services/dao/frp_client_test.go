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
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

func newFRPClientTestContext(t *testing.T) (*app.Context, models.UserInfo) {
	t.Helper()
	ctx, owner := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}, &models.Worker{}, &models.FRPClient{}, &models.FRPClientProxy{}, &models.FRPClientVisitor{}))
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a1", Name: "home", Secret: "secret"}))
	return ctx, owner
}

func frpClientRecord(id string) *models.FRPClient {
	return &models.FRPClient{ConfigMode: models.FRPConfigModeRaw, FRPClientID: id, Name: "client", ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, RawConfig: []byte("# preserved\r\n invalid")}
}

func TestFRPClientBindingAndOwnership(t *testing.T) {
	ctx, owner := newFRPClientTestContext(t)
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
			record := frpClientRecord(tc.name)
			record.AgentID = tc.agent
			record.OwnerUserID = 999
			record.TenantID = 999
			record.Version = 99
			err := NewMutation(ctx).CreateFRPClient(tc.user, record)
			if !tc.ok {
				require.Error(t, err)
				_, err = NewQuery(ctx).GetFRPClient(tc.user, record.FRPClientID)
				require.ErrorIs(t, err, gorm.ErrRecordNotFound)
				return
			}
			require.NoError(t, err)
			got, err := NewQuery(ctx).GetFRPClient(owner, record.FRPClientID)
			require.NoError(t, err)
			require.Equal(t, owner.GetUserID(), got.OwnerUserID)
			require.Equal(t, owner.GetTenantID(), got.TenantID)
			require.EqualValues(t, 1, got.Version)
			require.Equal(t, record.RawConfig, got.RawConfig)
			require.Equal(t, tc.agent, got.AgentID)
			for _, other := range []models.UserInfo{&models.UserEntity{UserID: 2, TenantID: 1}, &models.UserEntity{UserID: 1, TenantID: 2}} {
				_, err = NewQuery(ctx).GetFRPClient(other, record.FRPClientID)
				require.ErrorIs(t, err, gorm.ErrRecordNotFound)
				require.ErrorIs(t, NewMutation(ctx).UpdateFRPClient(other, 1, record), gorm.ErrRecordNotFound)
			}
		})
	}
	zero := &models.UserEntity{UserID: 3, TenantID: 0}
	require.NoError(t, NewMutation(ctx).CreateAgent(zero, &models.Agent{AgentID: "zero", Name: "zero", Secret: "secret"}))
	record := frpClientRecord("zero")
	record.AgentID = lo.ToPtr("zero")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(zero, record))
	got, err := NewQuery(ctx).GetFRPClient(zero, "zero")
	require.NoError(t, err)
	require.Zero(t, got.TenantID)
}

func TestFRPClientConcurrentVersionAndUpdateWhitelist(t *testing.T) {
	ctx, owner := newFRPClientTestContext(t)
	record := frpClientRecord("one")
	record.AgentID = lo.ToPtr("a1")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, record))
	workers := pool.NewWithResults[error]().WithMaxGoroutines(4)
	for i := range 4 {
		workers.Go(func() error {
			changed := *record
			changed.Name = fmt.Sprintf("winner-%d", i)
			changed.RawConfig = []byte(changed.Name)
			changed.AgentID = nil
			changed.OwnerUserID = 99
			changed.TenantID = 99
			return NewMutation(ctx).UpdateFRPClient(owner, 1, &changed)
		})
	}
	successes := 0
	for _, err := range workers.Wait() {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrFRPClientVersionConflict)
		}
	}
	require.Equal(t, 1, successes)
	got, err := NewQuery(ctx).GetFRPClient(owner, "one")
	require.NoError(t, err)
	require.EqualValues(t, 2, got.Version)
	require.Equal(t, got.Name, string(got.RawConfig))
	require.Nil(t, got.AgentID)
	require.Equal(t, owner.GetUserID(), got.OwnerUserID)
	require.Equal(t, owner.GetTenantID(), got.TenantID)
}

func TestFRPClientUpdateBinding(t *testing.T) {
	ctx, owner := newFRPClientTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a2", Name: "other", Secret: "secret"}))
	record := frpClientRecord("binding")
	record.AgentID = lo.ToPtr("a1")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, record))

	record.AgentID = lo.ToPtr("a2")
	require.NoError(t, NewMutation(ctx).UpdateFRPClient(owner, 1, record))
	saved, err := NewQuery(ctx).GetFRPClient(owner, record.FRPClientID)
	require.NoError(t, err)
	require.NotNil(t, saved.AgentID)
	require.Equal(t, "a2", *saved.AgentID)
	require.EqualValues(t, 2, saved.Version)

	record.AgentID = nil
	require.NoError(t, NewMutation(ctx).UpdateFRPClient(owner, 2, record))
	saved, err = NewQuery(ctx).GetFRPClient(owner, record.FRPClientID)
	require.NoError(t, err)
	require.Nil(t, saved.AgentID)
	require.EqualValues(t, 3, saved.Version)

	record.AgentID = lo.ToPtr("missing")
	require.Error(t, NewMutation(ctx).UpdateFRPClient(owner, 3, record))
	saved, err = NewQuery(ctx).GetFRPClient(owner, record.FRPClientID)
	require.NoError(t, err)
	require.Nil(t, saved.AgentID)
	require.EqualValues(t, 3, saved.Version)
}

func TestFRPClientDeleteComparesVersionAndOwner(t *testing.T) {
	ctx, owner := newFRPClientTestContext(t)
	record := frpClientRecord("delete")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, record))

	require.ErrorIs(t, NewMutation(ctx).DeleteFRPClient(owner, record.FRPClientID, 2), ErrFRPClientVersionConflict)
	_, err := NewQuery(ctx).GetFRPClient(owner, record.FRPClientID)
	require.NoError(t, err)

	other := &models.UserEntity{UserID: owner.GetUserID() + 1, TenantID: owner.GetTenantID(), Status: models.STATUS_NORMAL}
	require.ErrorIs(t, NewMutation(ctx).DeleteFRPClient(other, record.FRPClientID, 1), gorm.ErrRecordNotFound)
	require.NoError(t, NewMutation(ctx).DeleteFRPClient(owner, record.FRPClientID, 1))
	_, err = NewQuery(ctx).GetFRPClient(owner, record.FRPClientID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.ErrorIs(t, NewMutation(ctx).DeleteFRPClient(owner, record.FRPClientID, 1), gorm.ErrRecordNotFound)

	for _, args := range []struct {
		user    models.UserInfo
		id      string
		version int64
	}{{nil, "delete", 1}, {owner, "", 1}, {owner, "delete", 0}} {
		require.Error(t, NewMutation(ctx).DeleteFRPClient(args.user, args.id, args.version))
	}
}

func TestFRPClientUpdateAndDeleteUseOneVersion(t *testing.T) {
	ctx, owner := newFRPClientTestContext(t)
	record := frpClientRecord("race")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, record))

	workers := pool.NewWithResults[error]().WithMaxGoroutines(2)
	workers.Go(func() error {
		changed := *record
		changed.Name = "updated"
		return NewMutation(ctx).UpdateFRPClient(owner, 1, &changed)
	})
	workers.Go(func() error {
		return NewMutation(ctx).DeleteFRPClient(owner, record.FRPClientID, 1)
	})
	errs := workers.Wait()
	require.Len(t, errs, 2)
	require.Equal(t, 1, lo.CountBy(errs, func(err error) bool { return err == nil }))

	saved, err := NewQuery(ctx).GetFRPClient(owner, record.FRPClientID)
	if err == nil {
		require.Equal(t, "updated", saved.Name)
		require.EqualValues(t, 2, saved.Version)
		require.Contains(t, errs, ErrFRPClientVersionConflict)
		return
	}
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.True(t, lo.SomeBy(errs, func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }))
}

func TestFRPClientPaginationAndErrors(t *testing.T) {
	ctx, owner := newFRPClientTestContext(t)
	for _, id := range []string{"a", "b", "c"} {
		require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, frpClientRecord(id)))
	}
	require.NoError(t, NewMutation(ctx).CreateFRPClient(&models.UserEntity{UserID: 2, TenantID: 1}, frpClientRecord("foreign")))
	for _, tc := range []struct{ page, size, count int }{{0, 0, 3}, {2, 1, 1}, {4, 1, 0}, {1, 100, 3}} {
		rows, total, err := NewQuery(ctx).ListFRPClients(owner, tc.page, tc.size, "", nil, nil, nil)
		require.NoError(t, err)
		require.EqualValues(t, 3, total)
		require.Len(t, rows, tc.count)
		if tc.page == 2 {
			require.Equal(t, "b", rows[0].FRPClientID)
		}
	}
	for _, tc := range [][2]int{{-1, 20}, {1, -1}, {1, 101}} {
		_, _, err := NewQuery(ctx).ListFRPClients(owner, tc[0], tc[1], "", nil, nil, nil)
		require.Error(t, err)
	}
	require.Error(t, NewMutation(ctx).CreateFRPClient(owner, nil))
	require.Error(t, NewMutation(ctx).CreateFRPClient(nil, frpClientRecord("invalid")))
	require.Error(t, NewMutation(ctx).UpdateFRPClient(owner, 0, frpClientRecord("a")))
	require.Error(t, NewMutation(ctx).UpdateFRPClient(owner, 1, nil))
	_, err := NewQuery(ctx).GetFRPClient(nil, "a")
	require.Error(t, err)
	_, _, err = NewQuery(ctx).ListFRPClients(nil, 0, 0, "", nil, nil, nil)
	require.Error(t, err)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Exec("CREATE TRIGGER reject_frp_update BEFORE UPDATE ON frp_clients BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	changed := frpClientRecord("a")
	changed.Name = "not saved"
	changed.Version = 1
	require.Error(t, NewMutation(ctx).UpdateFRPClient(owner, 1, changed))
	require.EqualValues(t, 1, changed.Version)
	got, err := NewQuery(ctx).GetFRPClient(owner, "a")
	require.NoError(t, err)
	require.Equal(t, "client", got.Name)
	require.EqualValues(t, 1, got.Version)
	require.NoError(t, db.Migrator().DropTable(&models.FRPClient{}))
	failed := frpClientRecord("failed")
	failed.AgentID = lo.ToPtr("a1")
	require.Error(t, NewMutation(ctx).CreateFRPClient(owner, failed))
	_, _, err = NewQuery(ctx).ListFRPClients(owner, 0, 0, "", nil, nil, nil)
	require.Error(t, err)
	agent, err := NewQuery(ctx).GetAgent(owner, "a1")
	require.NoError(t, err)
	require.Equal(t, "secret", agent.Secret)
}

func TestFRPClientListFiltersByServer(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	for index, id := range []string{"entry-a", "entry-b"} {
		require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: id, Name: id, ConnectURLs: []string{"tcp://" + id + ".test:7000"}, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000})}))
		_, err := NewMutation(ctx).CreateFRPService(owner, FRPServicePlacement{AgentID: "a1", FRPServerID: id}, serviceTestSource(id, "tcp", 18080+index), "")
		require.NoError(t, err)
	}
	manual := structuredFRPClient("manual", v1.ClientCommonConfig{})
	manual.FRPServerID = lo.ToPtr("entry-a")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, manual))

	rows, total, err := NewQuery(ctx).ListFRPClients(owner, 1, 20, "", nil, []string{"entry-a"}, nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.Equal(t, "entry-a", lo.FromPtr(row.FRPServerID))
		require.Equal(t, row.FRPClientID != "manual", row.ToPB().GetCreatedByService())
	}

	_, total, err = NewQuery(ctx).ListFRPClients(owner, 1, 20, "", nil, nil, nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
}

func TestFRPClientDAOUsesRequestCancellation(t *testing.T) {
	ctx, owner := newFRPClientTestContext(t)
	record := frpClientRecord("saved")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, record))
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	httpCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	httpCtx.Request = httptest.NewRequest("POST", "/", nil).WithContext(canceled)
	requestCtx := app.NewContext(httpCtx, ctx.GetApp())
	require.ErrorIs(t, NewMutation(requestCtx).CreateFRPClient(owner, frpClientRecord("canceled")), context.Canceled)
	require.ErrorIs(t, NewMutation(requestCtx).UpdateFRPClient(owner, 1, record), context.Canceled)
	_, err := NewQuery(requestCtx).GetFRPClient(owner, "saved")
	require.ErrorIs(t, err, context.Canceled)
	_, _, err = NewQuery(requestCtx).ListFRPClients(owner, 0, 0, "", nil, nil, nil)
	require.ErrorIs(t, err, context.Canceled)
}
