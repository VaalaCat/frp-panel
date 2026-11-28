package proxy

import (
	"github.com/VaalaCat/frp-panel/biz/master/frp"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

func ValidateFRPClientProxyRawConfig(_ *app.Context, req *pb.ValidateFRPClientProxyRawConfigRequest) (*pb.ValidateFRPClientProxyRawConfigResponse, error) {
	result := frpconfig.InspectProxySource(frpconfig.ProxySource{Raw: req.GetRawConfig(), Format: req.GetConfigFormat()})
	return &pb.ValidateFRPClientProxyRawConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Result: frp.ValidationResultToPB(result.Validation), ProxyConfigJson: result.ProxyJSON, Name: result.Name, ProxyType: result.ProxyType}, nil
}
