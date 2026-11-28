package dao

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FRPTrafficQuery 读取单网关历史和账户时段流量。
type FRPTrafficQuery interface {
	// GetFRPTraffic 读取单网关的历史流量。
	GetFRPTraffic(models.UserInfo, *pb.GetFRPTrafficRequest, []string) ([]*pb.FRPTrafficSample, error)
	// GetOverviewTraffic 汇总指定日期范围内的账户流量。
	GetOverviewTraffic(user models.UserInfo, startDay, endDay string) (*pb.GetOverviewTrafficResponse, error)
}
type FRPTrafficMutation interface {
	SaveFRPTraffic(*models.FRPServer, *pb.ReportFRPTrafficRequest) error
}
type frpTrafficQuery struct{ *queryImpl }
type frpTrafficMutation struct{ *mutationImpl }

// SaveFRPTraffic 校验流量批次，并在统计库累计样本。
func (m *frpTrafficMutation) SaveFRPTraffic(server *models.FRPServer, req *pb.ReportFRPTrafficRequest) error {
	// 1. 校验批次和每日流量样本。
	if _, err := uuid.Parse(req.GetProcessId()); err != nil || req.GetSequence() == 0 {
		return fmt.Errorf("invalid traffic process id")
	}
	if len(req.GetSamples()) > 1000 {
		return fmt.Errorf("traffic report exceeds 1000 samples")
	}
	rows := make([]models.FRPTraffic, 0, len(req.GetSamples()))
	now := time.Now().UTC()
	for _, sample := range req.GetSamples() {
		day, err := time.Parse(time.DateOnly, sample.GetDay())
		if err != nil || day.Before(now.AddDate(0, 0, -8)) || day.After(now.AddDate(0, 0, 1)) || sample.GetTrafficIn() < 0 || sample.GetTrafficOut() < 0 || sample.GetProxyName() == "" || utf8.RuneCountInString(sample.GetProxyName()) > 255 {
			return fmt.Errorf("invalid traffic sample")
		}
		switch sample.GetProxyType() {
		case "tcp", "udp", "tcpmux", "http", "https", "stcp", "xtcp", "sudp":
		default:
			return fmt.Errorf("invalid traffic proxy type")
		}
		rows = append(rows, models.FRPTraffic{
			FRPServerID: server.FRPServerID, ProcessID: req.GetProcessId(), TenantID: server.TenantID, OwnerUserID: server.OwnerUserID,
			ProxyName: sample.GetProxyName(), ProxyType: sample.GetProxyType(), Day: sample.GetDay(), Sequence: req.GetSequence(),
			TrafficIn: sample.GetTrafficIn(), TrafficOut: sample.GetTrafficOut(), LastTrafficIn: sample.GetTrafficIn(), LastTrafficOut: sample.GetTrafficOut(),
		})
	}
	if len(rows) == 0 {
		return nil
	}
	// 2. 在统计库事务内按序号累计流量。
	return m.ctx.GetApp().GetDBManager().GetLogDB().WithContext(requestDBContext(m.ctx)).Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			previous := &models.FRPTraffic{}
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("frp_server_id = ? AND process_id = ? AND proxy_name = ? AND proxy_type = ? AND day = ?", row.FRPServerID, row.ProcessID, row.ProxyName, row.ProxyType, row.Day).Take(previous).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil && req.GetSequence() <= previous.Sequence {
				continue
			}
			// 序号去重后累加差值；采集器归零时把新计数作为该段增量。
			if err == nil {
				if row.TrafficIn >= previous.LastTrafficIn {
					row.TrafficIn -= previous.LastTrafficIn
				}
				if row.TrafficOut >= previous.LastTrafficOut {
					row.TrafficOut -= previous.LastTrafficOut
				}
				row.TrafficIn += previous.TrafficIn
				row.TrafficOut += previous.TrafficOut
			}
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// GetFRPTraffic 核对网关归属，并读取按日和代理汇总的流量。
func (q *frpTrafficQuery) GetFRPTraffic(user models.UserInfo, req *pb.GetFRPTrafficRequest, names []string) ([]*pb.FRPTrafficSample, error) {
	// 1. 在核心库校验网关归属。
	if _, err := newFRPServerQuery(q.queryImpl).GetFRPServer(user, req.GetFrpServerId()); err != nil {
		return nil, err
	}
	// 2. 解析日期与分页。
	start, end := req.GetStartDay(), req.GetEndDay()
	if end == "" {
		end = time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	}
	if start == "" {
		start = time.Now().AddDate(0, 0, -30).Format(time.DateOnly)
	}
	from, err := time.Parse(time.DateOnly, start)
	if err != nil {
		return nil, fmt.Errorf("invalid start_day")
	}
	to, err := time.Parse(time.DateOnly, end)
	if err != nil || to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		return nil, fmt.Errorf("invalid date range, maximum 366 days")
	}
	page, size := req.GetPage(), req.GetPageSize()
	if page < 0 || size < 0 || size > 1000 {
		return nil, fmt.Errorf("invalid traffic pagination")
	}
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = 100
	}
	// 3. 在统计库按日期、代理名和协议聚合。
	db := q.ctx.GetApp().GetDBManager().GetLogDB().WithContext(requestDBContext(q.ctx)).Model(&models.FRPTraffic{}).Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ? AND day >= ? AND day <= ?", user.GetTenantID(), user.GetUserID(), req.GetFrpServerId(), start, end)
	if names != nil {
		db = db.Where("proxy_name IN ?", names)
	}
	if req.GetProxyName() != "" {
		db = db.Where("proxy_name = ?", req.GetProxyName())
	}
	var samples []*pb.FRPTrafficSample
	err = db.Select("proxy_name, proxy_type, day, SUM(traffic_in) AS traffic_in, SUM(traffic_out) AS traffic_out").Group("day, proxy_name, proxy_type").Order("day DESC, proxy_name ASC, proxy_type ASC").Offset((int(page) - 1) * int(size)).Limit(int(size)).Scan(&samples).Error
	return samples, err
}
