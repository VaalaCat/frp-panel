package agent

import (
	"bytes"
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/protobuf/proto"
)

func TestHandleMasterMessageRoutesTunnelDialToDisabledHandler(t *testing.T) {
	appInstance := app.NewApp()
	requestData, err := proto.Marshal(&pb.TunnelDialRequest{
		SessionId: "session-disabled",
		Host:      "127.0.0.1",
		Port:      8080,
	})
	if err != nil {
		t.Fatalf("marshal tunnel dial request: %v", err)
	}

	response := HandleMasterMessage(app.NewContext(context.Background(), appInstance), &pb.MasterMessage{
		Event: pb.Event_EVENT_START_TUNNEL_DIAL,
		Data:  requestData,
	})
	if response == nil {
		t.Fatal("HandleMasterMessage() response = nil")
	}
	if response.GetEvent() != pb.Event_EVENT_ERROR {
		t.Fatalf("response event = %s, want EVENT_ERROR", response.GetEvent())
	}
	if !bytes.Contains(response.GetData(), []byte("remote dial is disabled")) {
		t.Fatalf("response data = %q, want disabled error", response.GetData())
	}
	if bytes.Contains(response.GetData(), []byte("unknown event")) {
		t.Fatalf("tunnel dial was treated as unknown event: %q", response.GetData())
	}
}

func TestHandleMasterMessageKeepsUnknownEventBehavior(t *testing.T) {
	response := HandleMasterMessage(app.NewContext(context.Background(), app.NewApp()), &pb.MasterMessage{Event: pb.Event(9999)})
	if response == nil {
		t.Fatal("HandleMasterMessage() response = nil")
	}
	if response.GetEvent() != pb.Event_EVENT_ERROR {
		t.Fatalf("response event = %s, want EVENT_ERROR", response.GetEvent())
	}
	failure := &pb.ControlError{}
	if err := proto.Unmarshal(response.GetData(), failure); err != nil {
		t.Fatal(err)
	}
	if got, want := failure.GetMessage(), "agent event is not implemented"; got != want {
		t.Fatalf("response data = %q, want %q", got, want)
	}
}

func TestStartTunnelDialReturnsDisabledBeforeRPCDependency(t *testing.T) {
	appInstance := app.NewApp()
	ctx := app.NewContext(context.Background(), appInstance)

	response, err := StartTunnelDial(ctx, &pb.TunnelDialRequest{
		SessionId: "session-direct",
		Host:      "127.0.0.1",
		Port:      8080,
	})
	if response != nil {
		t.Fatalf("response = %v, want nil", response)
	}
	if err == nil || err.Error() != "remote dial is disabled, please set AGENT_FEATURES_ENABLE_REMOTE_DIAL=true to enable remote dial" {
		t.Fatalf("error = %v, want stable disabled error", err)
	}
}
