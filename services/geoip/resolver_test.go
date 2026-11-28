package geoip

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
)

func TestLookupEmbedded(t *testing.T) {
	t.Chdir(t.TempDir())
	r := NewResolver("missing.mmdb", "", "")
	t.Cleanup(func() { require.NoError(t, r.Close()) })

	for _, ip := range []string{"10.0.0.1", "127.0.0.1", "169.254.1.1", "100.127.255.254", "::1", "fd00::1", "fe80::1%eth0"} {
		require.Equal(t, pb.GeoSource_GEO_SOURCE_LAN, r.Lookup(ip).GetSource(), ip)
	}
	for _, ip := range []string{"hostname", "0.0.0.0", "::", "255.255.255.255", "224.0.0.1", "ff02::1", "192.0.2.1", "198.51.100.1", "203.0.113.1", "2001:db8::1", "3fff::1"} {
		require.Equal(t, pb.GeoSource_GEO_SOURCE_UNSPECIFIED, r.Lookup(ip).GetSource(), ip)
	}

	got := r.Lookup("8.8.8.8:53")
	require.Equal(t, pb.GeoSource_GEO_SOURCE_GEOIP, got.GetSource())
	require.Equal(t, "US", got.GetCountry())
	require.Equal(t, 39.538479, got.GetLatitude())
	require.Equal(t, -97.482602, got.GetLongitude())
	require.Empty(t, got.GetCity())
	require.Equal(t, pb.GeoSource_GEO_SOURCE_GEOIP, r.Lookup("[2606:4700:4700::1111]:443").GetSource())
}

func TestLookupLocalRecords(t *testing.T) {
	t.Chdir(t.TempDir())
	raw, _ := testDatabase(t)
	require.NoError(t, os.WriteFile("invalid.mmdb", []byte("invalid"), 0o600))
	require.NoError(t, os.WriteFile("geoip.mmdb", raw, 0o600))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		t.Error("download was requested despite a fresh local database")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	r := NewResolver("invalid.mmdb", server.URL, "")
	t.Cleanup(func() { require.NoError(t, r.Close()) })
	r.download.Wait()

	got := r.Lookup("8.8.8.8")
	require.Equal(t, pb.GeoSource_GEO_SOURCE_GEOIP, got.GetSource())
	require.Equal(t, "JP", got.GetCountry())
	require.Equal(t, "东京", got.GetCity())
	require.Zero(t, got.GetLatitude())
	require.Zero(t, got.GetLongitude())

	got = r.Lookup("9.9.9.9")
	require.Equal(t, pb.GeoSource_GEO_SOURCE_GEOIP, got.GetSource())
	require.Equal(t, "DE", got.GetCountry())
	require.Equal(t, "Berlin", got.GetCity())
	require.Equal(t, 52.5, got.GetLatitude())
	require.Equal(t, 13.4, got.GetLongitude())

	got = r.Lookup("1.1.1.1")
	require.Equal(t, pb.GeoSource_GEO_SOURCE_GEOIP, got.GetSource())
	require.Equal(t, "US", got.GetCountry())
	require.Equal(t, 39.538479, got.GetLatitude())
	require.Equal(t, -97.482602, got.GetLongitude())
	require.Empty(t, got.GetCity())
	require.Equal(t, pb.GeoSource_GEO_SOURCE_UNSPECIFIED, r.Lookup("4.4.4.4").GetSource())
}

func TestDownloadSwitchesDatabase(t *testing.T) {
	t.Chdir(t.TempDir())
	raw, compressed := testDatabase(t)
	for _, tc := range []struct {
		name            string
		path            string
		body            []byte
		contentEncoding string
	}{
		{name: "raw", path: "/geoip.mmdb", body: raw},
		{
			name:            "gzip suffix",
			path:            "/geoip.mmdb.gz?version=1",
			body:            compressed,
			contentEncoding: "gzip",
		},
		{name: "gzip magic", path: "/download", body: compressed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				select {
				case <-release:
					if tc.contentEncoding != "" {
						w.Header().Set("Content-Encoding", tc.contentEncoding)
					}
					_, _ = w.Write(tc.body)
				case <-req.Context().Done():
				}
			}))
			defer server.Close()

			path := filepath.Join(t.TempDir(), "data", "geoip.mmdb")
			r := NewResolver(path, server.URL+tc.path, "")
			defer r.Close()
			require.Equal(t, "US", r.Lookup("8.8.8.8").GetCountry())

			close(release)
			r.download.Wait()
			require.Equal(t, "JP", r.Lookup("8.8.8.8").GetCountry())
			saved, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, raw, saved)
		})
	}
}

func TestDownloadFailureKeepsStaleDatabase(t *testing.T) {
	t.Chdir(t.TempDir())
	raw, _ := testDatabase(t)
	for _, tc := range []struct {
		name string
		code int
	}{
		{name: "invalid database", code: http.StatusOK},
		{name: "HTTP failure", code: http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requested := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				requested <- struct{}{}
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte("invalid"))
			}))
			defer server.Close()

			dir := t.TempDir()
			path := filepath.Join(dir, "geoip.mmdb")
			require.NoError(t, os.WriteFile(path, raw, 0o600))
			old := time.Now().Add(-8 * 24 * time.Hour)
			require.NoError(t, os.Chtimes(path, old, old))

			r := NewResolver(path, server.URL, "")
			defer r.Close()
			r.download.Wait()

			require.Len(t, requested, 1)
			require.Equal(t, "JP", r.Lookup("8.8.8.8").GetCountry())
			saved, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, raw, saved)
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Len(t, entries, 1)
		})
	}
}

func TestDownloadUsesGitHubProxyAndWritableFallback(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("blocked", nil, 0o600))
	raw, _ := testDatabase(t)
	requested := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requested <- req.URL.Path
		_, _ = w.Write(raw)
	}))
	defer server.Close()

	r := NewResolver("blocked/geoip.mmdb", "https://github.com/example/db/geoip.mmdb", server.URL+"/")
	defer r.Close()
	r.download.Wait()
	require.Len(t, requested, 1)
	require.Equal(t, "/https://github.com/example/db/geoip.mmdb", <-requested)
	require.Equal(t, "JP", r.Lookup("8.8.8.8").GetCountry())
	saved, err := os.ReadFile("geoip.mmdb")
	require.NoError(t, err)
	require.Equal(t, raw, saved)
}

func TestConcurrentLookupAndClose(t *testing.T) {
	t.Chdir(t.TempDir())
	started := make(chan struct{})
	cancelled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		close(started)
		<-req.Context().Done()
		close(cancelled)
	}))
	defer server.Close()

	r := NewResolver("missing.mmdb", server.URL, "")
	defer r.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("download did not start")
	}

	var lookups sync.WaitGroup
	for range 8 {
		lookups.Add(1)
		go func() {
			defer lookups.Done()
			for range 200 {
				if got := r.Lookup("8.8.8.8").GetCountry(); got != "US" {
					t.Errorf("Lookup returned country %q", got)
					return
				}
			}
		}()
	}
	err := r.Close()
	lookups.Wait()
	require.NoError(t, err)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not cancel the HTTP request")
	}
}

// testDatabase 返回小型 MMDB 样本及其 gzip 版本。
func testDatabase(t *testing.T) ([]byte, []byte) {
	t.Helper()
	// 8.8.8.8 含双语城市和零坐标，1.1.1.1 含扁平国家码及单个坐标，9.9.9.9 仅有英文城市。
	compressed, err := base64.StdEncoding.DecodeString(`
H4sIAAAAAAAAA13Q53cUVRgG8GdjAEEMvao4KNKJFAs2smyyyWaThdBByjo7e7M7sDuzzsxiNkozdIKodKSFpvSiKIZmpFhI4E+Q
hXzxE/4JTp7kYuKce37nOe997zt3BvAAHwE5wGzgGeABkEs7AQrQmbkLddezQFeGbvQ52p0+T/NoD9nfE+jF0Jv2oX1pP9qfDpD9
A4FBDIPpC/RF+hIdQl+W/X8BQxleAWYBrwLvAcNYeY0OpyNk/0hgFMNoOoaOpeNoPn1d9o8HJjBMpJPoG/RN+hZ9W/ZPBt5heLdF
T+tb3qcf0Cm0QPZ7gakMPlkpBIoY/LSYlsjdAFDKEJSVMqCcIUSn0elytwKYwTCzreKpklvumgPMBRYB82RlPrCA4UO6sF2zuxbT
JTQsiyqQZogAmixGAQGYQKWsxGic6nQpXUYTNEkNeSRFP6YWtanT7krL6SfU/bRrQAY4AVSz8in9DDgErAC+Alaysoqupmvo57SG
rqXr6Hq6gW6km+hm4EtgC3Mt3Uq/oNs6/jd3fS3DdroD2Mmwi+6me2TPXroP+IZhPz0gdw/KcFiGOuCIzEeBYwzHO17gW+A7hpP0
FD0NnGc4A5xlONfx1AXgIsMlWfme/gBclpUf6U/AFYafZb0euNpu1HUZbtCbwC8MDfRXeovepnfoXfob/V1O+IP+Se8BjQxN9H67
N3Z8HhdpupPJ+g01KeysTxjl/io1mUoIpaVerplpw7EyYc2MCt+cWYGEqamObhrZ0oRpxHQnHRXxgn9aRzUrnqzS5ZGS559tLsuY
/ur4uMJpxc1X9jfXnylpG5QN6LbZOi1YoQxRxij5jwIJdyQnyUspk5Xax5yWVfKKfcJK6IYSyyopX5HfPaDUxL1Bb1tn3Du6seVp
Ot30JKRWhXQjmq+Zyb8XRnRDdW9eaVpJ1Qkn1aWmFV4uLNu9fV3O/3d147/dw2WRtJ6IhkXK1OKeHE8oqjpqRLVF2MmkRLBEmKUV
iiNspywqbM3SUy0/5GFQTz0dn1uaUI1YWo0JG7lBw/3aML+/4UGZJTTTioZtvVrUDfwXk+YhImcGAAA=
`)
	require.NoError(t, err)
	z, err := gzip.NewReader(bytes.NewReader(compressed))
	require.NoError(t, err)
	defer z.Close()
	raw, err := io.ReadAll(z)
	require.NoError(t, err)
	return raw, compressed
}
