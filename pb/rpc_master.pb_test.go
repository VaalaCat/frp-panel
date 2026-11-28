package pb

import (
	"bytes"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type protoFieldContract struct {
	name            protoreflect.Name
	number          protoreflect.FieldNumber
	kind            protoreflect.Kind
	messageFullName protoreflect.FullName
}

func assertProtoFieldContracts(t *testing.T, message protoreflect.MessageDescriptor, wants []protoFieldContract) {
	t.Helper()

	for _, want := range wants {
		t.Run(string(want.name), func(t *testing.T) {
			field := message.Fields().ByName(want.name)
			if field == nil {
				t.Fatalf("%s.%s field not found", message.FullName(), want.name)
			}
			if got := field.Number(); got != want.number {
				t.Fatalf("%s.%s number = %d, want %d", message.FullName(), want.name, got, want.number)
			}
			if got := field.Kind(); got != want.kind {
				t.Fatalf("%s.%s kind = %s, want %s", message.FullName(), want.name, got, want.kind)
			}
			if want.messageFullName == "" {
				return
			}
			if field.Message() == nil {
				t.Fatalf("%s.%s message descriptor not found", message.FullName(), want.name)
			}
			if got := field.Message().FullName(); got != want.messageFullName {
				t.Fatalf("%s.%s message type = %s, want %s", message.FullName(), want.name, got, want.messageFullName)
			}
		})
	}
}

func TestTunnelEventDescriptor(t *testing.T) {
	eventDescriptor := File_rpc_master_proto.Enums().ByName("Event")
	if eventDescriptor == nil {
		t.Fatal("Event enum descriptor not found")
	}

	valueDescriptor := eventDescriptor.Values().ByNumber(31)
	if valueDescriptor == nil {
		t.Fatal("Event value 31 not found")
	}
	if got, want := string(valueDescriptor.Name()), "EVENT_START_TUNNEL_DIAL"; got != want {
		t.Fatalf("Event value 31 name = %q, want %q", got, want)
	}
	if got, want := Event_EVENT_START_TUNNEL_DIAL.Number(), valueDescriptor.Number(); got != want {
		t.Fatalf("Event_EVENT_START_TUNNEL_DIAL number = %d, descriptor number = %d", got, want)
	}
}

func TestTunnelWireFieldDescriptors(t *testing.T) {
	tests := []struct {
		name       string
		descriptor protoreflect.MessageDescriptor
		fields     []protoFieldContract
	}{
		{
			name:       "TunnelDialRequest",
			descriptor: (&TunnelDialRequest{}).ProtoReflect().Descriptor(),
			fields: []protoFieldContract{
				{name: "session_id", number: 1, kind: protoreflect.StringKind},
				{name: "net", number: 2, kind: protoreflect.StringKind},
				{name: "host", number: 3, kind: protoreflect.StringKind},
				{name: "port", number: 4, kind: protoreflect.Uint32Kind},
			},
		},
		{
			name:       "TunnelMessage",
			descriptor: (&TunnelMessage{}).ProtoReflect().Descriptor(),
			fields: []protoFieldContract{
				{name: "base", number: 1, kind: protoreflect.MessageKind, messageFullName: "master.AgentBase"},
				{name: "session_id", number: 2, kind: protoreflect.StringKind},
				{name: "data", number: 3, kind: protoreflect.BytesKind},
				{name: "close", number: 4, kind: protoreflect.BoolKind},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, want := tt.descriptor.FullName(), protoreflect.FullName("master."+tt.name); got != want {
				t.Fatalf("message full name = %s, want %s", got, want)
			}
			assertProtoFieldContracts(t, tt.descriptor, tt.fields)
		})
	}
}

func TestTunnelDialRequestRoundTrip(t *testing.T) {
	want := &TunnelDialRequest{
		SessionId: "session-123",
		Net:       "tcp",
		Host:      "127.0.0.1",
		Port:      ^uint32(0),
	}

	encoded, err := proto.Marshal(want)
	if err != nil {
		t.Fatalf("marshal TunnelDialRequest: %v", err)
	}

	got := new(TunnelDialRequest)
	if err := proto.Unmarshal(encoded, got); err != nil {
		t.Fatalf("unmarshal TunnelDialRequest: %v", err)
	}
	if !proto.Equal(got, want) {
		t.Fatalf("TunnelDialRequest round trip = %v, want %v", got, want)
	}
}

func TestTunnelMessageRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		want *TunnelMessage
	}{
		{
			name: "payload with agent base",
			want: &TunnelMessage{
				Base: &AgentBase{
					AgentId: "agent-123",
					Secret:  "secret-123",
				},
				SessionId: "session-123",
				Data:      []byte{0x00, 0x01, 0xff},
			},
		},
		{
			name: "close with empty payload",
			want: &TunnelMessage{
				SessionId: "session-close",
				Data:      []byte{},
				Close:     true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded, err := proto.Marshal(tt.want)
			if err != nil {
				t.Fatalf("marshal TunnelMessage: %v", err)
			}

			got := new(TunnelMessage)
			if err := proto.Unmarshal(encoded, got); err != nil {
				t.Fatalf("unmarshal TunnelMessage: %v", err)
			}
			if !proto.Equal(got, tt.want) {
				t.Fatalf("TunnelMessage round trip = %v, want %v", got, tt.want)
			}
			if !bytes.Equal(got.GetData(), tt.want.GetData()) {
				t.Fatalf("TunnelMessage data = %v, want %v", got.GetData(), tt.want.GetData())
			}
		})
	}
}

func TestTunnelServiceIsBidirectionalStream(t *testing.T) {
	serviceDescriptor := File_rpc_master_proto.Services().ByName("Master")
	if serviceDescriptor == nil {
		t.Fatal("Master service descriptor not found")
	}

	methodDescriptor := serviceDescriptor.Methods().ByName("Tunnel")
	if methodDescriptor == nil {
		t.Fatal("Master.Tunnel method descriptor not found")
	}
	if got, want := methodDescriptor.Name(), protoreflect.Name("Tunnel"); got != want {
		t.Fatalf("Master.Tunnel method name = %s, want %s", got, want)
	}
	if got, want := methodDescriptor.FullName(), protoreflect.FullName("master.Master.Tunnel"); got != want {
		t.Fatalf("Master.Tunnel full name = %s, want %s", got, want)
	}
	if got, want := methodDescriptor.Input().FullName(), protoreflect.FullName("master.TunnelMessage"); got != want {
		t.Fatalf("Master.Tunnel input type = %s, want %s", got, want)
	}
	if got, want := methodDescriptor.Output().FullName(), protoreflect.FullName("master.TunnelMessage"); got != want {
		t.Fatalf("Master.Tunnel output type = %s, want %s", got, want)
	}
	if !methodDescriptor.IsStreamingClient() {
		t.Fatal("Master.Tunnel is not client streaming")
	}
	if !methodDescriptor.IsStreamingServer() {
		t.Fatal("Master.Tunnel is not server streaming")
	}
	if got, want := Master_Tunnel_FullMethodName, "/master.Master/Tunnel"; got != want {
		t.Fatalf("Master.Tunnel gRPC full method name = %q, want %q", got, want)
	}

	var client Master_TunnelClient
	var server Master_TunnelServer
	_ = client
	_ = server
}
