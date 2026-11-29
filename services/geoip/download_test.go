package geoip

import (
	"bytes"
	"compress/gzip"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPanelDBDownloadBlocksLocalRedirect(t *testing.T) {
	// 1. 只将测试上游连接重定向到本地测试服务器。
	local := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("panel download followed a redirect to a local server")
	}))
	defer local.Close()
	for _, redirectURL := range []string{local.URL, strings.Replace(local.URL, "127.0.0.1", "localhost", 1)} {
		t.Run(redirectURL, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				http.Redirect(w, req, redirectURL, http.StatusFound)
			}))
			defer upstream.Close()
			client := newPanelDBClient()
			defer client.CloseIdleConnections()
			transport := client.Transport.(*http.Transport)
			dial := transport.DialContext
			transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				if addr == "panel.example:80" {
					return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
				}
				return dial(ctx, network, addr)
			}

			// 2. 使用生产客户端规则拒绝重定向中的本地地址。
			_, err := downloadDB(t.Context(), client, "http://panel.example/database.mmdb", "", maxPanelDBBytes)
			require.Error(t, err)
		})
	}
}

func TestPanelDBDownloadLimitsWireAndDecodedSize(t *testing.T) {
	// 1. 准备大小相同的原始流和 gzip 流。
	const limit = 1024
	raw := bytes.Repeat([]byte("x"), 2*limit)
	var compressed bytes.Buffer
	z := gzip.NewWriter(&compressed)
	_, err := z.Write(raw)
	require.NoError(t, err)
	require.NoError(t, z.Close())
	require.Less(t, compressed.Len(), limit)

	// 2. 验证任一流超过上限都会被拒绝。
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{name: "wire", body: raw},
		{name: "decoded", body: compressed.Bytes()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.(http.Flusher).Flush()
				_, _ = w.Write(tc.body)
			}))
			defer server.Close()
			_, err := downloadDB(t.Context(), server.Client(), server.URL, "", limit)
			require.Error(t, err)
		})
	}
}
