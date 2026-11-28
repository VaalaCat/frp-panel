package models

import (
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestAgentFromPB(t *testing.T) {
	for _, tc := range []struct {
		name string
		info *pb.AgentInfo
	}{
		{"populated", &pb.AgentInfo{
			AgentId: "a1", Name: "home", TenantId: 2, OwnerUserId: 3,
			DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED, Version: 4,
			Connection: &pb.AgentConnectionInfo{Online: true, SessionId: "session"},
		}},
		{"empty", &pb.AgentInfo{}},
		{"nil", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			createdAt := time.Unix(100, 0)
			updatedAt := time.Unix(200, 0)
			agent := &Agent{
				AgentID: "old", Name: "old", TenantID: 9, OwnerUserID: 9,
				Secret: "secret", CreatedAt: createdAt, UpdatedAt: updatedAt,
			}
			require.Same(t, agent, agent.FromPB(tc.info))
			expected := &pb.AgentInfo{
				AgentId: tc.info.GetAgentId(), Name: tc.info.GetName(),
				TenantId: tc.info.GetTenantId(), OwnerUserId: tc.info.GetOwnerUserId(),
				DesiredState: tc.info.GetDesiredState(), Version: tc.info.GetVersion(),
			}
			require.True(t, proto.Equal(expected, agent.ToPB()))
			require.Equal(t, "secret", agent.Secret)
			require.Equal(t, createdAt, agent.CreatedAt)
			require.Equal(t, updatedAt, agent.UpdatedAt)
		})
	}
}
