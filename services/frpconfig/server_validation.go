package frpconfig

import (
	"bytes"
	"fmt"
	"net/netip"

	frpconfig "github.com/fatedier/frp/pkg/config"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/config/v1/validation"
)

// ValidateServerRaw 保留当前 FRP 版本的诊断，另外标识不依赖运行环境的确定错误。
func ValidateServerRaw(raw []byte) ValidationResult {
	_, result := ParseServerRaw(raw)
	result.BlockingErrors = CheckServerRawBlocking(raw)
	return result
}

// CheckServerRawBlocking 只检查原文里的确定值，不解析节点模板或读取认证文件。
func CheckServerRawBlocking(raw []byte) []string {
	if bytes.Contains(raw, []byte("{{")) {
		return nil
	}
	var config v1.ServerConfig
	if err := frpconfig.LoadConfigure(raw, &config, false); err != nil {
		return nil
	}
	return CheckServerConfigBlocking(config)
}

// CheckServerConfigBlocking 按 FRP 的默认监听和协议复用规则检查确定的端口冲突。
func CheckServerConfigBlocking(config v1.ServerConfig) []string {
	bindAddr := config.BindAddr
	if bindAddr == "" {
		bindAddr = "0.0.0.0"
	}
	proxyAddr := config.ProxyBindAddr
	if proxyAddr == "" {
		proxyAddr = bindAddr
	}
	bindPort := config.BindPort
	if bindPort == 0 {
		bindPort = 7000
	}
	webAddr := config.WebServer.Addr
	if webAddr == "" {
		webAddr = "0.0.0.0"
	}
	type listener struct {
		field         string
		protocol      string
		address       string
		port          int
		sharedControl bool
	}
	listeners := []listener{
		{"bindPort", "tcp", bindAddr, bindPort, true},
		{"vhostHTTPPort", "tcp", proxyAddr, config.VhostHTTPPort, bindAddr == proxyAddr && bindPort == config.VhostHTTPPort},
		{"vhostHTTPSPort", "tcp", proxyAddr, config.VhostHTTPSPort, bindAddr == proxyAddr && bindPort == config.VhostHTTPSPort},
		{"tcpmuxHTTPConnectPort", "tcp", proxyAddr, config.TCPMuxHTTPConnectPort, false},
		{"webServer.port", "tcp", webAddr, config.WebServer.Port, false},
		{"sshTunnelGateway.bindPort", "tcp", bindAddr, config.SSHTunnelGateway.BindPort, false},
		{"kcpBindPort", "udp", bindAddr, config.KCPBindPort, false},
		{"quicBindPort", "udp", bindAddr, config.QUICBindPort, false},
	}
	var errors []string
	for i, current := range listeners {
		if err := validation.ValidatePort(current.port, current.field); err != nil {
			errors = append(errors, err.Error())
			continue
		}
		if current.port == 0 {
			continue
		}
		for _, previous := range listeners[:i] {
			if previous.port != current.port || previous.protocol != current.protocol || (previous.sharedControl && current.sharedControl) {
				continue
			}
			if serverListenAddressesOverlap(previous.address, current.address) {
				errors = append(errors, fmt.Sprintf("%s and %s require independent %s listeners on overlapping addresses and port %d", previous.field, current.field, current.protocol, current.port))
			}
		}
	}
	return errors
}

func serverListenAddressesOverlap(first, second string) bool {
	a, err := netip.ParseAddr(first)
	if err != nil {
		return false
	}
	b, err := netip.ParseAddr(second)
	if err != nil {
		return false
	}
	if a == b {
		return true
	}
	return a.Is4() && b.Is4() && (a.IsUnspecified() || b.IsUnspecified())
}
