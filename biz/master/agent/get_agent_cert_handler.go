package agent

import (
	"crypto/subtle"
	"fmt"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func GetAgentCert(ctx *app.Context, req *pb.GetAgentCertRequest) (*pb.GetAgentCertResponse, error) {
	if req.GetAgentId() == "" || req.GetSecret() == "" {
		return nil, fmt.Errorf("invalid agent credential")
	}
	agent, err := dao.NewQuery(ctx).GetAgentForAuthentication(req.GetAgentId())
	if err != nil || subtle.ConstantTimeCompare([]byte(agent.Secret), []byte(req.GetSecret())) != 1 {
		return nil, fmt.Errorf("invalid agent credential")
	}
	_, cert, err := dao.NewQuery(ctx).GetDefaultKeyPair()
	if err != nil {
		return nil, fmt.Errorf("agent certificate unavailable")
	}
	return &pb.GetAgentCertResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Cert: cert}, nil
}
