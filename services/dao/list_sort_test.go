package dao

import (
	"errors"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
)

// seedSortAgents 建三个节点：名称只在大小写上不同的 beta/Alpha/beta，用来区分大小写不敏感和主键兜底。
func seedSortAgents(t *testing.T) (*app.Context, models.UserInfo) {
	t.Helper()
	ctx, owner := newDaoTestCtx(t)
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().AutoMigrate(&models.Agent{}))
	for _, row := range []models.Agent{
		{AgentID: "c", Name: "beta", Secret: "c"},
		{AgentID: "a", Name: "Alpha", Secret: "a"},
		{AgentID: "b", Name: "beta", Secret: "b"},
	} {
		require.NoError(t, NewMutation(ctx).CreateAgent(owner, &row))
	}
	return ctx, owner
}

func listSortedAgentIDs(t *testing.T, ctx *app.Context, owner models.UserInfo, sort *pb.ListSort) []string {
	t.Helper()
	rows, _, err := NewQuery(ctx).ListAgents(owner, 1, 20, "", false, sort)
	require.NoError(t, err)
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.AgentID)
	}
	return ids
}

func TestListSortDefaultsToCaseInsensitiveNameThenID(t *testing.T) {
	ctx, owner := seedSortAgents(t)
	require.Equal(t, []string{"a", "b", "c"}, listSortedAgentIDs(t, ctx, owner, nil))
}

func TestListSortDescendingKeepsIDTieBreak(t *testing.T) {
	ctx, owner := seedSortAgents(t)
	require.Equal(t, []string{"b", "c", "a"}, listSortedAgentIDs(t, ctx, owner, &pb.ListSort{Field: "name", Desc: true}))
}

func TestListSortRejectsUnknownField(t *testing.T) {
	ctx, owner := seedSortAgents(t)
	_, _, err := NewQuery(ctx).ListAgents(owner, 1, 20, "", false, &pb.ListSort{Field: "secret"})
	require.ErrorIs(t, err, ErrUnsupportedSort)

	var respErr *app.RespError
	require.True(t, errors.As(err, &respErr))
	require.Equal(t, pb.RespCode_RESP_CODE_INVALID, respErr.Code)
	require.Equal(t, "unsupported sort field", err.Error())

	require.Equal(t, []string{"a", "b", "c"}, listSortedAgentIDs(t, ctx, owner, &pb.ListSort{Field: "", Desc: true}))
}
