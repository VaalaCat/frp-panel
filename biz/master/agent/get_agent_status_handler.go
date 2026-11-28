package agent

import (
	"context"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"google.golang.org/protobuf/proto"
)

func GetAgentStatus(ctx *app.Context, req *pb.GetAgentRequest) (*pb.GetAgentStatusResponse, error) {
	if _, err := dao.NewQuery(ctx).GetAgent(common.GetUserInfo(ctx), req.GetAgentId()); err != nil {
		return nil, err
	}
	connector, err := rpc.GetAgentConnector(ctx.GetApp(), req.GetAgentId())
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	started := time.Now()
	reply, err := rpc.CallAgentConnector(app.NewContext(callCtx, ctx.GetApp()), connector, pb.Event_EVENT_PING, &pb.CommonRequest{})
	if err != nil {
		return nil, err
	}
	latency := time.Since(started).Milliseconds()
	version := &pb.AgentVersion{}
	if err := proto.Unmarshal(reply.GetData(), version); err != nil {
		return nil, err
	}
	seen, _ := connector.GetLastSeenAt()
	return &pb.GetAgentStatusResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Connection: &pb.AgentConnectionInfo{Online: true, SessionId: connector.SessionID, LastSeenAtMs: seen.UnixMilli()}, Version: version, RemoteAddress: rpc.ConnectorAddr(connector), ConnectedAtMs: connector.ConnectedAt.UnixMilli(), LatencyMs: latency}, nil
}
