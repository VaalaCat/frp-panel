package conf

import (
	"context"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

func RPCListenAddr(cfg Config) string {
	return fmt.Sprintf(":%d", cfg.Master.RPCPort)
}

func JWTSecret(cfg Config) string {
	return utils.SHA1(fmt.Sprintf("%s:%d:%s", cfg.Master.APIHost, cfg.Master.APIPort, cfg.App.GlobalSecret))
}

func MasterAPIListenAddr(cfg Config) string {
	return fmt.Sprintf(":%d", cfg.Master.APIPort)
}

func GetJWTWithPayload(cfg Config, uid int, payload map[string]interface{}) (string, error) {
	payload[defs.UserIDKey] = uid
	return utils.GetJwtTokenFromMap(JWTSecret(cfg),
		time.Now().Unix(),
		int64(cfg.App.CookieAge),
		payload)
}

func GetJWTWithAllPermission(cfg Config, uid int) string {
	token, _ := GetJWTWithPayload(cfg, uid, map[string]interface{}{
		defs.TokenPayloadKey_Permissions: AllPermission(),
	})
	return token
}

func AllPermission() []defs.APIPermission {
	return []defs.APIPermission{{
		Method: "*",
		Path:   "*",
	}}
}

func GetCommonJWT(cfg Config, uid int) string {
	token, _ := GetJWTWithPayload(cfg, uid, map[string]interface{}{})
	return token
}

func GetCommonJWTWithExpireTime(cfg Config, uid int64, expSec int) string {
	token, _ := utils.GetJwtTokenFromMap(JWTSecret(cfg),
		time.Now().Unix(),
		int64(expSec),
		map[string]interface{}{defs.UserIDKey: uid})
	return token
}

func GetCertTemplate(cfg Config) *x509.Certificate {
	now := time.Now()
	return &x509.Certificate{
		SerialNumber: big.NewInt(now.Unix()),
		Subject: pkix.Name{
			CommonName:         cfg.Master.APIHost,
			Country:            []string{"CN"},
			Organization:       []string{"frp-panel"},
			OrganizationalUnit: []string{"frp-panel"},
		},
		SignatureAlgorithm:    x509.SHA512WithRSA,
		DNSNames:              []string{cfg.Master.APIHost},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		NotBefore:             now,
		NotAfter:              now.AddDate(10, 0, 0),
		SubjectKeyId:          []byte{102, 114, 112, 45, 112, 97, 110, 101, 108},
		BasicConstraintsValid: true,
		IsCA:                  true,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		KeyUsage: x509.KeyUsageKeyEncipherment |
			x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageKeyAgreement |
			x509.KeyUsageDataEncipherment,
	}
}

type LisOpt struct {
	MuxLis net.Listener
	ApiLis net.Listener
	RunAPI bool
}

func GetListener(c context.Context, cfg Config) LisOpt {
	runAPI := RPCListenAddr(cfg) != MasterAPIListenAddr(cfg)

	muxLis, err := net.Listen("tcp", RPCListenAddr(cfg))
	if err != nil {
		logger.Logger(c).WithError(err).Fatalf("failed to listen: %v", RPCListenAddr(cfg))
	}

	opt := LisOpt{
		MuxLis: muxLis,
		RunAPI: runAPI,
	}

	if runAPI {
		apiLis, err := net.Listen("tcp", MasterAPIListenAddr(cfg))
		if err != nil {
			logger.Logger(c).WithError(err).Warnf("failed to listen: %v, but mux server can handle http api", MasterAPIListenAddr(cfg))
		}
		opt.ApiLis = apiLis
	}

	if !runAPI {
		opt.ApiLis = nil
	}

	return opt
}

type ConnInfo struct {
	Host   string
	Scheme Scheme
	Path   string
}

type Scheme string

const (
	GRPC Scheme = "grpc"
	WS   Scheme = "ws"
	WSS  Scheme = "wss"
)

// ParseRPCConnInfo 解析调用方已选定的 Master 传输地址。
func ParseRPCConnInfo(rawURL string) (ConnInfo, error) {
	parsedURL, err := url.Parse(rawURL)
	if err != nil || parsedURL.Hostname() == "" || parsedURL.User != nil ||
		parsedURL.RawQuery != "" || parsedURL.ForceQuery || parsedURL.Fragment != "" ||
		(parsedURL.Scheme != string(GRPC) && parsedURL.Scheme != string(WS) && parsedURL.Scheme != string(WSS)) {
		return ConnInfo{}, fmt.Errorf("invalid RPC URL")
	}
	if port := parsedURL.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return ConnInfo{}, fmt.Errorf("invalid RPC port")
		}
	}
	path := parsedURL.EscapedPath()
	if parsedURL.Scheme == string(GRPC) {
		if path != "" && path != "/" {
			return ConnInfo{}, fmt.Errorf("gRPC URL cannot contain a path")
		}
		path = ""
	} else if path == "" || path == "/" {
		path = defs.DefaultRPCWSPath
	}
	return ConnInfo{
		Host:   parsedURL.Host,
		Scheme: Scheme(parsedURL.Scheme),
		Path:   path,
	}, nil
}

// WebSocketRPCURL 从 API 地址推导同域的控制端地址。
func WebSocketRPCURL(apiURL string) (string, error) {
	// 1. 校验 API 地址并选择同等加密级别的 WebSocket 协议。
	api, err := ParseAgentAPIURL(apiURL)
	if err != nil {
		return "", err
	}
	scheme := "ws"
	if api.Scheme == "https" {
		scheme = "wss"
	}

	// 2. 保留代理路径和转义，去掉路径尾部多余的斜杠。
	return scheme + "://" + api.Host + strings.TrimRight(api.EscapedPath(), "/") + defs.DefaultRPCWSPath, nil
}

// ParseAgentAPIURL 校验 Agent 发起 HTTP 请求使用的基础地址。
func ParseAgentAPIURL(rawURL string) (*url.URL, error) {
	api, err := url.Parse(rawURL)
	if err != nil || api.Hostname() == "" || api.User != nil || api.RawQuery != "" ||
		api.ForceQuery || api.Fragment != "" || (api.Scheme != "http" && api.Scheme != "https") {
		return nil, fmt.Errorf("invalid agent API URL")
	}
	if port := api.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("invalid agent API URL port")
		}
	}
	return api, nil
}
