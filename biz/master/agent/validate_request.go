package agent

import (
	"crypto/subtle"
	"errors"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

// ValidateAgentRequest 使用同一份 Agent 凭据认证控制和业务 RPC。
func ValidateAgentRequest(ctx *app.Context, base *pb.AgentBase) (*models.Agent, error) {
	if base.GetAgentId() == "" || base.GetSecret() == "" {
		return nil, status.Error(codes.Unauthenticated, "invalid agent credential")
	}
	agent, err := dao.NewQuery(ctx).GetAgentForAuthentication(base.GetAgentId())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.Unauthenticated, "invalid agent credential")
	}
	if err != nil {
		// 保留请求取消错误，不将其改写为数据库错误。
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot authenticate agent")
	}
	if subtle.ConstantTimeCompare([]byte(agent.Secret), []byte(base.GetSecret())) != 1 {
		return nil, status.Error(codes.Unauthenticated, "invalid agent credential")
	}
	return agent, nil
}
