package proxy

import (
	"bytes"
	"encoding/json"
	"github.com/VaalaCat/frp-panel/biz/master/frp"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

func PreviewFRPClientProxyConfig(_ *app.Context, req *pb.PreviewFRPClientProxyConfigRequest) (*pb.PreviewFRPClientProxyConfigResponse, error) {
	source := frpconfig.ProxySource{Raw: req.GetRawConfig(), Format: req.GetConfigFormat()}
	if len(req.GetFormPatchJson()) > 0 {
		var patch map[string]json.RawMessage
		if err := json.Unmarshal(req.GetFormPatchJson(), &patch); err != nil {
			return nil, err
		}
		next, err := frpconfig.PatchProxySource(source, patch)
		if err != nil {
			return nil, err
		}
		source = next
	}
	format := req.GetTargetFormat()
	if format == pb.FRPConfigFormat_FRP_CONFIG_FORMAT_UNSPECIFIED {
		format = source.Format
	}
	converted, err := frpconfig.ConvertProxySource(source, format)
	if err != nil {
		return nil, err
	}
	result := frpconfig.InspectProxySource(converted)
	return &pb.PreviewFRPClientProxyConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, RawConfig: converted.Raw, ConfigFormat: converted.Format, Result: frp.ValidationResultToPB(result.Validation), ProxyConfigJson: result.ProxyJSON, RequiresConfirmation: converted.Format != req.GetConfigFormat() || !bytes.Equal(converted.Raw, req.GetRawConfig())}, nil
}
