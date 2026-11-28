package shared

import (
	"bytes"
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	masterwg "github.com/VaalaCat/frp-panel/biz/master/wg"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/wg"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMasterRejectsV1DatabaseBeforeWriting(t *testing.T) {
	for _, journal := range []string{"DELETE", "WAL"} {
		t.Run(journal, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "old master.db")
			source, err := sql.Open(sqlite.DriverName, path)
			require.NoError(t, err)
			t.Cleanup(func() { _ = source.Close() })
			_, err = source.Exec("PRAGMA journal_mode=" + journal)
			require.NoError(t, err)
			// agents 模拟先前的启动已部分迁移。WAL 用例保持源连接，表结构尚未写回主文件。
			_, err = source.Exec("CREATE TABLE clients(client_id TEXT); CREATE TABLE servers(server_id TEXT); CREATE TABLE proxy_config(id INTEGER); CREATE TABLE agents(id INTEGER)")
			require.NoError(t, err)
			before, err := os.ReadFile(path)
			require.NoError(t, err)
			targetPath := path
			if journal == "WAL" && runtime.GOOS != "windows" {
				targetPath = filepath.Join(dir, "linked master.db")
				require.NoError(t, os.Symlink(path, targetPath))
			}
			uri := url.URL{Path: filepath.ToSlash(targetPath)}
			target := conf.DatabaseTarget{Type: defs.DBTypeSQLite3, DSN: "file:" + uri.EscapedPath() + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&password=private"}
			_, _, err = openDatabase("core", target, logger.Discard)
			var legacy *v1DatabaseError
			require.ErrorAs(t, err, &legacy)
			require.NotContains(t, err.Error(), "password")
			require.NotContains(t, err.Error(), "private")
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			require.True(t, bytes.Equal(before, after), "v1 database file changed")
			if journal == "DELETE" {
				require.NoFileExists(t, path+"-wal")
				require.NoFileExists(t, path+"-shm")
			}
		})
	}
}

func TestMasterUpgradeArchivesObservations(t *testing.T) {
	// 1. 写入单库版本的核心资源和观测历史。
	dir := t.TempDir()
	corePath := filepath.Join(dir, "master.db")
	logPath := filepath.Join(dir, "master-log.db")
	dsn := corePath + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	legacy := newFreshInstallMaster(t, dsn)
	resources := createFreshInstallResources(t, legacy)
	ctx := app.NewContext(context.Background(), legacy.instance)
	owner, err := dao.NewQuery(ctx).GetUserByUserName("admin")
	require.NoError(t, err)
	server, err := dao.NewQuery(ctx).GetFRPServer(owner, resources.frpServerID)
	require.NoError(t, err)
	now := time.Now().UTC()
	oldDay := now.AddDate(0, 0, -90).Format(time.DateOnly)
	today := now.Format(time.DateOnly)
	processID := uuid.NewString()
	archivedTraffic := []models.FRPTraffic{
		{FRPServerID: server.FRPServerID, ProcessID: processID, ProxyName: "web", ProxyType: "tcp", Day: oldDay, TenantID: server.TenantID, OwnerUserID: server.OwnerUserID, Sequence: 12, TrafficIn: 100, TrafficOut: 200, LastTrafficIn: 80, LastTrafficOut: 180},
		{FRPServerID: server.FRPServerID, ProcessID: processID, ProxyName: "web", ProxyType: "tcp", Day: today, TenantID: server.TenantID, OwnerUserID: server.OwnerUserID, Sequence: 17, TrafficIn: 300, TrafficOut: 400, LastTrafficIn: 280, LastTrafficOut: 380},
	}
	archivedEvent := models.WGRouteEvent{NetworkID: 1, PlanHash: "old"}
	archivedEvent.ID = 42
	core := legacy.dbManager.GetDefaultDB()
	require.NoError(t, core.AutoMigrate(&models.FRPTraffic{}, &models.WGRouteEvent{}))
	require.NoError(t, core.Create(&archivedTraffic).Error)
	require.NoError(t, core.Create(&archivedEvent).Error)
	enforced, err := legacy.instance.GetEnforcer().AddPolicy("split-test", "/test", "GET", "split")
	require.NoError(t, err)
	require.True(t, enforced)
	require.NoError(t, legacy.Close())
	if err := os.Remove(logPath); err != nil {
		require.ErrorIs(t, err, os.ErrNotExist)
	}
	require.NoFileExists(t, logPath)

	// 2. 打开原核心文件，查询包含两条旧流量的时间窗。
	upgraded := newFreshInstallMaster(t, dsn)
	ctx = app.NewContext(context.Background(), upgraded.instance)
	query := dao.NewQuery(ctx)
	historyRequest := &pb.GetFRPTrafficRequest{FrpServerId: server.FRPServerID, StartDay: oldDay, EndDay: today}
	traffic, err := query.GetFRPTraffic(owner, historyRequest, nil)
	require.NoError(t, err)
	require.Empty(t, traffic, "archived traffic must be absent from history")
	events, err := query.ListRouteEvents(archivedEvent.NetworkID, 10)
	require.NoError(t, err)
	require.Empty(t, events, "archived route events must be absent from history")
	require.FileExists(t, corePath)
	require.FileExists(t, logPath)

	// 3. 在相同网关、进程和代理上写入新的累计样本与路由事件。
	require.NoError(t, dao.NewMutation(ctx).SaveFRPTraffic(server, &pb.ReportFRPTrafficRequest{
		ProcessId: processID, Sequence: 18,
		Samples: []*pb.FRPTrafficSample{{ProxyName: "web", ProxyType: "tcp", Day: today, TrafficIn: 310, TrafficOut: 420}},
	}))
	require.NoError(t, query.CreateRouteEvent(&models.WGRouteEvent{NetworkID: archivedEvent.NetworkID, PlanHash: "new"}))
	require.NoError(t, upgraded.Close())

	// 4. 重启两次，验证归档原样保留，新观测和核心资源仍可读取。
	for restart := 0; restart < 2; restart++ {
		master := newFreshInstallMaster(t, dsn)
		verifyFreshInstallResources(t, master, resources)
		require.NotNil(t, master.permission)
		core := master.dbManager.GetDefaultDB()
		require.True(t, core.Migrator().HasTable("casbin_rule"))
		allowed, err := master.instance.GetEnforcer().Enforce("split-test", "/test", "GET", "split")
		require.NoError(t, err)
		require.True(t, allowed)

		query := dao.NewQuery(app.NewContext(context.Background(), master.instance))
		traffic, err := query.GetFRPTraffic(owner, historyRequest, nil)
		require.NoError(t, err)
		require.Len(t, traffic, 1)
		require.Equal(t, today, traffic[0].Day)
		require.EqualValues(t, 310, traffic[0].TrafficIn)
		require.EqualValues(t, 420, traffic[0].TrafficOut)
		events, err := query.ListRouteEvents(archivedEvent.NetworkID, 10)
		require.NoError(t, err)
		require.Len(t, events, 1)
		require.Equal(t, "new", events[0].PlanHash)

		var originalTraffic []models.FRPTraffic
		require.NoError(t, core.Order("day ASC").Find(&originalTraffic).Error)
		require.Len(t, originalTraffic, 2)
		for index, row := range originalTraffic {
			row.UpdatedAt = time.Time{}
			want := archivedTraffic[index]
			want.UpdatedAt = time.Time{}
			require.Equal(t, want, row)
		}
		var originalEvents []models.WGRouteEvent
		require.NoError(t, core.Find(&originalEvents).Error)
		require.Len(t, originalEvents, 1)
		require.Equal(t, archivedEvent.ID, originalEvents[0].ID)
		require.Equal(t, archivedEvent.PlanHash, originalEvents[0].PlanHash)
		require.NoError(t, master.Close())
	}
}

func TestSplitStartupFailure(t *testing.T) {
	const secret = "private-database-credential"
	for _, test := range []struct {
		name, dbType, stage string
		dsn                 func(*testing.T, string) string
	}{
		{"打不开 SQLite 文件", defs.DBTypeSQLite3, "open", func(t *testing.T, dir string) string {
			path := filepath.Join(dir, secret)
			require.NoError(t, os.Mkdir(path, 0700))
			return path
		}},
		{"PostgreSQL DSN 无效", defs.DBTypePostgres, "open", func(t *testing.T, dir string) string {
			return "postgres://user:" + secret + "@127.0.0.1:invalid/master_log"
		}},
		{"统计表迁移失败", defs.DBTypeSQLite3, "migrate", func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "master-log.db")
			db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
			require.NoError(t, err)
			require.NoError(t, db.Exec("CREATE VIEW frp_traffic AS SELECT 1").Error)
			pool, err := db.DB()
			require.NoError(t, err)
			require.NoError(t, pool.Close())
			return path
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			// 1. 用不可打开或不可迁移的统计库执行 Fx 构造。
			dir := t.TempDir()
			corePath := filepath.Join(dir, "master.db")
			var cfg conf.Config
			cfg.DB.Type = defs.DBTypeSQLite3
			cfg.DB.DSN = corePath + "?_pragma=journal_mode(WAL)"
			cfg.DB.LogDBType, cfg.DB.LogDBDSN = test.dbType, test.dsn(t, dir)

			instance := app.NewApp()
			instance.SetConfig(cfg)
			routeCache := &routeEventRegistrationCounter{RouteStateCache: wg.NewRouteStateCache()}
			instance.SetRouteStateCache(routeCache)
			var manager app.DBManager
			container := fx.New(fx.NopLogger, fx.Supply(fx.Annotate(instance, fx.As(new(app.Application)))),
				fx.Provide(NewContext, NewDBManager), fx.Populate(&manager))

			// 2. 验证错误、回调注册状态和已打开的文件连接。
			require.ErrorContains(t, container.Err(), "logdb ("+test.dbType+"): "+test.stage)
			require.NotContains(t, container.Err().Error(), secret)
			require.Zero(t, routeCache.registrations)
			require.Nil(t, instance.GetDBManager())
			require.FileExists(t, corePath)
			if runtime.GOOS == "linux" {
				entries, err := os.ReadDir("/proc/self/fd")
				require.NoError(t, err)
				databaseDir, err := filepath.EvalSymlinks(dir)
				require.NoError(t, err)
				for _, entry := range entries {
					path, _ := os.Readlink(filepath.Join("/proc/self/fd", entry.Name()))
					require.False(t, strings.HasPrefix(path, databaseDir+string(os.PathSeparator)), "database file remains open: %s", path)
				}
			}
		})
	}
}

type routeEventRegistrationCounter struct {
	app.RouteStateCache
	registrations int
}

func (c *routeEventRegistrationCounter) OnChange(callback func(any)) {
	c.registrations++
	c.RouteStateCache.OnChange(callback)
}

func TestSplitDatabaseLifecycle(t *testing.T) {
	// 1. 启动 Master 夹具并检查两个连接池。
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "master.db"))
	logDB := master.dbManager.GetLogDB()
	require.NotNil(t, logDB)
	corePool, err := master.dbManager.GetDefaultDB().DB()
	require.NoError(t, err)
	logPool, err := logDB.DB()
	require.NoError(t, err)
	require.NotSame(t, corePool, logPool)
	require.Equal(t, 1, corePool.Stats().MaxOpenConnections)
	require.Equal(t, 1, logPool.Stats().MaxOpenConnections)
	require.NoError(t, corePool.Ping())
	require.NoError(t, logPool.Ping())

	// 2. 停止 Fx 后确认两个连接池都已关闭。
	require.NoError(t, master.Close())
	require.ErrorContains(t, corePool.Ping(), "database is closed")
	require.ErrorContains(t, logPool.Ping(), "database is closed")
}

func TestRouteEventFailureStillNotifies(t *testing.T) {
	// 1. 关闭统计连接，保留核心连接和通知订阅。
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "master.db"))
	logDB := master.dbManager.GetLogDB()
	require.NotNil(t, logDB)
	pool, err := logDB.DB()
	require.NoError(t, err)
	require.NoError(t, pool.Close())
	notifications := make(chan uint, 1)
	previousNotifier := masterwg.DefaultNotifier
	notifier := masterwg.NewNetworkChangeNotifier(time.Millisecond)
	const networkID uint = 42
	notifier.SetSendFn(func(id uint) { notifications <- id })
	masterwg.DefaultNotifier = notifier
	t.Cleanup(func() { masterwg.DefaultNotifier = previousNotifier })

	// 2. 触发路由变更并等待通知。
	master.instance.GetRouteStateCache().EmitChange(&wg.RouteChange{NetworkID: networkID, PlanHash: "new"})
	select {
	case id := <-notifications:
		require.Equal(t, networkID, id)
	case <-time.After(time.Second):
		t.Fatal("missing route change notification after logdb failure")
	}
}
