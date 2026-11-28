package rpc

import (
	"context"
	"fmt"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/google/uuid"
	"github.com/sourcegraph/conc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// CallAgentTyped 调用指定 Agent，并将响应载荷解码到 response。
func CallAgentTyped[R common.RespType](ctx *app.Context, agentID string, event pb.Event, request proto.Message, response *R) error {
	result, err := CallAgent(ctx, agentID, event, request)
	if err != nil {
		return err
	}
	message, ok := any(response).(proto.Message)
	if !ok {
		return fmt.Errorf("type does not implement proto.Message")
	}
	return proto.Unmarshal(result.GetData(), message)
}

type pendingAgentRequest struct {
	connector *defs.Connector
	event     pb.Event
	response  chan *pb.AgentMessage
}

func GetAgentConnector(instance app.Application, agentID string) (*defs.Connector, error) {
	if instance.GetControlConnections() == nil {
		return nil, status.Error(codes.Unavailable, "agent control unavailable")
	}
	connector := instance.GetControlConnections().Get(agentID)
	if connector == nil {
		return nil, status.Error(codes.Unavailable, "agent offline")
	}
	return connector, nil
}

func CallAgent(ctx *app.Context, agentID string, event pb.Event, message proto.Message) (*pb.AgentMessage, error) {
	connector, err := GetAgentConnector(ctx.GetApp(), agentID)
	if err != nil {
		return nil, err
	}
	return CallAgentConnector(ctx, connector, event, message)
}

func responseEvent(event pb.Event) pb.Event {
	if event == pb.Event_EVENT_PING {
		return pb.Event_EVENT_PONG
	}
	return event
}

// CallAgentConnector 始终使用调用方捕获的连接，包括流清理过程。
func CallAgentConnector(ctx *app.Context, sender *defs.Connector, event pb.Event, msg proto.Message) (*pb.AgentMessage, error) {
	if sender == nil {
		return nil, defs.ErrConnectorStreamUnavailable
	}
	data, err := proto.Marshal(msg)
	if err != nil {
		logger.Logger(context.Background()).WithError(err).Errorf("cannot marshal")
		return nil, err
	}

	req := &pb.MasterMessage{
		Event:     event,
		Data:      data,
		RequestId: uuid.New().String(),
		SessionId: sender.SessionID,
		Kind:      pb.MessageKind_MESSAGE_KIND_REQUEST,
		AgentId:   sender.AgentID,
	}

	pending := &pendingAgentRequest{connector: sender, event: responseEvent(event), response: make(chan *pb.AgentMessage, 1)}
	pendingResponse := pending.response
	ctx.GetApp().GetAgentRecvMap().Store(req.RequestId, pending)
	defer ctx.GetApp().GetAgentRecvMap().Delete(req.RequestId)
	err = sender.Send(ctx, req)
	if err != nil {
		logger.Logger(context.Background()).WithError(err).Errorf("cannot send")
		if sender.TerminalError() != nil {
			ctx.GetApp().GetControlConnections().RemoveIfCurrent(sender.AgentID, sender)
		}
		return nil, err
	}
	return waitAgentResponse(ctx, sender, pendingResponse)
}

func waitAgentResponse(ctx context.Context, sender *defs.Connector, pendingResponse <-chan *pb.AgentMessage) (*pb.AgentMessage, error) {
	// 已发送请求绑定当前连接代次，不自动换连接重试。
	select {
	case resp := <-pendingResponse:
		return agentCallResponse(resp)
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-sender.Done():
		select {
		case resp := <-pendingResponse:
			return agentCallResponse(resp)
		default:
		}
		terminalErr := sender.TerminalError()
		if terminalErr == nil {
			terminalErr = defs.ErrConnectorGenerationEnded
		}
		return nil, fmt.Errorf(
			"agent %q request outcome is unknown because %w: %w",
			sender.AgentID, defs.ErrConnectorGenerationEnded, terminalErr,
		)
	}
}

func agentCallResponse(response *pb.AgentMessage) (*pb.AgentMessage, error) {
	if response.GetEvent() != pb.Event_EVENT_ERROR {
		return response, nil
	}
	failure := &pb.ControlError{}
	if err := proto.Unmarshal(response.GetData(), failure); err != nil {
		return nil, fmt.Errorf("invalid control error: %w", err)
	}
	if failure.GetCode() == 0 {
		return nil, fmt.Errorf("invalid control error code")
	}
	return nil, status.Error(codes.Code(failure.GetCode()), failure.GetMessage())
}

const agentHeartbeatTimeout = 30 * time.Second

type receivedAgentMessage struct {
	message *pb.AgentMessage
	err     error
}

type agentMessageHandler func(context.Context, app.Application, *defs.Connector, *pb.AgentMessage) error

var agentRequestHandlers = map[pb.Event]agentMessageHandler{
	pb.Event_EVENT_PING: handleAgentPing,
}

func Recv(instance app.Application, connector *defs.Connector) error {
	return receiveAgentMessages(instance, connector, agentHeartbeatTimeout)
}

func receiveAgentMessages(instance app.Application, connector *defs.Connector, timeout time.Duration) (recvErr error) {
	if connector == nil {
		return defs.ErrConnectorStreamUnavailable
	}
	defer func() { connector.Terminate(recvErr) }()
	ctx, cancel := context.WithCancel(connector.Context())
	defer cancel()
	messages := readAgentMessages(ctx, cancel, connector)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-connector.Done():
			return status.Error(codes.Canceled, "agent connection ended")
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return status.Error(codes.DeadlineExceeded, "agent heartbeat expired")
		case received := <-messages:
			if received.err != nil {
				return received.err
			}
			if err := dispatchAgentMessage(ctx, instance, connector, received.message, timeout); err != nil {
				return err
			}
			seen, _ := connector.GetLastSeenAt()
			timer.Reset(time.Until(seen.Add(timeout)))
		}
	}
}

// readAgentMessages 让服务在连接被替换时返回，随后由 gRPC 中断底层传输读写。
func readAgentMessages(ctx context.Context, cancel context.CancelFunc, connector *defs.Connector) <-chan receivedAgentMessage {
	conc.NewWaitGroup().Go(func() {
		select {
		case <-connector.Done():
			cancel()
		case <-ctx.Done():
		}
	})
	messages := make(chan receivedAgentMessage)
	conc.NewWaitGroup().Go(func() {
		for {
			message, err := connector.Recv()
			select {
			case messages <- receivedAgentMessage{message, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	})
	return messages
}

func dispatchAgentMessage(ctx context.Context, instance app.Application, connector *defs.Connector, message *pb.AgentMessage, timeout time.Duration) error {
	// 所有回复使用相同的发送时限，包括未知事件错误。
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if connector.TerminalError() != nil || instance.GetControlConnections().Get(connector.AgentID) != connector {
		return status.Error(codes.Canceled, "agent connection replaced")
	}
	if message == nil || message.GetAgentId() != connector.AgentID || message.GetSessionId() != connector.SessionID {
		return status.Error(codes.InvalidArgument, "agent identity or session mismatch")
	}
	handler := agentKindHandlers[message.GetKind()]
	if handler == nil {
		return status.Error(codes.InvalidArgument, "invalid agent message kind")
	}
	return handler(ctx, instance, connector, message)
}

type agentKindHandler func(context.Context, app.Application, *defs.Connector, *pb.AgentMessage) error

var agentKindHandlers = map[pb.MessageKind]agentKindHandler{
	pb.MessageKind_MESSAGE_KIND_RESPONSE:     handleAgentResponse,
	pb.MessageKind_MESSAGE_KIND_REQUEST:      handleAgentRequest,
	pb.MessageKind_MESSAGE_KIND_NOTIFICATION: handleAgentNotification,
}

func handleAgentResponse(ctx context.Context, instance app.Application, connector *defs.Connector, message *pb.AgentMessage) error {
	if message.GetRequestId() == "" {
		return status.Error(codes.InvalidArgument, "response request id required")
	}
	value, ok := instance.GetAgentRecvMap().Load(message.GetRequestId())
	if !ok {
		return nil
	}
	pending, ok := value.(*pendingAgentRequest)
	if !ok || pending.connector != connector || (message.GetEvent() != pending.event && message.GetEvent() != pb.Event_EVENT_ERROR) {
		return nil
	}
	select {
	case pending.response <- message:
	default:
	}
	return nil
}

func handleAgentRequest(ctx context.Context, instance app.Application, connector *defs.Connector, message *pb.AgentMessage) error {
	if message.GetRequestId() == "" {
		return status.Error(codes.InvalidArgument, "request id required")
	}
	handler := agentRequestHandlers[message.GetEvent()]
	if handler == nil {
		return sendAgentError(ctx, connector, message, codes.Unimplemented, "agent event is not implemented")
	}
	return handler(ctx, instance, connector, message)
}

func handleAgentNotification(ctx context.Context, instance app.Application, connector *defs.Connector, message *pb.AgentMessage) error {
	if message.GetRequestId() != "" {
		return status.Error(codes.InvalidArgument, "notification must not have a request id")
	}
	// 当前没有业务通知处理；未知通知不会完成正在等待的请求。
	return nil
}

func handleAgentPing(ctx context.Context, instance app.Application, connector *defs.Connector, message *pb.AgentMessage) error {
	seen := time.Now()
	if err := dao.NewMutation(app.NewContext(ctx, instance)).UpdateAgentLastSeenAt(connector.AgentID, seen); err != nil {
		return err
	}
	connector.UpdateLastSeenAt(seen)
	return connector.Send(ctx, &pb.MasterMessage{AgentId: connector.AgentID, SessionId: connector.SessionID,
		RequestId: message.GetRequestId(), Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: pb.Event_EVENT_PONG})
}

func sendAgentError(ctx context.Context, connector *defs.Connector, message *pb.AgentMessage, code codes.Code, description string) error {
	data, _ := proto.Marshal(&pb.ControlError{Code: int32(code), Message: description})
	return connector.Send(ctx, &pb.MasterMessage{AgentId: connector.AgentID, SessionId: connector.SessionID,
		RequestId: message.GetRequestId(), Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: pb.Event_EVENT_ERROR, Data: data})
}
