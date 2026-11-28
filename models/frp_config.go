package models

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
)

type FRPConfigMode string

const (
	FRPConfigModeRaw        FRPConfigMode = "raw"
	FRPConfigModeStructured FRPConfigMode = "structured"
)

func frpConfigModeFromPB(mode pb.FRPConfigMode) FRPConfigMode {
	switch mode {
	case pb.FRPConfigMode_FRP_CONFIG_MODE_RAW:
		return FRPConfigModeRaw
	case pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED:
		return FRPConfigModeStructured
	default:
		return ""
	}
}

func (m FRPConfigMode) toPB() pb.FRPConfigMode {
	switch m {
	case FRPConfigModeRaw:
		return pb.FRPConfigMode_FRP_CONFIG_MODE_RAW
	case FRPConfigModeStructured:
		return pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED
	default:
		return pb.FRPConfigMode_FRP_CONFIG_MODE_UNSPECIFIED
	}
}

type FRPClientProxyConfig struct {
	configurer v1.ProxyConfigurer
}

func NewFRPClientProxyConfig(configurer v1.ProxyConfigurer) (FRPClientProxyConfig, error) {
	if configurer == nil {
		return FRPClientProxyConfig{}, fmt.Errorf("frp client proxy configurer is nil")
	}
	proxyType, ok := frpClientProxyType(configurer)
	if !ok {
		return FRPClientProxyConfig{}, fmt.Errorf("unsupported frp client proxy configurer %T", configurer)
	}
	if actual := configurer.GetBaseConfig().Type; actual != proxyType {
		return FRPClientProxyConfig{}, fmt.Errorf("frp client proxy type is %q, want %q", actual, proxyType)
	}
	return FRPClientProxyConfig{configurer: configurer}, nil
}

func (c FRPClientProxyConfig) Name() string {
	if c.configurer == nil {
		return ""
	}
	return c.configurer.GetBaseConfig().Name
}

func (c FRPClientProxyConfig) Type() string {
	proxyType, _ := frpClientProxyType(c.configurer)
	return proxyType
}

func (c FRPClientProxyConfig) Configurer() v1.ProxyConfigurer { return c.configurer }

func (c FRPClientProxyConfig) MarshalJSON() ([]byte, error) {
	if c.configurer == nil {
		return []byte("null"), nil
	}
	validated, err := NewFRPClientProxyConfig(c.configurer)
	if err != nil {
		return nil, err
	}
	return json.Marshal(validated.configurer)
}

func (c *FRPClientProxyConfig) UnmarshalJSON(data []byte) error {
	if c == nil {
		return fmt.Errorf("frp client proxy config target is nil")
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*c = FRPClientProxyConfig{}
		return nil
	}
	var typed v1.TypedProxyConfig
	if err := json.Unmarshal(data, &typed); err != nil {
		return fmt.Errorf("unmarshal frp client proxy config: %w", err)
	}
	validated, err := NewFRPClientProxyConfig(typed.ProxyConfigurer)
	if err != nil {
		return err
	}
	*c = validated
	return nil
}

type FRPClientVisitorConfig struct {
	configurer v1.VisitorConfigurer
}

func NewFRPClientVisitorConfig(configurer v1.VisitorConfigurer) (FRPClientVisitorConfig, error) {
	if configurer == nil {
		return FRPClientVisitorConfig{}, fmt.Errorf("frp client visitor configurer is nil")
	}
	visitorType, ok := frpClientVisitorType(configurer)
	if !ok {
		return FRPClientVisitorConfig{}, fmt.Errorf("unsupported frp client visitor configurer %T", configurer)
	}
	if actual := configurer.GetBaseConfig().Type; actual != visitorType {
		return FRPClientVisitorConfig{}, fmt.Errorf("frp client visitor type is %q, want %q", actual, visitorType)
	}
	return FRPClientVisitorConfig{configurer: configurer}, nil
}

func (c FRPClientVisitorConfig) Name() string {
	if c.configurer == nil {
		return ""
	}
	return c.configurer.GetBaseConfig().Name
}

func (c FRPClientVisitorConfig) Type() string {
	visitorType, _ := frpClientVisitorType(c.configurer)
	return visitorType
}

func (c FRPClientVisitorConfig) Configurer() v1.VisitorConfigurer { return c.configurer }

func (c FRPClientVisitorConfig) MarshalJSON() ([]byte, error) {
	validated, err := NewFRPClientVisitorConfig(c.configurer)
	if err != nil {
		return nil, err
	}
	return json.Marshal(validated.configurer)
}

func (c *FRPClientVisitorConfig) UnmarshalJSON(data []byte) error {
	if c == nil {
		return fmt.Errorf("frp client visitor config target is nil")
	}
	var typed v1.TypedVisitorConfig
	if err := json.Unmarshal(data, &typed); err != nil {
		return fmt.Errorf("unmarshal frp client visitor config: %w", err)
	}
	validated, err := NewFRPClientVisitorConfig(typed.VisitorConfigurer)
	if err != nil {
		return err
	}
	*c = validated
	return nil
}

func frpClientProxyType(configurer v1.ProxyConfigurer) (string, bool) {
	switch configurer.(type) {
	case *v1.TCPProxyConfig:
		return string(v1.ProxyTypeTCP), true
	case *v1.UDPProxyConfig:
		return string(v1.ProxyTypeUDP), true
	case *v1.TCPMuxProxyConfig:
		return string(v1.ProxyTypeTCPMUX), true
	case *v1.HTTPProxyConfig:
		return string(v1.ProxyTypeHTTP), true
	case *v1.HTTPSProxyConfig:
		return string(v1.ProxyTypeHTTPS), true
	case *v1.STCPProxyConfig:
		return string(v1.ProxyTypeSTCP), true
	case *v1.XTCPProxyConfig:
		return string(v1.ProxyTypeXTCP), true
	case *v1.SUDPProxyConfig:
		return string(v1.ProxyTypeSUDP), true
	default:
		return "", false
	}
}

func frpClientVisitorType(configurer v1.VisitorConfigurer) (string, bool) {
	switch configurer.(type) {
	case *v1.STCPVisitorConfig:
		return string(v1.VisitorTypeSTCP), true
	case *v1.XTCPVisitorConfig:
		return string(v1.VisitorTypeXTCP), true
	case *v1.SUDPVisitorConfig:
		return string(v1.VisitorTypeSUDP), true
	default:
		return "", false
	}
}
