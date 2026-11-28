package client

import (
	"encoding/json"

	"github.com/VaalaCat/frp-panel/biz/master/frp"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func PreviewFRPClientConfigConversion(ctx *app.Context, req *pb.PreviewFRPClientConfigConversionRequest) (*pb.PreviewFRPClientConfigConversionResponse, error) {
	targetMode, err := frp.ConversionTargetMode(req.GetTargetMode())
	if err != nil {
		return nil, err
	}
	preview, err := dao.NewQuery(ctx).PreviewFRPClientConfigConversion(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetExpectedVersion(), targetMode)
	if err != nil {
		return nil, err
	}
	response := &pb.PreviewFRPClientConfigConversionResponse{
		Status:        &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		SourceVersion: preview.SourceVersion, TargetMode: req.GetTargetMode(), Validation: frp.ValidationResultToPB(preview.Validation),
		RawConfig: preview.RawConfig, ConfigFormat: preview.ConfigFormat,
	}
	if preview.Common != nil {
		response.CommonConfigJson, err = json.Marshal(preview.Common)
		if err != nil {
			return nil, err
		}
	}
	for _, config := range preview.Proxies {
		typedConfigJSON, err := json.Marshal(config)
		if err != nil {
			return nil, err
		}
		response.Proxies = append(response.Proxies, &pb.FRPClientProxyInfo{
			FrpClientId: req.GetFrpClientId(), Name: config.Name(), ProxyType: config.Type(), TypedConfigJson: typedConfigJSON,
		})
	}
	for _, config := range preview.Visitors {
		typedConfigJSON, err := json.Marshal(config)
		if err != nil {
			return nil, err
		}
		response.Visitors = append(response.Visitors, &pb.FRPClientVisitorInfo{
			FrpClientId: req.GetFrpClientId(), Name: config.Name(), VisitorType: config.Type(), TypedConfigJson: typedConfigJSON,
		})
	}
	return response, nil
}
