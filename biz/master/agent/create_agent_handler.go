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

func CreateAgent(ctx *app.Context, req *pb.CreateAgentRequest) (*pb.CreateAgentResponse, error) {
	user := common.GetUserInfo(ctx)
	name := strings.TrimSpace(req.GetName())
	if user == nil || !user.Valid() || name == "" || utf8.RuneCountInString(name) > 255 {
		return nil, fmt.Errorf("invalid agent creation")
	}
	secret, err := newAgentCredential()
	if err != nil {
		return nil, err
	}
	agent := &models.Agent{AgentID: uuid.NewString(), Name: name, Secret: secret, Ephemeral: req.GetEphemeral()}
	if err := dao.NewMutation(ctx).CreateAgent(user, agent); err != nil {
		return nil, err
	}
	return &pb.CreateAgentResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Agent:  agent.ToPB(),
		Secret: secret,
	}, nil
}
