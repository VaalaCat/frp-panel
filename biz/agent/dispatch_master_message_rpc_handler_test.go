package agent

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

type notificationTestController struct{ requests atomic.Int32 }

func (c *notificationTestController) Run(context.Context) {}

func (c *notificationTestController) RequestReport() {}

func (c *notificationTestController) RequestSync() { c.requests.Add(1) }

func TestHandleMasterMessageRouting(t *testing.T) {
	instance := app.NewApp()
	for _, test := range []struct {
		name    string
		message *pb.MasterMessage
		event   pb.Event
	}{
		{"ping", &pb.MasterMessage{Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: pb.Event_EVENT_PING}, pb.Event_EVENT_PONG},
		{"unknown event", &pb.MasterMessage{Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: pb.Event(-1)}, pb.Event_EVENT_ERROR},
		{"nil message", nil, pb.Event_EVENT_ERROR},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := HandleMasterMessage(app.NewContext(context.Background(), instance), test.message)
			require.NotNil(t, response)
			require.Equal(t, test.event, response.GetEvent())
			if test.event == pb.Event_EVENT_ERROR {
				failure := &pb.ControlError{}
				require.NoError(t, proto.Unmarshal(response.GetData(), failure))
				require.EqualValues(t, codes.Unimplemented, failure.GetCode())
			}
		})
	}
	controller := &notificationTestController{}
	instance.SetAgentController(controller)
	for _, event := range []pb.Event{pb.Event_EVENT_PING, pb.Event_EVENT_FRPCLIENT_CHANGED, pb.Event_EVENT_FRPSERVER_CHANGED, pb.Event_EVENT_WORKER_CHANGED, pb.Event_EVENT_START_AGENT, pb.Event_EVENT_STOP_AGENT, pb.Event(-1)} {
		// 消息级过滤先于分发，通知即使携带非法参数也不返回错误或触发业务。
		require.Nil(t, HandleMasterMessage(app.NewContext(context.Background(), instance), &pb.MasterMessage{Kind: pb.MessageKind_MESSAGE_KIND_NOTIFICATION, Event: event, Data: []byte{0xff}}))
	}
	require.Zero(t, controller.requests.Load())
}
