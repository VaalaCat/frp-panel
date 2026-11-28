package agent

import (
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/grpc/codes"
)

var masterMessageHandlers = map[pb.Event]func(*app.Context, *pb.MasterMessage) *pb.AgentMessage{
	pb.Event_EVENT_CREATE_WIREGUARD: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, CreateWireGuard)
	},
	pb.Event_EVENT_UPDATE_WIREGUARD: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, UpdateWireGuard)
	},
	pb.Event_EVENT_DELETE_WIREGUARD: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, DeleteWireGuard)
	},
	pb.Event_EVENT_RESTART_WIREGUARD: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, RestartWireGuard)
	},
	pb.Event_EVENT_GET_WIREGUARD_RUNTIME_INFO: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, GetWireGuardRuntimeInfo)
	},
	pb.Event_EVENT_PULL_WIREGUARD_CONFIG: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, PullWireGuardConfigEvent)
	},
	pb.Event_EVENT_WG_DIAGNOSE: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, WGDiagnoseEvent)
	},
	pb.Event_EVENT_START_PTY_CONNECT: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, StartPTYConnect)
	},
	pb.Event_EVENT_START_TUNNEL_DIAL: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, StartTunnelDial)
	},
	pb.Event_EVENT_START_STREAM_LOG: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, StartStreamLog)
	},
	pb.Event_EVENT_STOP_STREAM_LOG: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, StopStreamLog)
	},
	pb.Event_EVENT_UPGRADE_FRPP: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, UpgradeFrpp)
	},
	pb.Event_EVENT_INSTALL_WORKERD: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, InstallWorkerd)
	},
	pb.Event_EVENT_REDEPLOY_WORKER: func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
		return app.WrapperServerMsg(ctx, message, RedeployWorker)
	},
	pb.Event_EVENT_PING:              handlePing,
	pb.Event_EVENT_FRPCLIENT_CHANGED: handleFRPClientChanged,
	pb.Event_EVENT_FRPSERVER_CHANGED: handleFRPServerChanged,
	pb.Event_EVENT_WORKER_CHANGED:    handleWorkerChanged,
	pb.Event_EVENT_START_AGENT:       handleAgentStateChanged,
	pb.Event_EVENT_STOP_AGENT:        handleAgentStateChanged,
}

func HandleMasterMessage(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
	if message.GetKind() == pb.MessageKind_MESSAGE_KIND_NOTIFICATION {
		// 当前控制契约使用带确认的请求触发同步。
		return nil
	}
	handler, ok := masterMessageHandlers[message.GetEvent()]
	if !ok {
		return app.AgentErrorResponse(message, codes.Unimplemented, "agent event is not implemented")
	}
	return handler(ctx, message)
}
