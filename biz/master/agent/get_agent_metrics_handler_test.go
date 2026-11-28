package agent_test

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/master"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGetAgentMetrics(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{})
	instance := ctx.GetApp()
	cache := master.NewAgentMetricsCache(instance.GetControlConnections())
	instance.SetAgentMetricsCache(cache)
	frptest.AddAgent(t, ctx, user, "empty", &frptest.NotificationStream{})
	for seq := uint64(1); seq <= 2; seq++ {
		require.NoError(t, cache.Save("a1", "session", seq, &pb.AgentMetrics{SampledAtMs: int64(seq)}))
	}
	req := &pb.GetAgentRequest{AgentId: "a1"}
	response, err := agent.GetAgentMetrics(ctx, req)
	require.NoError(t, err)
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
	require.Len(t, response.Samples, 2)
	for i, sample := range response.Samples {
		require.EqualValues(t, i+1, sample.GetMetrics().GetSampledAtMs())
	}
	response, err = agent.GetAgentMetrics(ctx, &pb.GetAgentRequest{AgentId: "empty"})
	require.NoError(t, err)
	require.NotNil(t, response.Samples)
	require.Empty(t, response.Samples)

	for _, other := range []*models.UserEntity{{TenantID: 1, UserID: 2}, {TenantID: 2, UserID: 1}} {
		otherCtx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, other), instance)
		_, err := agent.GetAgentMetrics(otherCtx, req)
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	}

	require.NoError(t, instance.GetDBManager().GetDefaultDB().AutoMigrate(&models.Network{}, &models.WireGuard{}, &models.Endpoint{}))
	_, err = agent.DeleteAgent(ctx, &pb.DeleteAgentRequest{AgentId: "a1", ExpectedVersion: 1})
	require.NoError(t, err)
	require.Empty(t, cache.Samples("a1"))
	require.Nil(t, instance.GetControlConnections().Get("a1"))
}
