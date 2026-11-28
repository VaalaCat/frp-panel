package client

import (
	"github.com/VaalaCat/frp-panel/biz/master/frp"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

func ValidateFRPClientRawConfig(_ *app.Context, req *pb.ValidateFRPClientRawConfigRequest) (*pb.ValidateFRPClientRawConfigResponse, error) {
	_, result := frpconfig.ParseClientRaw(req.GetRawConfig())
	return &pb.ValidateFRPClientRawConfigResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Result: frp.ValidationResultToPB(result),
	}, nil
}
