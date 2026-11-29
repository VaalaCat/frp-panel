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
	"strings"
	"sync"
	"sync/atomic"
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

func TestPanelDatabaseApplyRetryAndClear(t *testing.T) {
	// 1. 使用本地库定位，面板下载成功后热切到新库。
	t.Chdir(t.TempDir())
	raw, compressed := testDatabase(t)
	localDBPath := filepath.Join("data", "geoip.mmdb")
	cachePath := filepath.Join("data", "geoip-panel.mmdb")
	require.NoError(t, os.MkdirAll(filepath.Dir(localDBPath), 0o755))
	localRaw := bytes.Replace(raw, []byte("JP"), []byte("FR"), 1)
	require.NoError(t, os.WriteFile(localDBPath, localRaw, 0o600))
	var retryAttempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/country" {
			_, _ = w.Write(embeddedCountryDB)
			return
		}
		if req.URL.Path == "/retry" && retryAttempts.Add(1) == 1 {
			_, _ = w.Write([]byte("not an MMDB"))
			return
		}
		_, _ = w.Write(compressed)
	}))
	defer server.Close()
	r := NewResolver(localDBPath, "", "")
	defer r.Close()
	r.panelClient = server.Client()
	downloadURL := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	require.Equal(t, "FR", r.Lookup("8.8.8.8").GetCountry())

	steps := []struct {
		name    string
		url     string
		status  pb.GeoIPDBStatus
		country string
	}{
		{
			name:    "apply",
			url:     downloadURL,
			status:  pb.GeoIPDBStatus_GEO_IP_DB_STATUS_APPLIED,
			country: "JP",
		},
		{
			name:    "failure keeps the applied database",
			url:     downloadURL + "/retry",
			status:  pb.GeoIPDBStatus_GEO_IP_DB_STATUS_FAILED,
			country: "JP",
		},
		{
			name:    "retry the same URL",
			url:     downloadURL + "/retry",
			status:  pb.GeoIPDBStatus_GEO_IP_DB_STATUS_APPLIED,
			country: "JP",
		},
		{
			name:    "reject a valid country database",
			url:     downloadURL + "/country",
			status:  pb.GeoIPDBStatus_GEO_IP_DB_STATUS_FAILED,
			country: "JP",
		},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			r.SetPanelDBURL(step.url)
			r.download.Wait()
			require.Equal(t, step.status, r.GetPanelDBStatus(step.url))
			require.Equal(t, step.country, r.Lookup("8.8.8.8").GetCountry())
			saved, err := os.ReadFile(cachePath)
			require.NoError(t, err)
			require.Equal(t, raw, saved)
			saved, err = os.ReadFile(localDBPath)
			require.NoError(t, err)
			require.Equal(t, localRaw, saved)
		})
	}

	// 2. 启动时仅在配置面板地址后加载上次保存的面板库。
	restarted := NewResolver(localDBPath, "", "")
	require.Equal(t, "FR", restarted.Lookup("8.8.8.8").GetCountry())
	failedURL := "https://127.0.0.1/city.mmdb"
	restarted.RestorePanelDB(failedURL)
	restarted.download.Wait()
	require.Equal(t, pb.GeoIPDBStatus_GEO_IP_DB_STATUS_FAILED, restarted.GetPanelDBStatus(failedURL))
	require.Equal(t, "JP", restarted.Lookup("8.8.8.8").GetCountry())
	require.NoError(t, restarted.Close())

	// 3. 清空后删除缓存；重新配置失败及重启时都使用本地库。
	r.SetPanelDBURL("")
	require.Equal(t, pb.GeoIPDBStatus_GEO_IP_DB_STATUS_UNSPECIFIED, r.GetPanelDBStatus(""))
	require.NoFileExists(t, cachePath)
	require.Equal(t, "FR", r.Lookup("8.8.8.8").GetCountry())
	r.SetPanelDBURL(failedURL)
	r.download.Wait()
	require.Equal(t, pb.GeoIPDBStatus_GEO_IP_DB_STATUS_FAILED, r.GetPanelDBStatus(failedURL))
	require.Equal(t, "FR", r.Lookup("8.8.8.8").GetCountry())

	restarted = NewResolver(localDBPath, "", "")
	defer restarted.Close()
	restarted.RestorePanelDB(failedURL)
	restarted.download.Wait()
	require.Equal(t, pb.GeoIPDBStatus_GEO_IP_DB_STATUS_FAILED, restarted.GetPanelDBStatus(failedURL))
	require.Equal(t, "FR", restarted.Lookup("8.8.8.8").GetCountry())
}

func TestClearCancelsPanelDatabaseDownload(t *testing.T) {
	// 1. 启动一个仍在等待上游响应的下载。
	t.Chdir(t.TempDir())
	started := make(chan struct{})
	cancelled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		close(started)
		<-req.Context().Done()
		close(cancelled)
	}))
	defer server.Close()
	r := NewResolver("", "", "")
	defer r.Close()
	r.panelClient = server.Client()
	downloadURL := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	r.SetPanelDBURL(downloadURL)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("panel download did not start")
	}
	require.Equal(t, pb.GeoIPDBStatus_GEO_IP_DB_STATUS_DOWNLOADING, r.GetPanelDBStatus(downloadURL))

	// 2. 清空配置后取消旧请求，且不生成面板缓存。
	r.SetPanelDBURL("")
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("clear did not cancel the panel download")
	}
	r.download.Wait()
	require.Equal(t, pb.GeoIPDBStatus_GEO_IP_DB_STATUS_UNSPECIFIED, r.GetPanelDBStatus(""))
	require.Equal(t, "US", r.Lookup("8.8.8.8").GetCountry())
	require.NoFileExists(t, panelDBPath)
}

func TestPanelDatabaseStoresInWritableFallback(t *testing.T) {
	// 1. 将配置目录设为不可写的路径并提供可下载的城市库。
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("blocked", nil, 0o600))
	raw, _ := testDatabase(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	r := NewResolver("blocked/geoip.mmdb", "", "")
	defer r.Close()
	r.panelClient = server.Client()
	downloadURL := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)

	// 2. 当前目录保存独立的面板库，清除时同时删除回退缓存。
	r.SetPanelDBURL(downloadURL)
	r.download.Wait()
	require.Equal(t, pb.GeoIPDBStatus_GEO_IP_DB_STATUS_APPLIED, r.GetPanelDBStatus(downloadURL))
	saved, err := os.ReadFile("geoip-panel.mmdb")
	require.NoError(t, err)
	require.Equal(t, raw, saved)
	r.SetPanelDBURL("")
	require.NoFileExists(t, "geoip-panel.mmdb")
	assertLocalDB, err := os.ReadFile("blocked")
	require.NoError(t, err)
	require.Empty(t, assertLocalDB)
}

// testDatabase 返回小型 MMDB 样本及其 gzip 版本。
func testDatabase(t *testing.T) ([]byte, []byte) {
	t.Helper()
	// 8.8.8.8 含双语城市和零坐标，1.1.1.1 含扁平国家码及单个坐标，9.9.9.9 仅有英文城市。
	compressed, err := base64.StdEncoding.DecodeString(`
H4sIAAAAAAACA13Q53cUVRgG8GdjAGkRpQoIA9IhofcWNtmUTRYioQnIMpm97A7sziyzs5CN9CIoHQEBEQmo9KJICwiE3kL+BNiQ
L3zSP8HJk1xImHPP7zznve+8c+cCLmAxkALMAj4CqoFU2gxQgObMLaizPgZaMrSirWkb2pam0U9kfzvgU4bPaHvagXaknWhn2d8F
+JyhK+1Gu9MvaA/aU/a/Anox9AaKgS+BiUAfVvrSfrS/7B8ADGQYRAfTITSdZtChsn8YMJxhBB1JR9HRdAwdK/vHAeMZJtTpqv/K
JDqZTqFTZX8mMI3BLStZQDaDh+bQXLmbB+QzeGWlAChk8NHpdIbcLQK+YpjZUHGVyi1nzQbmAAuBubIyD/iaYT5d0KjZWd/QRdQv
iyoQZygBNFkMAAIwgSWyEqQhqtOldBkN0wg15CtRupxaNEbtRkdaQVdS59duAQngD6CMlW/pKuBXYDWwB1jDylq6jq6nG+hGuolu
pt/RLXQr/Z7+AOwGtjFvpzvoTrqr6b05a68MP9J9wH6GA/QnelD2HKKHgZ8ZjtBf5O5RGY7JUA4cl/kE8BvD700PcBI4xXCanqFn
gYsM54DzDBeavnUJ+JPhL1m5TP8GrsjKVXoNuM5wQ9YrgJuNRv0jw216B7jLUEnv0fv0AX1IH9HH9Imc8JQ+o8+BFwxV9GWjLzZ9
3mRrup1Iegw1ImJJtzAKPaVqJBoWSl29UDPjhm0l/JoZEO7ZxXlhU1Nt3TSS+WHTCOp2PCBCU/+rH1WruJJKixolzTPLXJYwPWWh
9KzpObXXj9RWnMttGJTM02Nm/TRvkdJDGaxk1OSFnZGcJA+ljFO2v+G0pJKW4xZWWDeUYFKJurM9zgvKxlCmN7OhM5Q56EXdU3W2
6l+fWurTjUCGZkbeLijRDdU5+RLTiqi2P6IuNS3/CmHFnNOXp3y4qxvvd48VlMT1cMAvoqYWcqW4fAHVVkvUmPDbiajw5QqzULfF
iPQs54IKAiKmWXq07k5ee/Xouy+k5odVIxhXgyKGVK/h/LCfV1BZXWAJzbQC/pheJsq7/A8H8v6EagYAAA==
`)
	require.NoError(t, err)
	z, err := gzip.NewReader(bytes.NewReader(compressed))
	require.NoError(t, err)
	defer z.Close()
	raw, err := io.ReadAll(z)
	require.NoError(t, err)
	return raw, compressed
}
