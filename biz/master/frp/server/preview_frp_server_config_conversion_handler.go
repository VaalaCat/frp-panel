package server

import (
	"encoding/json"

	"github.com/VaalaCat/frp-panel/biz/master/frp"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func PreviewFRPServerConfigConversion(ctx *app.Context, req *pb.PreviewFRPServerConfigConversionRequest) (*pb.PreviewFRPServerConfigConversionResponse, error) {
	targetMode, err := frp.ConversionTargetMode(req.GetTargetMode())
	if err != nil {
		return nil, err
	}
	preview, err := dao.NewQuery(ctx).PreviewFRPServerConfigConversion(common.GetUserInfo(ctx), req.GetFrpServerId(), req.GetExpectedVersion(), targetMode)
	if err != nil {
		return nil, err
	}
	response := &pb.PreviewFRPServerConfigConversionResponse{
		Status:        &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		SourceVersion: preview.SourceVersion, TargetMode: req.GetTargetMode(), Validation: frp.ValidationResultToPB(preview.Validation),
		RawConfig: preview.RawConfig, ConfigFormat: preview.ConfigFormat,
	}
	if preview.Config != nil {
		response.ServerConfigJson, err = json.Marshal(preview.Config)
		if err != nil {
			return nil, err
		}
	}
	return response, nil
}
