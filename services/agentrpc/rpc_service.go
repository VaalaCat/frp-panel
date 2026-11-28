package agentrpc

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

type agentSession struct {
	ctx context.Context
	id  string
}

type agentRPCHandlerImpl struct {
	session     atomic.Pointer[agentSession]
	appInstance app.Application
	rpcClient   app.MasterClient
	ctx         context.Context
	cancel      context.CancelFunc
	stopOnce    sync.Once
	handlerFunc func(ctx *app.Context, req *pb.MasterMessage) *pb.AgentMessage
	agentID     string
	agentSecret string
}

func NewAgentRPCHandler(
	appInstance app.Application,
	agentID,
	agentSecret string,
	handlerFunc func(ctx *app.Context, req *pb.MasterMessage) *pb.AgentMessage,
) app.AgentRPCHandler {
	rpcCli := appInstance.GetMasterCli()
	ctx, cancel := context.WithCancel(context.Background())
	return &agentRPCHandlerImpl{
		appInstance: appInstance,
		rpcClient:   rpcCli,
		ctx:         ctx,
		cancel:      cancel,
		handlerFunc: handlerFunc,
		agentID:     agentID,
		agentSecret: agentSecret,
	}
}

func (s *agentRPCHandlerImpl) Run() {
	defer func() {
		if err := recover(); err != nil {
			logger.Logger(context.Background()).Errorf("agent rpc handler panic: %v", err)
		}
	}()

	startAgentRPCHandler(s.ctx, &s.session, s.appInstance, s.rpcClient, s.agentID, s.agentSecret, agentRPCRetryDelay, s.handlerFunc)
}

func (s *agentRPCHandlerImpl) Stop() {
	// Stop 可重复调用，并中断当前连接尝试或重试等待。
	s.stopOnce.Do(s.cancel)
}

func (s *agentRPCHandlerImpl) GetCli() app.MasterClient {
	return s.rpcClient
}

// GetSessionID 只返回仍有效的注册会话，连接取消后立即失效。
func (s *agentRPCHandlerImpl) GetSessionID() string {
	session := s.session.Load()
	if session == nil || s.ctx.Err() != nil || session.ctx.Err() != nil {
		return ""
	}
	return session.id
}
