package geoip

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/oschwald/maxminddb-golang"
)

const (
	fallbackDBPath = "./geoip.mmdb"
	panelDBPath    = "geoip-panel.mmdb"
	refreshAfter   = 7 * 24 * time.Hour
)

type Resolver struct {
	fallbackReader atomic.Pointer[maxminddb.Reader]
	panelReader    atomic.Pointer[maxminddb.Reader]
	ctx            context.Context
	cancel         context.CancelFunc
	download       sync.WaitGroup

	panelMu         sync.Mutex
	panelURL        string
	panelStatus     pb.GeoIPDBStatus
	panelCancel     context.CancelFunc
	panelClient     *http.Client
	panelCachePaths []string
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
	// 1. 创建下载环境并为面板库选择独立的缓存文件。
	ctx, cancel := context.WithCancel(context.Background())
	r := &Resolver{
		ctx:             ctx,
		cancel:          cancel,
		panelClient:     newPanelDBClient(),
		panelCachePaths: panelDBCachePaths(dbPath),
	}

	// 2. 按配置路径、当前目录的顺序加载本地库。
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
		r.fallbackReader.Store(reader)
		if info, err := os.Stat(path); err == nil {
			modified = info.ModTime()
		}
		break
	}

	// 3. 本地库不可用时加载内嵌国家库。
	if r.fallbackReader.Load() == nil {
		raw, err := readGzip(embeddedCountryDB)
		if err == nil {
			var reader *maxminddb.Reader
			reader, err = maxminddb.FromBytes(raw)
			if err == nil {
				r.fallbackReader.Store(reader)
			}
		}
		if err != nil {
			logger.Instance().WithError(err).Warn("cannot load GeoIP database")
		}
	}

	// 4. 缺少本地库或选中的本地库过期时，后台下载一次。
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

// RestorePanelDB 加载面板缓存并刷新系统设置中的数据库。
func (r *Resolver) RestorePanelDB(downloadURL string) {
	// 1. 读取上次成功保存的面板库。
	if downloadURL == "" {
		return
	}
	var latest time.Time
	for _, path := range r.panelCachePaths {
		if info, err := os.Stat(path); err == nil && info.ModTime().After(latest) && info.Size() <= maxPanelDBBytes {
			if raw, err := os.ReadFile(path); err == nil {
				if reader, err := openPanelDB(raw); err == nil {
					latest = info.ModTime()
					r.panelReader.Store(reader)
				}
			}
		}
	}

	// 2. 后台下载当前配置的数据库。
	r.SetPanelDBURL(downloadURL)
}

// SetPanelDBURL 切换面板下载地址或重新尝试失败的下载。
func (r *Resolver) SetPanelDBURL(downloadURL string) {
	// 1. 保留同一地址的正在下载或已应用状态。
	r.panelMu.Lock()
	defer r.panelMu.Unlock()
	if r.ctx.Err() != nil || (downloadURL != "" && downloadURL == r.panelURL && r.panelStatus != pb.GeoIPDBStatus_GEO_IP_DB_STATUS_FAILED) {
		return
	}

	// 2. 取消旧下载；地址清空时停用并删除面板缓存。
	if r.panelCancel != nil {
		r.panelCancel()
		r.panelCancel = nil
	}
	r.panelURL = downloadURL
	if downloadURL == "" {
		r.panelReader.Store(nil)
		r.panelStatus = pb.GeoIPDBStatus_GEO_IP_DB_STATUS_UNSPECIFIED
		for _, path := range r.panelCachePaths {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				logger.Instance().WithError(err).Warn("cannot remove panel GeoIP database cache")
			}
		}
		return
	}

	// 3. 启动新任务并发布下载状态。
	ctx, cancel := context.WithCancel(r.ctx)
	r.panelCancel = cancel
	r.panelStatus = pb.GeoIPDBStatus_GEO_IP_DB_STATUS_DOWNLOADING
	r.download.Add(1)
	go r.refreshPanelDB(ctx, downloadURL)
}

// GetPanelDBStatus 返回指定地址当前的面板下载状态。
func (r *Resolver) GetPanelDBStatus(downloadURL string) pb.GeoIPDBStatus {
	// 1. 仅返回同一下载地址的状态。
	r.panelMu.Lock()
	defer r.panelMu.Unlock()
	if downloadURL != r.panelURL {
		return pb.GeoIPDBStatus_GEO_IP_DB_STATUS_UNSPECIFIED
	}
	return r.panelStatus
}

// Lookup 判断地址来源并查询公网位置，缺少精确坐标时返回国家中心。
func (r *Resolver) Lookup(ipStr string) *pb.GeoLocation {
	// 1. 区分内网、保留地址和可查询的公网地址。
	ip := ParseRemoteIP(ipStr)
	if isLANOrNonPublicIP(ip) {
		return &pb.GeoLocation{Source: pb.GeoSource_GEO_SOURCE_LAN}
	}
	reader := r.panelReader.Load()
	if reader == nil {
		reader = r.fallbackReader.Load()
	}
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
	// 1. 在下载锁内停止创建任务并取消现有任务。
	r.panelMu.Lock()
	r.cancel()
	r.panelMu.Unlock()

	// 2. 等待后台退出并关闭空闲下载连接。
	r.download.Wait()
	r.panelClient.CloseIdleConnections()
	return nil
}

// refresh 下载并验证新库，保存后切换当前查询使用的库。
func (r *Resolver) refresh(ctx context.Context, dbPath, downloadURL, githubProxy string) error {
	// 1. 使用环境变量设定的地址和 GitHub 代理下载数据库。
	client := &http.Client{Timeout: 30 * time.Second}
	raw, err := downloadDB(ctx, client, downloadURL, githubProxy, 0)
	if err != nil {
		return err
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
	r.fallbackReader.Store(reader)
	return nil
}

// refreshPanelDB 下载并校验面板库，当前任务仍有效时保存并切换查询库。
func (r *Resolver) refreshPanelDB(ctx context.Context, downloadURL string) {
	defer r.download.Done()

	// 1. 下载、校验并写入临时文件。
	var reader *maxminddb.Reader
	var temp, dbPath string
	var raw []byte
	var err error
	if IsPanelDBURLValid(downloadURL) {
		raw, err = downloadDB(ctx, r.panelClient, downloadURL, "", maxPanelDBBytes)
	} else {
		err = errors.New("invalid GeoIP database URL")
	}
	if err == nil && ctx.Err() == nil {
		reader, err = openPanelDB(raw)
		if err == nil && ctx.Err() == nil {
			for _, dbPath = range r.panelCachePaths {
				if temp, err = writeTempDB(dbPath, raw); err == nil {
					defer os.Remove(temp)
					break
				}
			}
		}
	}

	// 2. 只提交尚未被取消的任务；失败时保留当前查询库。
	r.panelMu.Lock()
	defer r.panelMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	r.panelCancel()
	r.panelCancel = nil
	if err == nil {
		err = os.Rename(temp, dbPath)
	}
	if err != nil {
		r.panelStatus = pb.GeoIPDBStatus_GEO_IP_DB_STATUS_FAILED
		return
	}
	r.panelReader.Store(reader)
	r.panelStatus = pb.GeoIPDBStatus_GEO_IP_DB_STATUS_APPLIED
}

// panelDBCachePaths 返回各个与本地库分开的面板缓存路径。
func panelDBCachePaths(dbPath string) []string {
	// 1. 优先使用本地配置目录，再使用当前目录。
	var cachePaths []string
	localPath, _ := filepath.Abs(dbPath)
	localInfo, _ := os.Stat(localPath)
	fallbackInfo, _ := os.Stat(fallbackDBPath)
	for _, dir := range []string{filepath.Dir(dbPath), "."} {
		for _, name := range []string{panelDBPath, "geoip-panel-cache.mmdb"} {
			path, err := filepath.Abs(filepath.Join(dir, name))
			if err != nil || path == localPath {
				continue
			}
			cacheInfo, _ := os.Stat(path)
			if cacheInfo != nil && ((localInfo != nil && os.SameFile(cacheInfo, localInfo)) ||
				(fallbackInfo != nil && os.SameFile(cacheInfo, fallbackInfo))) {
				continue
			}
			if !slices.Contains(cachePaths, path) {
				cachePaths = append(cachePaths, path)
			}
			break
		}
	}
	return cachePaths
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
