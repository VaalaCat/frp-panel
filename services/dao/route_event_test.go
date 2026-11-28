package dao

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// newTestQuery 构造一个背靠内存 sqlite 的 routeEventQuery，供 dao 层测试使用。
// dao 包目前没有现成的测试基建，这里直接开一个内存库并只 AutoMigrate 本次涉及的表。
func newTestQuery(t *testing.T) *routeEventQuery {
	t.Helper()

	memDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite memory db failed: %v", err)
	}
	if err := memDB.AutoMigrate(&models.WGRouteEvent{}); err != nil {
		t.Fatalf("automigrate WGRouteEvent failed: %v", err)
	}

	pool, err := memDB.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })

	core, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	corePool, err := core.DB()
	require.NoError(t, err)
	corePool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, corePool.Close()) })

	dbManager := models.NewDBManager(defs.DBTypeSQLite3)
	dbManager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, core)
	dbManager.SetDB(defs.DBTypeSQLite3, defs.DBRoleLogDB, memDB)

	appInstance := app.NewApp()
	appInstance.SetDBManager(dbManager)

	ctx := app.NewContext(context.Background(), appInstance)
	return &routeEventQuery{&queryImpl{ctx: ctx}}
}

func TestRouteEvent_CreateAndList(t *testing.T) {
	q := newTestQuery(t)

	for i := 0; i < 3; i++ {
		if err := q.CreateRouteEvent(&models.WGRouteEvent{NetworkID: 1, PlanHash: "h"}); err != nil {
			t.Fatal(err)
		}
	}
	evs, err := q.ListRouteEvents(1, 10)
	if err != nil || len(evs) != 3 {
		t.Fatalf("want 3 events, got %d err=%v", len(evs), err)
	}
	// 倒序：最新在前
	if evs[0].ID < evs[2].ID {
		t.Fatalf("must be newest first")
	}
}

func TestRouteEvent_ListLimit(t *testing.T) {
	q := newTestQuery(t)
	for i := 0; i < 5; i++ {
		if err := q.CreateRouteEvent(&models.WGRouteEvent{NetworkID: 1, PlanHash: "h"}); err != nil {
			t.Fatal(err)
		}
	}
	evs, err := q.ListRouteEvents(1, 2)
	if err != nil || len(evs) != 2 {
		t.Fatalf("limit not applied, got %d err=%v", len(evs), err)
	}
}

func TestSplitRouteEvents(t *testing.T) {
	// 1. 跨两个网络写入事件，只让其中一个网络超出保留上限。
	q := newTestQuery(t)
	other := &models.WGRouteEvent{NetworkID: 2, PlanHash: "other"}
	require.NoError(t, q.CreateRouteEvent(other))
	ids := make([]uint, 0, 510)
	for index := 0; index < 510; index++ {
		event := &models.WGRouteEvent{NetworkID: 1, PlanHash: "h"}
		require.NoError(t, q.CreateRouteEvent(event))
		ids = append(ids, event.ID)
	}

	// 2. 核对统计库窗口、倒序列表和另一网络的事件。
	var retained []uint
	logDB := q.ctx.GetApp().GetDBManager().GetLogDB()
	require.NoError(t, logDB.Model(&models.WGRouteEvent{}).Where("network_id = ?", 1).Order("id").Pluck("id", &retained).Error)
	require.Equal(t, ids[10:], retained)
	events, err := q.ListRouteEvents(1, 200)
	require.NoError(t, err)
	require.Len(t, events, 200)
	require.Equal(t, ids[509], events[0].ID)
	events, err = q.ListRouteEvents(2, 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, other.ID, events[0].ID)
}
