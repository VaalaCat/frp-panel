package agent_test

import (
	"testing"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/master"
	"github.com/stretchr/testify/require"
)

func TestListAgentMetrics(t *testing.T) {
	stream := &frptest.NotificationStream{}
	ctx, user := frptest.NewContext(t, stream)
	instance := ctx.GetApp()
	cache := master.NewAgentMetricsCache(instance.GetControlConnections())
	instance.SetAgentMetricsCache(cache)
	frptest.AddAgent(t, ctx, user, "edge", stream)
	frptest.AddAgent(t, ctx, &models.UserEntity{TenantID: 1, UserID: 2}, "other-owner", stream)
	frptest.AddAgent(t, ctx, &models.UserEntity{TenantID: 2, UserID: 1}, "other-tenant", stream)
	for id, session := range map[string]string{"a1": "session", "edge": "session-edge", "other-owner": "session-other-owner", "other-tenant": "session-other-tenant"} {
		for seq := uint64(1); seq <= 2; seq++ {
			require.NoError(t, cache.Save(id, session, seq, &pb.AgentMetrics{SampledAtMs: int64(seq)}))
		}
	}
	for i, id := range []string{"a1", "edge"} {
		response, err := agent.ListAgents(ctx, &pb.ListAgentsRequest{Page: int32(i + 1), PageSize: 1})
		require.NoError(t, err)
		require.EqualValues(t, 2, response.GetTotal())
		require.Len(t, response.GetAgents(), 1)
		info := response.Agents[0]
		require.Equal(t, id, info.GetAgentId())
		require.EqualValues(t, 2, info.GetLatestMetrics().GetMetrics().GetSampledAtMs())
	}
}
