package geoip

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/oschwald/maxminddb-golang"
)

const (
	fallbackDBPath = "./geoip.mmdb"
	refreshAfter   = 7 * 24 * time.Hour
)

type Resolver struct {
	reader   atomic.Pointer[maxminddb.Reader]
	cancel   context.CancelFunc
	download sync.WaitGroup
}

type cityRecord struct {
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
	CountryCode string `maxminddb:"country_code"`
	City        struct {
		Names struct {
			ZhCN string `maxminddb:"zh-CN"`
			EN   string `maxminddb:"en"`
		} `maxminddb:"names"`
	} `maxminddb:"city"`
	Location struct {
		Latitude  *float64 `maxminddb:"latitude"`
		Longitude *float64 `maxminddb:"longitude"`
	} `maxminddb:"location"`
}

// NewResolver 加载首个可用的 GeoIP 库，并在需要时启动后台下载。
func NewResolver(dbPath, downloadURL, githubProxy string) *Resolver {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Resolver{cancel: cancel}

	// 1. 按配置路径、当前目录的顺序加载本地库。
	var modified time.Time
	for _, path := range []string{dbPath, fallbackDBPath} {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		reader, err := maxminddb.FromBytes(raw)
		if err != nil {
			continue
		}
		r.reader.Store(reader)
		if info, err := os.Stat(path); err == nil {
			modified = info.ModTime()
		}
		break
	}

	// 2. 本地库不可用时加载内嵌国家库。
	if r.reader.Load() == nil {
		raw, err := readGzip(embeddedCountryDB)
		if err == nil {
			var reader *maxminddb.Reader
			reader, err = maxminddb.FromBytes(raw)
			if err == nil {
				r.reader.Store(reader)
			}
		}
		if err != nil {
			logger.Instance().WithError(err).Warn("cannot load GeoIP database")
		}
	}

	// 3. 缺少本地库或选中的本地库过期时，后台下载一次。
	if downloadURL != "" && time.Since(modified) > refreshAfter {
		r.download.Add(1)
		go func() {
			defer r.download.Done()
			if err := r.refresh(ctx, dbPath, downloadURL, githubProxy); err != nil {
				logger.Instance().WithError(err).Warn("cannot refresh GeoIP database")
			}
		}()
	}
	return r
}

// Lookup 判断地址来源并查询公网位置，缺少精确坐标时返回国家中心。
func (r *Resolver) Lookup(ipStr string) *pb.GeoLocation {
	// 1. 区分内网、保留地址和可查询的公网地址。
	ip := ParseRemoteIP(ipStr)
	if isLANOrNonPublicIP(ip) {
		return &pb.GeoLocation{Source: pb.GeoSource_GEO_SOURCE_LAN}
	}
	reader := r.reader.Load()
	if reader == nil || !isPublicIP(ip) {
		return &pb.GeoLocation{}
	}

	// 2. 从当前库读取国家、城市和坐标。
	var record cityRecord
	if err := reader.Lookup(ip.AsSlice(), &record); err != nil {
		return &pb.GeoLocation{}
	}
	country := record.Country.ISOCode
	if country == "" {
		country = record.CountryCode
	}
	city := record.City.Names.ZhCN
	if city == "" {
		city = record.City.Names.EN
	}

	// 3. 优先返回库里的坐标，否则只返回国家中心。
	lat, lon := record.Location.Latitude, record.Location.Longitude
	if lat != nil && lon != nil && *lat >= -90 && *lat <= 90 && *lon >= -180 && *lon <= 180 {
		return &pb.GeoLocation{
			Source:    pb.GeoSource_GEO_SOURCE_GEOIP,
			Country:   country,
			City:      city,
			Latitude:  *lat,
			Longitude: *lon,
		}
	}
	if center, ok := countryCoords[country]; ok {
		return &pb.GeoLocation{
			Source:    pb.GeoSource_GEO_SOURCE_GEOIP,
			Country:   country,
			Latitude:  center[0],
			Longitude: center[1],
		}
	}
	return &pb.GeoLocation{}
}

// Close 取消后台下载并等待结束。
func (r *Resolver) Close() error {
	// 1. 通知后台下载退出并等待结束。
	r.cancel()
	r.download.Wait()
	return nil
}

// refresh 下载并验证新库，保存后切换当前查询使用的库。
func (r *Resolver) refresh(ctx context.Context, dbPath, downloadURL, githubProxy string) error {
	// 1. 下载数据库，识别并解压 gzip。
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	host := strings.ToLower(req.URL.Hostname())
	if githubProxy != "" && (host == "github.com" || strings.HasSuffix(host, ".github.com") || strings.HasSuffix(host, ".githubusercontent.com")) {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(githubProxy, "/")+"/"+downloadURL, nil)
		if err != nil {
			return err
		}
	}
	req.Header.Set("Accept-Encoding", "identity")
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if strings.HasSuffix(strings.ToLower(req.URL.Path), ".gz") || bytes.HasPrefix(raw, []byte{0x1f, 0x8b}) {
		raw, err = readGzip(raw)
		if err != nil {
			return err
		}
	}

	// 2. 优先写入配置目录，失败时改用当前目录。
	if dbPath == "" {
		dbPath = fallbackDBPath
	}
	temp, err := writeTempDB(dbPath, raw)
	if err != nil && dbPath != fallbackDBPath {
		dbPath = fallbackDBPath
		temp, err = writeTempDB(dbPath, raw)
	}
	if err != nil {
		return err
	}
	defer os.Remove(temp)

	// 3. 打开新库后原子替换文件，再切换查询使用的 Reader。
	reader, err := maxminddb.FromBytes(raw)
	if err != nil {
		return err
	}
	if err := os.Rename(temp, dbPath); err != nil {
		return err
	}
	r.reader.Store(reader)
	return nil
}

// writeTempDB 在目标库的同一目录写入临时文件。
func writeTempDB(path string, raw []byte) (string, error) {
	// 1. 准备目标目录和临时文件。
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(dir, ".geoip-*.mmdb")
	if err != nil {
		return "", err
	}

	// 2. 写入并关闭文件，失败时删除临时文件。
	_, writeErr := temp.Write(raw)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		_ = os.Remove(temp.Name())
		return "", err
	}
	return temp.Name(), nil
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
