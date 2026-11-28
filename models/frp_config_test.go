package models

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

func TestFRPClientProxyConfigRoundTrip(t *testing.T) {
	for _, proxyType := range []v1.ProxyType{
		v1.ProxyTypeTCP, v1.ProxyTypeUDP, v1.ProxyTypeTCPMUX, v1.ProxyTypeHTTP,
		v1.ProxyTypeHTTPS, v1.ProxyTypeSTCP, v1.ProxyTypeXTCP, v1.ProxyTypeSUDP,
	} {
		t.Run(string(proxyType), func(t *testing.T) {
			configurer := testFRPClientProxyConfigurer(proxyType)
			config, err := NewFRPClientProxyConfig(configurer)
			require.NoError(t, err)

			encoded, err := json.Marshal(config)
			require.NoError(t, err)
			var decoded FRPClientProxyConfig
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			require.Equal(t, string(proxyType), decoded.Type())
			require.Equal(t, "proxy-"+string(proxyType), decoded.Name())
			require.Equal(t, reflect.TypeOf(configurer), reflect.TypeOf(decoded.Configurer()))
		})
	}
}

func TestFRPClientVisitorConfigRoundTrip(t *testing.T) {
	for _, visitorType := range []v1.VisitorType{v1.VisitorTypeSTCP, v1.VisitorTypeXTCP, v1.VisitorTypeSUDP} {
		t.Run(string(visitorType), func(t *testing.T) {
			configurer := testFRPClientVisitorConfigurer(visitorType)
			config, err := NewFRPClientVisitorConfig(configurer)
			require.NoError(t, err)

			encoded, err := json.Marshal(config)
			require.NoError(t, err)
			var decoded FRPClientVisitorConfig
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			require.Equal(t, string(visitorType), decoded.Type())
			require.Equal(t, "visitor-"+string(visitorType), decoded.Name())
			require.Equal(t, reflect.TypeOf(configurer), reflect.TypeOf(decoded.Configurer()))
		})
	}
}

func TestFRPClientConfigJSONRepresentations(t *testing.T) {
	encoded, err := json.Marshal(FRPClientProxyConfig{})
	require.NoError(t, err)
	require.Equal(t, "null", string(encoded))
	var inactive FRPClientProxyConfig
	require.NoError(t, json.Unmarshal(encoded, &inactive))
	_, err = NewFRPClientProxyConfig(inactive.Configurer())
	require.ErrorContains(t, err, "configurer is nil")
	_, err = json.Marshal(FRPClientVisitorConfig{})
	require.ErrorContains(t, err, "configurer is nil")

	for name, payload := range map[string]string{
		"missing type": `{"name":"proxy"}`,
		"unknown type": `{"name":"proxy","type":"unknown"}`,
	} {
		t.Run(name, func(t *testing.T) {
			var config FRPClientProxyConfig
			require.Error(t, json.Unmarshal([]byte(payload), &config))
		})
	}
	var proxy FRPClientProxyConfig
	require.NoError(t, json.Unmarshal([]byte(`{"name":"proxy","type":"tcp","localPort":8080,"unknown":true}`), &proxy))
	var visitor FRPClientVisitorConfig
	require.NoError(t, json.Unmarshal([]byte(`{"name":"visitor","type":"stcp","serverName":"server","bindPort":19000,"unknown":true}`), &visitor))

	configurer := testFRPClientProxyConfigurer(v1.ProxyTypeTCP)
	configurer.GetBaseConfig().Type = string(v1.ProxyTypeUDP)
	_, err = NewFRPClientProxyConfig(configurer)
	require.ErrorContains(t, err, "want \"tcp\"")
}

func TestFRPStructuredConfigPersistsInSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frp.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&FRPClient{}, &FRPServer{}, &FRPClientProxy{}, &FRPClientVisitor{}))

	raw := &FRPClient{
		FRPClientID: "raw", Name: "raw", ConfigMode: FRPConfigModeRaw,
		RawConfig:    []byte("# keep\r\nserverAddr = 'example.test'\r\n"),
		ConfigFormat: 1, DesiredState: 2, Version: 1,
	}
	common := v1.ClientCommonConfig{ServerAddr: "frps.example.test", ServerPort: 7000}
	structured := &FRPClient{
		FRPClientID: "structured", Name: "structured", ConfigMode: FRPConfigModeStructured,
		CommonConfig: datatypes.NewJSONType(common), ConfigFormat: 1, DesiredState: 2, Version: 1,
	}
	serverConfig := v1.ServerConfig{BindPort: 7000}
	server := &FRPServer{
		FRPServerID: "server", Name: "server", ConfigMode: FRPConfigModeStructured,
		ServerConfig: datatypes.NewJSONType(serverConfig), ConfigFormat: 1, DesiredState: 2, Version: 1,
	}
	require.NoError(t, db.Create(raw).Error)
	require.NoError(t, db.Create(structured).Error)
	require.NoError(t, db.Create(server).Error)

	proxyConfig, err := NewFRPClientProxyConfig(testFRPClientProxyConfigurer(v1.ProxyTypeTCP))
	require.NoError(t, err)
	proxy := &FRPClientProxy{
		FRPClientProxyID: "proxy", FRPClientID: structured.FRPClientID, Name: proxyConfig.Name(),
		ProxyType: proxyConfig.Type(), TypedConfig: datatypes.NewJSONType(proxyConfig),
	}
	httpProxyConfig, err := NewFRPClientProxyConfig(testFRPClientProxyConfigurer(v1.ProxyTypeHTTP))
	require.NoError(t, err)
	httpProxy := &FRPClientProxy{
		FRPClientProxyID: "http-proxy", FRPClientID: structured.FRPClientID, Name: httpProxyConfig.Name(),
		ProxyType: httpProxyConfig.Type(), TypedConfig: datatypes.NewJSONType(httpProxyConfig),
	}
	visitorConfig, err := NewFRPClientVisitorConfig(testFRPClientVisitorConfigurer(v1.VisitorTypeSTCP))
	require.NoError(t, err)
	visitor := &FRPClientVisitor{
		FRPClientVisitorID: "visitor", FRPClientID: structured.FRPClientID, Name: visitorConfig.Name(),
		VisitorType: visitorConfig.Type(), TypedConfig: datatypes.NewJSONType(visitorConfig),
	}
	require.NoError(t, db.Create(proxy).Error)
	require.NoError(t, db.Create(httpProxy).Error)
	require.NoError(t, db.Create(visitor).Error)

	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	db, err = gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)

	var restoredRaw FRPClient
	require.NoError(t, db.First(&restoredRaw, "frp_client_id = ?", raw.FRPClientID).Error)
	require.Equal(t, raw.RawConfig, restoredRaw.RawConfig)
	var restoredProxy FRPClientProxy
	require.NoError(t, db.First(&restoredProxy, "frp_client_proxy_id = ?", proxy.FRPClientProxyID).Error)
	require.IsType(t, &v1.TCPProxyConfig{}, restoredProxy.TypedConfig.Data().Configurer())
	restoredProxy = FRPClientProxy{}
	require.NoError(t, db.First(&restoredProxy, "frp_client_proxy_id = ?", httpProxy.FRPClientProxyID).Error)
	require.IsType(t, &v1.HTTPProxyConfig{}, restoredProxy.TypedConfig.Data().Configurer())
	var restoredVisitor FRPClientVisitor
	require.NoError(t, db.First(&restoredVisitor, "frp_client_visitor_id = ?", visitor.FRPClientVisitorID).Error)
	require.IsType(t, &v1.STCPVisitorConfig{}, restoredVisitor.TypedConfig.Data().Configurer())

	duplicate := *proxy
	duplicate.FRPClientProxyID = "duplicate"
	require.Error(t, db.Create(&duplicate).Error)
}

func testFRPClientProxyConfigurer(proxyType v1.ProxyType) v1.ProxyConfigurer {
	configurer := v1.NewProxyConfigurerByType(proxyType)
	base := configurer.GetBaseConfig()
	base.Name = "proxy-" + string(proxyType)
	base.LocalIP = "127.0.0.1"
	base.LocalPort = 8080
	base.Transport.BandwidthLimitMode = "client"
	switch config := configurer.(type) {
	case *v1.TCPProxyConfig:
		config.RemotePort = 18080
	case *v1.UDPProxyConfig:
		config.RemotePort = 18080
	case *v1.TCPMuxProxyConfig:
		config.CustomDomains = []string{"mux.example.test"}
		config.Multiplexer = string(v1.TCPMultiplexerHTTPConnect)
	case *v1.HTTPProxyConfig:
		config.CustomDomains = []string{"http.example.test"}
	case *v1.HTTPSProxyConfig:
		config.CustomDomains = []string{"https.example.test"}
	case *v1.STCPProxyConfig:
		config.Secretkey = "secret"
	case *v1.XTCPProxyConfig:
		config.Secretkey = "secret"
	case *v1.SUDPProxyConfig:
		config.Secretkey = "secret"
	default:
		panic(fmt.Sprintf("unsupported test proxy type %T", configurer))
	}
	return configurer
}

func testFRPClientVisitorConfigurer(visitorType v1.VisitorType) v1.VisitorConfigurer {
	configurer := v1.NewVisitorConfigurerByType(visitorType)
	base := configurer.GetBaseConfig()
	base.Name = "visitor-" + string(visitorType)
	base.ServerName = "server"
	base.BindAddr = "127.0.0.1"
	base.BindPort = 19000
	if config, ok := configurer.(*v1.XTCPVisitorConfig); ok {
		config.Protocol = "quic"
	}
	return configurer
}
