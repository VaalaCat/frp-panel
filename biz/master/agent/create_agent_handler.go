package agent

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/google/uuid"
)

// CreateAgent 按请求复用同名节点或创建新节点，返回节点凭据。
func CreateAgent(ctx *app.Context, req *pb.CreateAgentRequest) (*pb.CreateAgentResponse, error) {
	// 1. 校验账户和节点名。
	user := common.GetUserInfo(ctx)
	name := strings.TrimSpace(req.GetName())
	if user == nil || !user.Valid() || name == "" || utf8.RuneCountInString(name) > 255 {
		return nil, fmt.Errorf("invalid agent creation")
	}
	// 2. 请求复用时查找当前账户下的同名节点。
	var agent *models.Agent
	if req.GetReuseByName() {
		agents, err := dao.NewQuery(ctx).FindAgentsByName(user, name)
		if err != nil {
			return nil, err
		}
		switch len(agents) {
		case 1:
			agent = &agents[0]
		case 2:
			return nil, &app.RespError{Code: pb.RespCode_RESP_CODE_CONFLICT, Message: "名字不唯一"}
		}
	}

	// 3. 没有复用节点时，生成并保存新身份。
	if agent == nil {
		secret, err := newAgentCredential()
		if err != nil {
			return nil, err
		}
		agent = &models.Agent{
			AgentID:   uuid.NewString(),
			Name:      name,
			Secret:    secret,
			Ephemeral: req.GetEphemeral(),
		}
		if err := dao.NewMutation(ctx).CreateAgent(user, agent); err != nil {
			return nil, err
		}
	}
	return &pb.CreateAgentResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Agent:  agent.ToPB(),
		Secret: agent.Secret,
	}, nil
}
