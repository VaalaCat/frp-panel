package frpconfig

import (
	"bytes"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
)

func TestServerRawWarningsAndBlocking(t *testing.T) {
	for _, tc := range []struct {
		name       string
		raw        string
		blocked    bool
		diagnostic bool
	}{
		{"advanced option", `{"bindPort":7000,"futureOption":true}`, false, true},
		{"advanced option with invalid port", `{"bindPort":70000,"futureOption":true}`, true, true},
		{"http shares control", `{"bindAddr":"127.0.0.1","bindPort":7000,"vhostHTTPPort":7000}`, false, false},
		{"http and https share control", `{"bindPort":7000,"vhostHTTPPort":7000,"vhostHTTPSPort":7000}`, false, false},
		{"udp shares tcp number", `{"kcpBindPort":7000,"bindPort":7000}`, false, false},
		{"two udp listeners", `{"kcpBindPort":7000,"quicBindPort":7000}`, true, false},
		{"disabled listeners", `{"bindPort":0,"vhostHTTPPort":0}`, false, false},
		{"separate ips", `{"bindAddr":"127.0.0.1","proxyBindAddr":"127.0.0.2","bindPort":7000,"vhostHTTPPort":7000}`, false, false},
		{"wildcard overlaps", `{"bindAddr":"0.0.0.0","proxyBindAddr":"127.0.0.1","bindPort":7000,"vhostHTTPPort":7000}`, true, false},
		{"toml", "bindPort = 70000\nfutureOption = true\n", true, true},
		{"yaml", "bindPort: 70000\nfutureOption: true\n", true, true},
		{"template", `bindPort = {{ .Envs.PORT }}`, false, true},
		{"token file on node", `{"bindPort":7000,"auth":{"tokenSource":{"type":"file","file":{"path":"/node-only-token"}}}}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.raw)
			original := bytes.Clone(raw)
			result := ValidateServerRaw(raw)
			require.Equal(t, tc.blocked, len(result.BlockingErrors) > 0, result)
			if tc.diagnostic {
				require.NotEmpty(t, result.Errors)
			}
			require.Equal(t, original, raw)
		})
	}
}

func TestStructuredServerRejectsIndependentListenerCollision(t *testing.T) {
	result := ValidateServer(v1.ServerConfig{KCPBindPort: 7000, QUICBindPort: 7000})
	require.False(t, result.Valid)
	require.NotEmpty(t, result.BlockingErrors)
}

func TestParseClientRawFormatsAndPreservesAllEntries(t *testing.T) {
	for name, raw := range map[string][]byte{
		"json": []byte(`{"serverAddr":"127.0.0.1","serverPort":7000,"start":["one"],"proxies":[{"name":"one","type":"tcp","localIP":"127.0.0.1","localPort":8080,"remotePort":18080},{"name":"two","type":"tcp","localIP":"127.0.0.1","localPort":8081,"remotePort":18081}],"visitors":[{"name":"visitor","type":"stcp","serverName":"server","secretKey":"secret","bindPort":19000}]}`),
		"toml": []byte("serverAddr = \"127.0.0.1\"\nserverPort = 7000\nstart = [\"one\"]\n[[proxies]]\nname = \"one\"\ntype = \"tcp\"\nlocalIP = \"127.0.0.1\"\nlocalPort = 8080\nremotePort = 18080\n[[proxies]]\nname = \"two\"\ntype = \"tcp\"\nlocalIP = \"127.0.0.1\"\nlocalPort = 8081\nremotePort = 18081\n[[visitors]]\nname = \"visitor\"\ntype = \"stcp\"\nserverName = \"server\"\nsecretKey = \"secret\"\nbindPort = 19000\n"),
		"yaml": []byte("serverAddr: 127.0.0.1\nserverPort: 7000\nstart: [one]\nproxies:\n  - name: one\n    type: tcp\n    localIP: 127.0.0.1\n    localPort: 8080\n    remotePort: 18080\n  - name: two\n    type: tcp\n    localIP: 127.0.0.1\n    localPort: 8081\n    remotePort: 18081\nvisitors:\n  - name: visitor\n    type: stcp\n    serverName: server\n    secretKey: secret\n    bindPort: 19000\n"),
	} {
		t.Run(name, func(t *testing.T) {
			original := bytes.Clone(raw)
			config, result := ParseClientRaw(raw)
			require.True(t, result.Valid, result.Errors)
			require.True(t, result.AgentCompatible, result.Errors)
			require.Len(t, config.Proxies, 2)
			require.Len(t, config.Visitors, 1)
			for i := range raw {
				raw[i] = 'x'
			}
			require.Equal(t, "127.0.0.1", config.Common.ServerAddr)
			require.NotEqual(t, raw, original)
		})
	}
}

func TestClientConfigFromModelsSortsAndCopiesChildren(t *testing.T) {
	proxy := func(id, name string) *models.FRPClientProxy {
		configurer := &v1.TCPProxyConfig{
			ProxyBaseConfig: v1.ProxyBaseConfig{
				Name: name, Type: string(v1.ProxyTypeTCP),
				Transport:    v1.ProxyTransport{BandwidthLimitMode: "client"},
				ProxyBackend: v1.ProxyBackend{LocalIP: "127.0.0.1", LocalPort: 8080},
			},
			RemotePort: 18080,
		}
		config, err := models.NewFRPClientProxyConfig(configurer)
		require.NoError(t, err)
		return &models.FRPClientProxy{FRPClientProxyID: id, Name: name, ProxyType: string(v1.ProxyTypeTCP), TypedConfig: datatypes.NewJSONType(config)}
	}
	client := &models.FRPClient{CommonConfig: datatypes.NewJSONType(v1.ClientCommonConfig{Metadatas: map[string]string{"key": "value"}})}
	second := proxy("b", "second")
	first := proxy("a", "first")

	config, err := ClientConfigFromModels(client, []*models.FRPClientProxy{second, first}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"first", "second"}, []string{
		config.Proxies[0].GetBaseConfig().Name,
		config.Proxies[1].GetBaseConfig().Name,
	})

	client.CommonConfig.Data().Metadatas["key"] = "changed"
	first.TypedConfig.Data().Configurer().GetBaseConfig().Name = "changed"
	require.Equal(t, "value", config.Common.Metadatas["key"])
	require.Equal(t, "first", config.Proxies[0].GetBaseConfig().Name)
	_, err = ClientConfigFromModels(client, []*models.FRPClientProxy{nil}, nil)
	require.Error(t, err)
}

func TestDecodeStructuredJSONIgnoresUnknownFields(t *testing.T) {
	client, err := DecodeClientCommonJSON([]byte(`{"serverAddr":"frps.example.test","unknown":true}`))
	require.NoError(t, err)
	require.Equal(t, "frps.example.test", client.ServerAddr)

	server, err := DecodeServerJSON([]byte(`{"bindPort":7000,"unknown":true}`))
	require.NoError(t, err)
	require.Equal(t, 7000, server.BindPort)
}

func TestClientConfigConversionPreservesTypedValues(t *testing.T) {
	for name, raw := range map[string][]byte{
		"json": []byte(`{"serverAddr":"frps.example.test","proxies":[{"name":"proxy","type":"tcp","localPort":8080,"remotePort":18080}],"visitors":[{"name":"visitor","type":"stcp","serverName":"server","secretKey":"s3cr3t+/=中文","bindPort":19000}]}`),
		"toml": []byte("# comment\nserverAddr = \"frps.example.test\"\n[[proxies]]\nname = \"proxy\"\ntype = \"tcp\"\nlocalPort = 8080\nremotePort = 18080\n[[visitors]]\nname = \"visitor\"\ntype = \"stcp\"\nserverName = \"server\"\nsecretKey = \"s3cr3t+/=中文\"\nbindPort = 19000\n"),
		"yaml": []byte("serverAddr: frps.example.test\nproxies:\n  - name: proxy\n    type: tcp\n    localPort: 8080\n    remotePort: 18080\nvisitors:\n  - name: visitor\n    type: stcp\n    serverName: server\n    secretKey: s3cr3t+/=中文\n    bindPort: 19000\n"),
	} {
		t.Run(name, func(t *testing.T) {
			config, result := ParseClientRaw(raw)
			require.True(t, result.Valid, result.Errors)
			require.Len(t, config.Proxies, 1)
			require.Len(t, config.Visitors, 1)
			require.Equal(t, "s3cr3t+/=中文", config.Visitors[0].GetBaseConfig().SecretKey)

			canonical, err := BuildClientJSON(config)
			require.NoError(t, err)
			require.NotContains(t, string(canonical), "# comment")
			restored, restoredResult := ParseClientRaw(canonical)
			require.True(t, restoredResult.Valid, restoredResult.Errors)
			require.Equal(t, "s3cr3t+/=中文", restored.Visitors[0].GetBaseConfig().SecretKey)
		})
	}
}

func TestClientConfigFromModelsAllowsAgentIncompatibleConfig(t *testing.T) {
	client := &models.FRPClient{CommonConfig: datatypes.NewJSONType(v1.ClientCommonConfig{WebServer: v1.WebServerConfig{Port: 7400}})}
	config, err := ClientConfigFromModels(client, nil, nil)
	require.NoError(t, err)
	result := ValidateClient(config)
	require.True(t, result.Valid, result.Errors)
	require.False(t, result.AgentCompatible)
}

func TestParseServerRawFormats(t *testing.T) {
	for name, raw := range map[string][]byte{
		"json": []byte(`{"bindPort":7000}`),
		"toml": []byte("bindPort = 7000\n"),
		"yaml": []byte("bindPort: 7000\n"),
	} {
		t.Run(name, func(t *testing.T) {
			config, result := ParseServerRaw(raw)
			require.True(t, result.Valid, result.Errors)
			require.True(t, result.AgentCompatible)
			require.Equal(t, 7000, config.BindPort)
		})
	}
}

func TestRawValidationReportsErrorsWarningsAndCompatibility(t *testing.T) {
	for name, raw := range map[string][]byte{
		"syntax":        []byte(`{"serverAddr":`),
		"unknown field": []byte(`{"serverAddr":"127.0.0.1","unknown":true}`),
	} {
		t.Run(name, func(t *testing.T) {
			_, result := ParseClientRaw(raw)
			require.False(t, result.Valid)
			require.NotEmpty(t, result.Errors)
		})
	}
	for name, raw := range map[string][]byte{
		"server syntax":        []byte(`{"bindPort":`),
		"server unknown field": []byte(`{"bindPort":7000,"unknown":true}`),
	} {
		t.Run(name, func(t *testing.T) {
			_, result := ParseServerRaw(raw)
			require.False(t, result.Valid)
			require.NotEmpty(t, result.Errors)
		})
	}

	_, incompatible := ParseClientRaw([]byte(`{"serverAddr":"127.0.0.1","webServer":{"port":7400}}`))
	require.True(t, incompatible.Valid, incompatible.Errors)
	require.False(t, incompatible.AgentCompatible)
	require.NotEmpty(t, incompatible.Errors)

	_, warning := ParseClientRaw([]byte(`{"serverAddr":"127.0.0.1","transport":{"tls":{"enable":false,"certFile":"cert.pem"}}}`))
	require.True(t, warning.Valid, warning.Errors)
	require.NotEmpty(t, warning.Warnings)
}

func TestBuildJSONIsDeterministicAndDoesNotMutateInput(t *testing.T) {
	config, result := ParseClientRaw([]byte(`{"serverAddr":"127.0.0.1","serverPort":7000,"proxies":[{"name":"one","type":"tcp","localPort":8080,"remotePort":18080},{"name":"two","type":"udp","localPort":8081,"remotePort":18081}],"visitors":[{"name":"visitor","type":"stcp","serverName":"server","secretKey":"secret","bindPort":19000}]}`))
	require.True(t, result.Valid, result.Errors)
	proxyName := config.Proxies[0].GetBaseConfig().Name

	first, err := BuildClientJSON(config)
	require.NoError(t, err)
	second, err := BuildClientJSON(config)
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Equal(t, proxyName, config.Proxies[0].GetBaseConfig().Name)
	rebuilt, rebuiltResult := ParseClientRaw(first)
	require.True(t, rebuiltResult.Valid, rebuiltResult.Errors)
	require.Len(t, rebuilt.Proxies, 2)
	require.Len(t, rebuilt.Visitors, 1)

	server := v1.ServerConfig{BindPort: 7000}
	serverJSON, err := BuildServerJSON(server)
	require.NoError(t, err)
	require.Equal(t, 7000, server.BindPort)
	rebuiltServer, serverResult := ParseServerRaw(serverJSON)
	require.True(t, serverResult.Valid, serverResult.Errors)
	require.Equal(t, 7000, rebuiltServer.BindPort)
}

func TestBuildClientSourceJSONPreservesUnknownFields(t *testing.T) {
	source := ProxySource{Raw: []byte(`{"proxies":[{"name":"web","type":"tcp","localIP":"{{ .Envs.TARGET }}","futureOption":{"count":9007199254740993}}]}`), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
	raw, err := BuildClientSourceJSON(ClientConfig{Common: v1.ClientCommonConfig{ServerAddr: "frps.test"}}, []ProxySource{source})
	require.NoError(t, err)
	require.Contains(t, string(raw), `"futureOption":{"count":9007199254740993}`)
	require.Contains(t, string(raw), `{{ .Envs.TARGET }}`)
	require.Contains(t, string(raw), `"serverAddr":"frps.test"`)
	source.Raw = []byte("[[proxies]]\nname='web'\ntype='tcp'\nlocalPort={{ .Envs.PORT }}\n")
	source.Format = pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML
	_, err = BuildClientSourceJSON(ClientConfig{}, []ProxySource{source})
	require.Error(t, err, "export must not replace an unrendered token or drop its source")
}

func TestBuildSourceRejectsTemplateEscapingLoss(t *testing.T) {
	source := ProxySource{Raw: []byte("[[proxies]]\nname='web'\ntype='tcp'\nlocalIP='{{ printf \"%s\" .Envs.TARGET }}'\nlocalPort=80\nremotePort=6000\n"), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}
	require.Empty(t, InspectProxySource(source).Validation.BlockingErrors)
	_, err := BuildClientSourceJSON(ClientConfig{}, []ProxySource{source})
	require.Error(t, err, "JSON escaping must not break the template evaluated before JSON parsing")
	_, err = ConvertProxySource(source, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON)
	require.Error(t, err)
}

func TestServerSourcePreviewPreservesUnknownFields(t *testing.T) {
	raw := []byte("# keep until adopted\nbindPort = 7000\nfutureOption = \"retained\"\n")
	converted, projection, err := PreviewServerSource(raw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML)
	require.NoError(t, err)
	require.Contains(t, string(converted), "futureOption: retained")
	require.Empty(t, projection, "unknown fields cannot silently enter a typed form")
	same, _, err := PreviewServerSource(raw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML)
	require.NoError(t, err)
	require.Equal(t, raw, same)
	_, _, err = PreviewServerSource([]byte("bindPort = ["), pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON)
	require.Error(t, err)
}
