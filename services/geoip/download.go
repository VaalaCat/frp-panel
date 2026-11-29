package geoip

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/oschwald/maxminddb-golang"
)

const maxPanelDBBytes = 256 << 20

var (
	globalIPv6           = netip.MustParsePrefix("2000::/3")
	panelBlockedPrefixes = []netip.Prefix{
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("168.63.129.16/32"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2002::/16"),
	}
)

// IsPanelDBURLValid 地址是否是可用于面板下载的 HTTP 或 HTTPS 地址？
func IsPanelDBURLValid(downloadURL string) bool {
	// 1. 检查协议、主机和认证信息。
	parsed, err := url.Parse(downloadURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return false
	}

	// 2. IP 字面量必须是可连接的公网地址。
	ip, err := netip.ParseAddr(parsed.Hostname())
	return err != nil || isPanelDBDownloadIP(ip)
}

// newPanelDBClient 创建直连公网的面板下载客户端。
func newPanelDBClient() *http.Client {
	// 1. 直接连接获准的 IP，并检查每次重定向的地址。
	return &http.Client{
		Timeout: 2 * time.Minute,
		Transport: &http.Transport{
			DialContext:            dialPanelDB,
			DisableCompression:     true,
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    10 * time.Second,
			ResponseHeaderTimeout:  15 * time.Second,
			IdleConnTimeout:        30 * time.Second,
			MaxResponseHeaderBytes: 1 << 20,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 || !IsPanelDBURLValid(req.URL.String()) {
				return errors.New("invalid GeoIP database download redirect")
			}
			req.Header.Del("Referer")
			return nil
		},
	}
}

// dialPanelDB 解析下载域名并尝试已检查的公网 IP。
func dialPanelDB(ctx context.Context, network, address string) (net.Conn, error) {
	// 1. 解析本次连接的地址并取得本机网卡地址。
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	localAddrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	localIPs := make(map[netip.Addr]bool, len(localAddrs))
	for _, addr := range localAddrs {
		if prefix, err := netip.ParsePrefix(addr.String()); err == nil {
			localIPs[prefix.Addr().Unmap()] = true
		}
	}

	// 2. 跳过内网、特殊地址和本机地址，直接拨号到通过检查的 IP。
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !isPanelDBDownloadIP(ip) || localIPs[ip] {
			continue
		}
		if conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("no reachable public GeoIP database download address")
}

// isPanelDBDownloadIP IP 是否适用于公网下载？
func isPanelDBDownloadIP(ip netip.Addr) bool {
	// 1. 检查公网网段并排除特殊用途地址。
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !isPublicIP(ip) || (ip.Is6() && !globalIPv6.Contains(ip)) {
		return false
	}
	for _, prefix := range panelBlockedPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// downloadDB 下载原始或 gzip 压缩的数据库。
func downloadDB(ctx context.Context, client *http.Client, downloadURL, githubProxy string, maxBytes int64) ([]byte, error) {
	// 1. 创建下载请求，配置 GitHub 代理时改用代理地址。
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(req.URL.Hostname())
	if githubProxy != "" && (host == "github.com" || strings.HasSuffix(host, ".github.com") || strings.HasSuffix(host, ".githubusercontent.com")) {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(githubProxy, "/")+"/"+downloadURL, nil)
		if err != nil {
			return nil, err
		}
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}

	// 2. 读取正文，启用大小限制时检查压缩前和解压后的字节数。
	body := io.Reader(resp.Body)
	var limitedBody *io.LimitedReader
	if maxBytes > 0 {
		if resp.ContentLength > maxBytes {
			return nil, errors.New("GeoIP database exceeds download size limit")
		}
		limitedBody = &io.LimitedReader{R: body, N: maxBytes + 1}
		body = limitedBody
	}
	buffer := bufio.NewReader(body)
	magic, _ := buffer.Peek(2)
	body = buffer
	if strings.HasSuffix(strings.ToLower(req.URL.Path), ".gz") || bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		z, err := gzip.NewReader(buffer)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		body = z
	}
	if limitedBody != nil {
		body = io.LimitReader(body, maxBytes+1)
	}
	raw, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}
	if limitedBody != nil && (int64(len(raw)) > maxBytes || limitedBody.N == 0) {
		return nil, errors.New("GeoIP database exceeds download size limit")
	}
	return raw, nil
}

// openPanelDB 打开面板库并检查城市库类型。
func openPanelDB(raw []byte) (reader *maxminddb.Reader, err error) {
	// 1. 解析 MMDB，返回异常格式的解析错误。
	defer func() {
		if recover() != nil {
			reader = nil
			err = errors.New("invalid GeoIP database")
		}
	}()
	reader, err = maxminddb.FromBytes(raw)
	if err != nil {
		return nil, err
	}
	meta := reader.Metadata
	if meta.BinaryFormatMajorVersion != 2 ||
		(meta.IPVersion != 4 && meta.IPVersion != 6) || meta.NodeCount == 0 ||
		meta.NodeCount > uint(len(raw))/(meta.RecordSize/4) {
		return nil, errors.New("invalid GeoIP database metadata")
	}

	// 2. 检查标准城市库及其兼容类型。
	switch meta.DatabaseType {
	case "GeoIP2-City", "GeoLite2-City", "DBIP-City", "DBIP-City-Lite", "City (compat=GeoLite2-City)":
		return reader, nil
	default:
		return nil, errors.New("GeoIP database is not a supported city database")
	}
}

// readGzip 解压 gzip 数据并返回数据库字节。
func readGzip(raw []byte) ([]byte, error) {
	// 1. 读取 gzip 流中的数据库字节。
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer z.Close()
	return io.ReadAll(z)
}
