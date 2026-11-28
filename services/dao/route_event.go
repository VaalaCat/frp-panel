package dao

import (
	"github.com/VaalaCat/frp-panel/models"
	"gorm.io/gorm"
)

// maxRouteEventsPerNetwork 单个 network 下最多保留的路由翻动事件条数（超出的旧记录会被清理）。
const maxRouteEventsPerNetwork = 500

type RouteEventQuery interface {
	// CreateRouteEvent 写入一条路由翻动事件，并按 network 清理超出保留上限的旧记录。
	CreateRouteEvent(ev *models.WGRouteEvent) error
	// ListRouteEvents 按时间倒序（最新在前）返回某 network 的路由翻动事件，limit 超出 [1,200] 时使用 50。
	ListRouteEvents(networkID uint, limit int) ([]*models.WGRouteEvent, error)
}

type routeEventQuery struct{ *queryImpl }

func newRouteEventQuery(base *queryImpl) RouteEventQuery { return &routeEventQuery{base} }

// CreateRouteEvent 在统计库写入事件并清理该网络的旧事件。
func (q *routeEventQuery) CreateRouteEvent(ev *models.WGRouteEvent) error {
	db := q.ctx.GetApp().GetDBManager().GetLogDB().WithContext(requestDBContext(q.ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 插入路由变更事件。
		if err := tx.Create(ev).Error; err != nil {
			return err
		}

		// 2. 通过派生表删除本网络最新 500 条之外的旧事件。
		return tx.Exec(`DELETE FROM wg_route_events WHERE network_id = ? AND id NOT IN (
			SELECT id FROM (
				SELECT id FROM wg_route_events WHERE network_id = ? ORDER BY id DESC LIMIT ?
			) AS keep_latest
		)`, ev.NetworkID, ev.NetworkID, maxRouteEventsPerNetwork).Error
	})
}

// ListRouteEvents 读取统计库中指定网络的最近路由事件。
func (q *routeEventQuery) ListRouteEvents(networkID uint, limit int) ([]*models.WGRouteEvent, error) {
	// 1. 确定读取条数。
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	// 2. 按事件 ID 倒序读取统计库。
	db := q.ctx.GetApp().GetDBManager().GetLogDB().WithContext(requestDBContext(q.ctx))
	var evs []*models.WGRouteEvent
	err := db.Where("network_id = ?", networkID).Order("id DESC").Limit(limit).Find(&evs).Error
	return evs, err
}
