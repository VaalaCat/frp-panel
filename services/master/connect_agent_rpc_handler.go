package master

import (
	"io"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/geoip"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

// Connect 认证节点、登记控制连接并接收消息。
func (s *server) Connect(stream pb.Master_ConnectServer) error {
	// 1. 认证首条注册消息。
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	registration, err := s.authenticateAgent(app.NewContext(stream.Context(), s.appInstance), first)
	if err != nil {
		return err
	}
	// 2. 确认注册后发布控制连接。
	connector := defs.NewConnector(first.GetAgentId(), uuid.NewString(), stream)
	connector.ProgramVersion = registration.GetProgramVersion()
	defer connector.Terminate(nil)
	data, _ := proto.Marshal(&pb.AgentRegistered{ProtocolVersion: agentProtocolVersion})
	ack := &pb.MasterMessage{
		Event:     pb.Event_EVENT_REGISTER_AGENT,
		Kind:      pb.MessageKind_MESSAGE_KIND_RESPONSE,
		AgentId:   connector.AgentID,
		SessionId: connector.SessionID,
		RequestId: first.GetRequestId(),
		Data:      data,
	}
	connections := s.appInstance.GetControlConnections()
	if err := connections.Register(connector, func() error { return connector.Send(stream.Context(), ack) }); err != nil {
		return err
	}
	defer connections.RemoveIfCurrent(connector.AgentID, connector)
	// 3. 记录有效控制 IP 和注册时间，同时确认身份仍存在。
	var remoteIP string
	if ip := geoip.ParseRemoteIP(rpc.ConnectorAddr(connector)); ip.IsValid() {
		remoteIP = ip.String()
	}
	if err := dao.NewMutation(app.NewContext(stream.Context(), s.appInstance)).UpdateAgentRegistration(connector.AgentID, time.Now(), remoteIP); err != nil {
		return err
	}
	// 4. 接收控制消息，返回时由 gRPC 关闭底层流。
	if err := rpc.Recv(s.appInstance, connector); err != nil && err != io.EOF {
		return err
	}
	return nil
}
