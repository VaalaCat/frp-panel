package agent

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestAgentStateChangedRequiresControllerAndValidPayload(t *testing.T) {
	for _, event := range []pb.Event{pb.Event_EVENT_START_AGENT, pb.Event_EVENT_STOP_AGENT} {
		desired := pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING
		if event == pb.Event_EVENT_STOP_AGENT {
			desired = pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED
		}
		good := &pb.AgentInfo{AgentId: "agent", Version: 2, DesiredState: desired}
		for _, test := range []struct {
			name      string
			info      *pb.AgentInfo
			installed bool
			success   bool
		}{
			{"valid", good, true, true}, {"missing controller", good, false, false}, {"empty", nil, true, false},
			{"foreign identity", &pb.AgentInfo{AgentId: "foreign", Version: 2, DesiredState: desired}, true, false},
			{"zero version", &pb.AgentInfo{AgentId: "agent", DesiredState: desired}, true, false},
			{"mismatched state", &pb.AgentInfo{AgentId: "agent", Version: 2, DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_UNSPECIFIED}, true, false},
		} {
			t.Run(event.String()+"/"+test.name, func(t *testing.T) {
				instance := newSyncTestApp(nil)
				controller := &notificationTestController{}
				if test.installed {
					instance.SetAgentController(controller)
				}
				data, err := proto.Marshal(test.info)
				require.NoError(t, err)
				response := HandleMasterMessage(app.NewContext(context.Background(), instance), &pb.MasterMessage{Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: event, Data: data})
				if test.success {
					require.Equal(t, event, response.GetEvent())
					require.EqualValues(t, 1, controller.requests.Load())
				} else {
					require.Equal(t, pb.Event_EVENT_ERROR, response.GetEvent())
					require.Zero(t, controller.requests.Load())
				}
			})
		}
	}
}
