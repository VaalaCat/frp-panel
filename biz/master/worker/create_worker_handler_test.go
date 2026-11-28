package worker

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

func newWorkerV2TestContext(t *testing.T) (*app.Context, *models.UserEntity) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&models.Agent{}, &models.Worker{}, &models.FRPClient{}, &models.FRPClientProxy{}, &models.FRPClientVisitor{}))
	dbManager := models.NewDBManager(defs.DBTypeSQLite3)
	dbManager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	instance := app.NewApp()
	instance.SetDBManager(dbManager)
	owner := &models.UserEntity{UserID: 1, TenantID: 1}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, owner), instance)
	for _, agentID := range []string{"agent-a", "agent-b"} {
		require.NoError(t, dao.NewMutation(ctx).CreateAgent(owner, &models.Agent{
			AgentID: agentID,
			Name:    agentID,
			Secret:  agentID + "-secret",
		}))
	}
	return ctx, owner
}

func TestWorkerV2CRUDReturnsAgentAssignmentsAndVersion(t *testing.T) {
	ctx, _ := newWorkerV2TestContext(t)
	created, err := CreateWorkerV2(ctx, &pb.CreateWorkerRequest{
		AgentIds: []string{"agent-b", "agent-a"},
		Worker: &pb.Worker{
			Name:           proto.String("alpha"),
			CodeEntry:      proto.String("entry.js"),
			Code:           proto.String("version-1"),
			ConfigTemplate: proto.String("config-v1"),
		},
	})
	require.NoError(t, err)
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, created.GetStatus().GetCode())
	require.NotEmpty(t, created.GetWorkerId())
	require.Equal(t, created.GetWorkerId(), created.GetWorker().GetWorkerId())
	require.EqualValues(t, 1, created.GetWorker().GetVersion())
	require.Equal(t, []string{"agent-a", "agent-b"}, created.GetWorker().GetAgentIds())
	require.NotEmpty(t, created.GetWorker().GetSocket().GetAddress())

	workerID := created.GetWorkerId()
	got, err := GetWorkerV2(ctx, &pb.GetWorkerRequest{WorkerId: proto.String(workerID)})
	require.NoError(t, err)
	require.Equal(t, created.GetWorker(), got.GetWorker())

	updated, err := UpdateWorkerV2(ctx, &pb.UpdateWorkerRequest{
		ExpectedVersion: 1,
		AgentIds:        nil,
		Worker: &pb.Worker{
			WorkerId:       proto.String(workerID),
			Name:           proto.String("renamed"),
			CodeEntry:      proto.String("ignored.js"),
			Code:           proto.String("version-2"),
			ConfigTemplate: proto.String("config-v2"),
			Socket:         &pb.Socket{Address: proto.String("unix-abstract:updated")},
		},
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.GetWorker().GetVersion())
	require.Empty(t, updated.GetWorker().GetAgentIds())
	require.Equal(t, "renamed", updated.GetWorker().GetName())
	require.Equal(t, "version-2", updated.GetWorker().GetCode())
	require.Equal(t, "config-v2", updated.GetWorker().GetConfigTemplate())
	require.Equal(t, created.GetWorker().GetCodeEntry(), updated.GetWorker().GetCodeEntry())
	require.Equal(t, "unix-abstract:updated", updated.GetWorker().GetSocket().GetAddress())

	_, err = UpdateWorkerV2(ctx, &pb.UpdateWorkerRequest{
		ExpectedVersion: 1,
		AgentIds:        []string{"agent-a"},
		Worker:          &pb.Worker{WorkerId: proto.String(workerID), Name: proto.String("stale")},
	})
	require.ErrorIs(t, err, dao.ErrWorkerVersionConflict)

	deleted, err := DeleteWorkerV2(ctx, &pb.RemoveWorkerRequest{
		WorkerId:        proto.String(workerID),
		ExpectedVersion: 2,
	})
	require.NoError(t, err)
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, deleted.GetStatus().GetCode())
	_, err = GetWorkerV2(ctx, &pb.GetWorkerRequest{WorkerId: proto.String(workerID)})
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestWorkerV2ListUsesOwnerKeywordAndPagination(t *testing.T) {
	ctx, owner := newWorkerV2TestContext(t)
	for index, name := range []string{"alpha", "beta", "home_100%"} {
		workerID := string(rune('a' + index))
		_, err := CreateWorkerV2(ctx, &pb.CreateWorkerRequest{
			AgentIds: []string{"agent-a"},
			Worker:   &pb.Worker{WorkerId: proto.String(workerID), Name: proto.String(name)},
		})
		require.NoError(t, err)
	}
	foreign := &models.UserEntity{UserID: owner.UserID + 1, TenantID: owner.TenantID}
	require.NoError(t, dao.NewMutation(ctx).CreateAgent(foreign, &models.Agent{
		AgentID: "foreign-agent", Name: "foreign-agent", Secret: "foreign-secret",
	}))
	foreignCtx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, foreign), ctx.GetApp())
	_, err := CreateWorkerV2(foreignCtx, &pb.CreateWorkerRequest{
		AgentIds: []string{"foreign-agent"},
		Worker:   &pb.Worker{Name: proto.String("alpha-foreign")},
	})
	require.NoError(t, err)

	listed, err := ListWorkersV2(ctx, &pb.ListWorkersRequest{Page: proto.Int32(2), PageSize: proto.Int32(1)})
	require.NoError(t, err)
	require.EqualValues(t, 3, listed.GetTotal())
	require.Len(t, listed.GetWorkers(), 1)
	require.Equal(t, "beta", listed.GetWorkers()[0].GetName())
	require.Empty(t, listed.GetWorkers()[0].GetCode())
	require.Empty(t, listed.GetWorkers()[0].GetConfigTemplate())

	searched, err := ListWorkersV2(ctx, &pb.ListWorkersRequest{Keyword: proto.String("_%")})
	require.NoError(t, err)
	require.Zero(t, searched.GetTotal())
	literalPercent, err := ListWorkersV2(ctx, &pb.ListWorkersRequest{Keyword: proto.String("%")})
	require.NoError(t, err)
	require.EqualValues(t, 1, literalPercent.GetTotal())
}

func TestWorkerV2RejectsInvalidAssignments(t *testing.T) {
	ctx, _ := newWorkerV2TestContext(t)
	for _, test := range []struct {
		name string
		call func() error
	}{
		{name: "create without agents", call: func() error {
			_, err := CreateWorkerV2(ctx, &pb.CreateWorkerRequest{Worker: &pb.Worker{Name: proto.String("worker")}})
			return err
		}},
		{name: "create duplicate agents", call: func() error {
			_, err := CreateWorkerV2(ctx, &pb.CreateWorkerRequest{AgentIds: []string{"agent-a", "agent-a"}, Worker: &pb.Worker{Name: proto.String("worker")}})
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.Error(t, test.call())
		})
	}

	var count int64
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.Worker{}).Count(&count).Error)
	require.Zero(t, count)
}
