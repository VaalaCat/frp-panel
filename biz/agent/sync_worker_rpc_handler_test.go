package agent

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

func TestWorkerChangedAcknowledgesReceipt(t *testing.T) {
	data, err := proto.Marshal(&pb.WorkerChanged{WorkerId: "one", Version: 7})
	require.NoError(t, err)
	instance := app.NewApp()
	controller := &notificationTestController{}
	instance.SetAgentController(controller)
	response := HandleMasterMessage(app.NewContext(context.Background(), instance), &pb.MasterMessage{Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: pb.Event_EVENT_WORKER_CHANGED, Data: data})
	require.EqualValues(t, 1, controller.requests.Load())
	require.Equal(t, pb.Event_EVENT_WORKER_CHANGED, response.GetEvent())
	result := &pb.CommonResponse{}
	require.NoError(t, proto.Unmarshal(response.GetData(), result))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, result.GetStatus().GetCode())
}

func TestWorkerChangedRejectsInvalidPayloadOrMissingController(t *testing.T) {
	noID, _ := proto.Marshal(&pb.WorkerChanged{Version: 1})
	noVersion, _ := proto.Marshal(&pb.WorkerChanged{WorkerId: "one"})
	valid, _ := proto.Marshal(&pb.WorkerChanged{WorkerId: "one", Version: 1})
	for _, test := range []struct {
		name string
		data []byte
		code codes.Code
	}{
		{name: "empty", code: codes.InvalidArgument},
		{name: "malformed", data: []byte{0xff}, code: codes.InvalidArgument},
		{name: "empty id", data: noID, code: codes.InvalidArgument},
		{name: "zero version", data: noVersion, code: codes.InvalidArgument},
		{name: "missing controller", data: valid, code: codes.Unavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := HandleMasterMessage(app.NewContext(context.Background(), app.NewApp()), &pb.MasterMessage{Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: pb.Event_EVENT_WORKER_CHANGED, Data: test.data})
			require.Equal(t, pb.Event_EVENT_ERROR, response.GetEvent())
			failure := &pb.ControlError{}
			require.NoError(t, proto.Unmarshal(response.GetData(), failure))
			require.EqualValues(t, test.code, failure.GetCode())
		})
	}
}
