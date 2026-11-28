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

func TestFRPClientChangedAcknowledgesReceipt(t *testing.T) {
	data, err := proto.Marshal(&pb.FRPClientChanged{FrpClientId: "one", Version: 7})
	require.NoError(t, err)
	instance := app.NewApp()
	controller := &notificationTestController{}
	instance.SetAgentController(controller)
	response := HandleMasterMessage(app.NewContext(context.Background(), instance), &pb.MasterMessage{Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: pb.Event_EVENT_FRPCLIENT_CHANGED, Data: data})
	require.EqualValues(t, 1, controller.requests.Load())
	require.Equal(t, pb.Event_EVENT_FRPCLIENT_CHANGED, response.GetEvent())
	result := &pb.CommonResponse{}
	require.NoError(t, proto.Unmarshal(response.GetData(), result))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, result.GetStatus().GetCode())
	require.Equal(t, "received", result.GetStatus().GetMessage())
}

func TestFRPClientChangedRejectsInvalidPayload(t *testing.T) {
	noID, _ := proto.Marshal(&pb.FRPClientChanged{Version: 1})
	noVersion, _ := proto.Marshal(&pb.FRPClientChanged{FrpClientId: "one"})
	for _, data := range [][]byte{nil, {0xff}, noID, noVersion} {
		response := HandleMasterMessage(app.NewContext(context.Background(), app.NewApp()), &pb.MasterMessage{Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: pb.Event_EVENT_FRPCLIENT_CHANGED, Data: data})
		require.Equal(t, pb.Event_EVENT_ERROR, response.GetEvent())
		failure := &pb.ControlError{}
		require.NoError(t, proto.Unmarshal(response.GetData(), failure))
		require.EqualValues(t, codes.InvalidArgument, failure.GetCode())
	}
}
