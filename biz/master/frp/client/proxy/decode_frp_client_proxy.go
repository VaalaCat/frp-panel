package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"strings"

	"github.com/VaalaCat/frp-panel/models"
	"gorm.io/datatypes"
)

func decodeFRPClientProxy(proxyID, clientID string, data []byte) (*models.FRPClientProxy, error) {
	var config models.FRPClientProxyConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	return &models.FRPClientProxy{
		FRPClientProxyID: proxyID,
		FRPClientID:      clientID,
		Name:             config.Name(),
		ProxyType:        config.Type(),
		TypedConfig:      datatypes.NewJSONType(config),
	}, nil
}

func decodeFRPClientProxySource(proxyID, clientID string, source frpconfig.ProxySource) (*models.FRPClientProxy, error) {
	inspection := frpconfig.InspectProxySource(source)
	if len(inspection.Validation.BlockingErrors) > 0 {
		return nil, fmt.Errorf("invalid proxy source: %s", strings.Join(inspection.Validation.BlockingErrors, "; "))
	}
	return &models.FRPClientProxy{FRPClientProxyID: proxyID, FRPClientID: clientID, Name: inspection.Name, ProxyType: inspection.ProxyType, RawConfig: bytes.Clone(source.Raw), ConfigFormat: source.Format}, nil
}

func frpClientProxyInfo(proxy *models.FRPClientProxy) (*pb.FRPClientProxyInfo, error) {
	info, err := proxy.ToPB()
	if err != nil {
		return nil, err
	}
	if len(proxy.RawConfig) > 0 {
		info.TypedConfigJson = frpconfig.InspectProxySource(frpconfig.ProxySource{Raw: proxy.RawConfig, Format: proxy.ConfigFormat}).ProxyJSON
	}
	return info, nil
}

func proxyRequestSource(raw, typed []byte, format pb.FRPConfigFormat) (frpconfig.ProxySource, error) {
	if len(raw) > 0 && len(typed) > 0 {
		return frpconfig.ProxySource{}, fmt.Errorf("provide source or typed config, not both")
	}
	if len(raw) > 0 {
		return frpconfig.ProxySource{Raw: raw, Format: format}, nil
	}
	if len(typed) == 0 {
		return frpconfig.ProxySource{}, fmt.Errorf("proxy config is required")
	}
	return frpconfig.ProxySource{Raw: append(append([]byte(`{"proxies":[`), typed...), []byte(`]}`)...), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}, nil
}
