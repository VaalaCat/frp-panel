package server

import (
	"github.com/VaalaCat/frp-panel/biz/master/frp"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

func ValidateFRPServerRawConfig(_ *app.Context, req *pb.ValidateFRPServerRawConfigRequest) (*pb.ValidateFRPServerRawConfigResponse, error) {
	result := frpconfig.ValidateServerRaw(req.GetRawConfig())
	response := &pb.ValidateFRPServerRawConfigResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Result: frp.ValidationResultToPB(result),
	}
	if req.GetConfigFormat() != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_UNSPECIFIED {
		converted, projection, err := frpconfig.PreviewServerSource(req.GetRawConfig(), req.GetConfigFormat(), req.GetTargetFormat())
		response.ServerConfigJson = projection
		if err != nil {
			response.ConversionError = err.Error()
		} else {
			response.ConvertedRawConfig = converted
		}
	}
	return response, nil
}
