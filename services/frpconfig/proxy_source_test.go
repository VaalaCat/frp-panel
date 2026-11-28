package frpconfig

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
)

func TestProxySourceRoundTripAndPatch(t *testing.T) {
	fixtures := []ProxySource{
		{Raw: []byte(`{"proxies":[{"name":"web","type":"tcp","localIP":"{{ .Envs.SERVICE_TARGET }}","localPort":80,"remotePort":6000,"transport":{"useCompression":true},"futureOption":{"count":9007199254740993}}]}`), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON},
		{Raw: []byte("# keep comment\n[[proxies]]\nname = 'web'\ntype = 'tcp'\nlocalIP = '{{ .Envs.SERVICE_TARGET }}'\nlocalPort = 80\nremotePort = 6000\n[proxies.transport]\nuseCompression = true\n[proxies.futureOption]\ncount = 9007199254740993\n"), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML},
		{Raw: []byte("# keep comment\nproxies:\n  - name: web\n    type: tcp\n    localIP: '{{ .Envs.SERVICE_TARGET }}'\n    localPort: 80\n    remotePort: 6000\n    transport:\n      useCompression: true\n    futureOption:\n      count: 9007199254740993\n"), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML},
	}
	for _, source := range fixtures {
		t.Run(source.Format.String(), func(t *testing.T) {
			original := string(source.Raw)
			inspection := InspectProxySource(source)
			require.Equal(t, "web", inspection.Name)
			require.Equal(t, "tcp", inspection.ProxyType)
			require.Empty(t, inspection.Validation.BlockingErrors)
			require.NotEmpty(t, inspection.Validation.Warnings, "unknown native fields remain diagnostics")
			same, err := ConvertProxySource(source, source.Format)
			require.NoError(t, err)
			require.Equal(t, original, string(same.Raw))
			patched, err := PatchProxySource(source, map[string]json.RawMessage{"localPort": json.RawMessage(`8080`)})
			require.NoError(t, err)
			require.Equal(t, original, string(source.Raw))
			view := InspectProxySource(patched)
			require.Contains(t, string(view.ProxyJSON), "9007199254740993")
			require.JSONEq(t, `{"name":"web","type":"tcp","localIP":"{{ .Envs.SERVICE_TARGET }}","localPort":8080,"remotePort":6000,"transport":{"useCompression":true},"futureOption":{"count":9007199254740993}}`, string(view.ProxyJSON))
			for _, format := range []pb.FRPConfigFormat{pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML} {
				converted, err := ConvertProxySource(patched, format)
				require.NoError(t, err)
				require.JSONEq(t, string(view.ProxyJSON), string(InspectProxySource(converted).ProxyJSON))
			}
		})
	}
}

func TestProxySourceScopeAndDiagnostics(t *testing.T) {
	for _, raw := range []string{
		`{}`, `{"proxies":[]}`, `{"proxies":[{"name":"one","type":"tcp"},{"name":"two","type":"udp"}]}`,
		`{"proxies":[{"name":"web","type":"tcp"}],"visitors":[]}`,
		`{"proxies":[{"name":"web","type":"tcp"}],"auth":{"token":"secret"}}`,
		`{"proxies":[{"name":"web","type":"tcp"}],"serverAddr":"localhost"}`,
		`{"proxies":[{"name":"{{ .Envs.NAME }}","type":"tcp"}]}`,
		`{"proxies":[{"name":"web","type":"{{ .Envs.TYPE }}"}]}`,
		`{"proxies":[{"name":"web","type":"tcp","remotePort":70000,"futureOption":true}]}`,
	} {
		require.NotEmpty(t, InspectProxySource(ProxySource{Raw: []byte(raw), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}).Validation.BlockingErrors, raw)
	}
	source := ProxySource{Raw: []byte(`{"proxies":[{"name":"web","type":"tcp","remotePort":0,"localIP":"{{ .Envs.TARGET }}","futureOption":true}]}`), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
	result := InspectProxySource(source)
	require.Empty(t, result.Validation.BlockingErrors)
	require.NotEmpty(t, result.Validation.Warnings)
	require.NotEmpty(t, result.Validation.Warnings)
	patched, err := PatchProxySource(source, map[string]json.RawMessage{"name": json.RawMessage(`"renamed"`)})
	require.NoError(t, err)
	require.Equal(t, "renamed", InspectProxySource(patched).Name)
	_, err = ConvertProxySource(ProxySource{Raw: []byte("invalid"), Format: source.Format}, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML)
	require.Error(t, err)
}

func TestProxySourceNumericTemplateRetainsOriginal(t *testing.T) {
	source := ProxySource{Raw: []byte("[[proxies]]\nname='web'\ntype='tcp'\nlocalPort={{ .Envs.PORT }}\nremotePort=6000\n"), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}
	result := InspectProxySource(source)
	require.Equal(t, "web", result.Name)
	require.Empty(t, result.Validation.BlockingErrors)
	require.NotEmpty(t, result.Validation.Warnings)
	require.Empty(t, result.ProxyJSON, "unrendered numeric templates have no lossless form view")
	same, err := ConvertProxySource(source, source.Format)
	require.NoError(t, err)
	require.Equal(t, source.Raw, same.Raw)
	_, err = ConvertProxySource(source, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON)
	require.Error(t, err, "a conversion must not replace a template with its inspection placeholder")
}

func TestProxySourceReviewBoundaries(t *testing.T) {
	for _, format := range []pb.FRPConfigFormat{pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML} {
		raw := "proxies:\n- name: web\n  type: tcp\n  localPort: 80\n  remotePort: 6000\n  futureOption: 9007199254740993.0\n"
		if format == pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML {
			raw = "[[proxies]]\nname='web'\ntype='tcp'\nlocalPort=80\nremotePort=6000\nfutureOption=9007199254740993.0\n"
		}
		source := ProxySource{Raw: []byte(raw), Format: format}
		require.Contains(t, string(InspectProxySource(source).ProxyJSON), "9007199254740993.0")
		_, err := PatchProxySource(source, map[string]json.RawMessage{"localPort": json.RawMessage(`8080`)})
		require.Error(t, err, "unrepresentable numbers must not be rounded while editing another field")
		invalid := bytes.Replace(source.Raw, []byte("remotePort: 6000"), []byte("remotePort: 65535.000000000000000000001"), 1)
		invalid = bytes.Replace(invalid, []byte("remotePort=6000"), []byte("remotePort=65535.000000000000000000001"), 1)
		require.NotEmpty(t, InspectProxySource(ProxySource{Raw: invalid, Format: format}).Validation.BlockingErrors)
	}
	source := ProxySource{Raw: []byte(`{"proxies":[{"name":"web","type":"tcp","futureOption":{"unset":null}}]}`), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
	_, err := ConvertProxySource(source, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML)
	require.Error(t, err)
	source = ProxySource{Raw: []byte("[[proxies]]\nname='web'\ntype='tcp'\nfutureOption=2026-10-01\n"), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}
	_, err = ConvertProxySource(source, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON)
	require.Error(t, err)
	for _, raw := range []string{
		"# {{if false}}\n[[proxies]]\nname='web'\ntype='tcp'\n# {{end}}\n",
		"[[proxies]]\nname='web'\ntype='tcp'\n# {{printf \"\\n[[proxies]]\\nname='extra'\\ntype='tcp'\\n\"}}\n",
	} {
		require.NotEmpty(t, InspectProxySource(ProxySource{Raw: []byte(raw), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}).Validation.BlockingErrors)
	}
	source = ProxySource{Raw: []byte(`{"proxies":[{"name":"web","type":"tcp","{{ .Envs.KEY }}":"udp"}]}`), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
	require.NotEmpty(t, InspectProxySource(source).Validation.BlockingErrors)
	source = ProxySource{Raw: []byte("[[proxies]]\nname='web'\ntype='tcp'\nlocalPort={{ .Envs.PORT | printf \"%s\" }}\nremotePort=6000\n"), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}
	require.Empty(t, InspectProxySource(source).Validation.BlockingErrors)
}

func TestProxySourceReviewTemplateAndMarker(t *testing.T) {
	source := ProxySource{Raw: []byte("[[proxies]]\nname='web'\ntype='tcp'\nlocalPort=80\nremotePort=6000 # {{printf \"\\n[[proxies]]\\nname='extra'\\ntype='tcp'\\n\"}}\n"), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}
	require.NotEmpty(t, InspectProxySource(source).Validation.BlockingErrors)
	source.Raw = []byte("[[proxies]]\nname='web'\ntype='tcp'\nremotePort={{ index (parseNumberRange \"6000-6000\") 0 }}\n")
	require.Empty(t, InspectProxySource(source).Validation.BlockingErrors)
	source.Raw = []byte("[[proxies]]\nname='web'\ntype='tcp'\nfutureNumber=1.25\nfutureLabel=\"\\u005f_frpp_number_0\"\n")
	require.Contains(t, string(InspectProxySource(source).ProxyJSON), `"futureLabel":"__frpp_number_0"`)
	patched, err := PatchProxySource(source, map[string]json.RawMessage{"localPort": json.RawMessage(`8080`)})
	require.NoError(t, err)
	require.Contains(t, string(InspectProxySource(patched).ProxyJSON), `"futureLabel":"__frpp_number_0"`)
	source = ProxySource{Raw: []byte("proxies:\n- name: web\n  type: tcp\n  futureOption:\n    1.25: true\n    1: 1.5\n"), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML}
	patched, err = PatchProxySource(source, map[string]json.RawMessage{"localPort": json.RawMessage(`8080`)})
	require.NoError(t, err)
	require.Contains(t, string(patched.Raw), "1.25: true")
	require.Contains(t, string(patched.Raw), "1: 1.5")
	require.NotContains(t, string(patched.Raw), "__frpp_number_")
}

func TestProxySourceYAMLCommentsAndNumericKeys(t *testing.T) {
	source := ProxySource{Raw: []byte("proxies:\n- name: web\n  type: tcp\n  futureLabel: don't\n  remotePort: 6000 # {{printf \"\\n- name: extra\\n  type: tcp\\n\"}}\n"), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML}
	require.NotEmpty(t, InspectProxySource(source).Validation.BlockingErrors)
	source.Raw = []byte("proxies:\n- name: web\n  type: tcp\n  futureOption:\n    9007199254740993.0: true\n")
	_, err := PatchProxySource(source, map[string]json.RawMessage{"localPort": json.RawMessage(`8080`)})
	require.Error(t, err)
	source.Raw = []byte("proxies:\n- name: web\n  type: tcp\n  futureFloat: &num 1.25\n  futureOption:\n    *num: true\n")
	patched, err := PatchProxySource(source, map[string]json.RawMessage{"localPort": json.RawMessage(`8080`)})
	require.NoError(t, err)
	require.Contains(t, string(patched.Raw), "1.25: true")
	require.NotContains(t, string(patched.Raw), "__frpp_number_")
}

func TestProxySourceMetadataSurvivesFormatConversion(t *testing.T) {
	for _, format := range []pb.FRPConfigFormat{pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML} {
		original := ProxySource{Raw: []byte(`{"proxies":[{"name":"web","type":"http","localPort":3000,"customDomains":["internal.test"],"metadatas":{"team":"engineering"}}]}`), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
		source, err := ConvertProxySource(original, format)
		require.NoError(t, err)
		inspected := InspectProxySource(source)
		require.Empty(t, inspected.Validation.BlockingErrors)
		require.Contains(t, string(inspected.ProxyJSON), `"type":"http"`)
		require.Contains(t, string(inspected.ProxyJSON), `"team":"engineering"`)
	}
}

func TestNativeHTTPSFormatsKeepRoutes(t *testing.T) {
	source := ProxySource{Raw: []byte(`{"proxies":[{"name":"album","type":"https","subdomain":"album","localPort":443,"transport":{"useCompression":true}}]}`), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
	for _, format := range []pb.FRPConfigFormat{pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON} {
		converted, err := ConvertProxySource(source, format)
		require.NoError(t, err)
		view := InspectProxySource(converted)
		require.Equal(t, "https", view.ProxyType)
		require.Empty(t, view.Validation.BlockingErrors)
		require.JSONEq(t, string(InspectProxySource(source).ProxyJSON), string(view.ProxyJSON))
		require.NotContains(t, string(view.ProxyJSON), "locations")
	}
	require.NoError(t, ValidateServiceAccessURL("http://album.example.com/photos", "https"))
	require.NoError(t, ValidateServiceAccessURL("https://album.example.com/photos", "https"))
	require.Error(t, ValidateServiceAccessURL("tcp://album.example.com:443", "https"))
}
