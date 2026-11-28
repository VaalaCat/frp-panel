package dao

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"google.golang.org/protobuf/proto"
	"gorm.io/datatypes"
)

type overviewTrafficKey struct {
	name, protocol string
}

// GetOverviewTraffic 校验日期，汇总账户流量并匹配榜单服务。
func (q *frpTrafficQuery) GetOverviewTraffic(user models.UserInfo, startDay, endDay string) (*pb.GetOverviewTrafficResponse, error) {
	// 1. 校验账户和闭区间。
	if user == nil || !user.Valid() {
		return nil, fmt.Errorf("invalid platform user")
	}
	start, startErr := time.Parse(time.DateOnly, startDay)
	end, endErr := time.Parse(time.DateOnly, endDay)
	if startErr != nil || endErr != nil || end.Before(start) || !end.Before(start.AddDate(0, 0, 30)) {
		return nil, fmt.Errorf("invalid date range, expected YYYY-MM-DD and at most 30 inclusive days")
	}

	// 2. 在日志库按进程去重，再合并同日同名同协议的流量。
	db := q.ctx.GetApp().GetDBManager().GetLogDB().WithContext(requestDBContext(q.ctx))
	processSamples := db.Model(&models.FRPTraffic{}).
		Where("tenant_id = ? AND owner_user_id = ? AND day BETWEEN ? AND ?", user.GetTenantID(), user.GetUserID(), startDay, endDay).
		Select("day, proxy_name, proxy_type, MAX(traffic_in) AS bytes_in, MAX(traffic_out) AS bytes_out").
		Group("day, process_id, proxy_name, proxy_type")
	rows, err := db.Table("(?) AS process_samples", processSamples).
		Select("day, proxy_name, proxy_type, SUM(bytes_in), SUM(bytes_out)").
		Group("day, proxy_name, proxy_type").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// 3. 逐行累加日期协议桶和整个时段的服务用量。
	buckets := make(map[overviewTrafficKey]*pb.OverviewTrafficBucket)
	services := make(map[overviewTrafficKey]*pb.OverviewTopService)
	for rows.Next() {
		var day, name, protocol string
		var trafficIn, trafficOut int64
		if err := rows.Scan(&day, &name, &protocol, &trafficIn, &trafficOut); err != nil {
			return nil, err
		}
		bucketKey := overviewTrafficKey{day, protocol}
		bucket := buckets[bucketKey]
		if bucket == nil {
			bucket = &pb.OverviewTrafficBucket{Day: day, ProxyType: protocol}
			buckets[bucketKey] = bucket
		}
		bucket.TrafficIn += trafficIn
		bucket.TrafficOut += trafficOut

		if trafficIn == 0 && trafficOut == 0 {
			continue
		}
		serviceKey := overviewTrafficKey{name, protocol}
		service := services[serviceKey]
		if service == nil {
			service = &pb.OverviewTopService{ProxyName: name, ProxyType: protocol}
			services[serviceKey] = service
		}
		service.TrafficIn += trafficIn
		service.TrafficOut += trafficOut
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 4. 排序并批量匹配榜单前五项。
	response := &pb.GetOverviewTrafficResponse{StartDay: startDay, EndDay: endDay}
	for _, bucket := range buckets {
		response.Buckets = append(response.Buckets, bucket)
	}
	slices.SortFunc(response.Buckets, func(a, b *pb.OverviewTrafficBucket) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.ProxyType, b.ProxyType))
	})
	for _, service := range services {
		response.TopServices = append(response.TopServices, service)
	}
	slices.SortFunc(response.TopServices, func(a, b *pb.OverviewTopService) int {
		totalA := uint64(a.TrafficIn) + uint64(a.TrafficOut)
		totalB := uint64(b.TrafficIn) + uint64(b.TrafficOut)
		return cmp.Or(cmp.Compare(totalB, totalA), cmp.Compare(a.ProxyName, b.ProxyName), cmp.Compare(a.ProxyType, b.ProxyType))
	})
	response.TopServices = response.TopServices[:min(5, len(response.TopServices))]
	if len(response.TopServices) > 0 {
		q.linkOverviewTopServices(user, response.TopServices)
	}
	return response, nil
}

// linkOverviewTopServices 批量查找榜单名称并填入唯一匹配的服务 ID。
func (q *frpTrafficQuery) linkOverviewTopServices(user models.UserInfo, services []*pb.OverviewTopService) {
	// 1. 收集完整上报名及每个点号后的候选代理名。
	names := make([]string, 0, len(services))
	for _, service := range services {
		name := service.ProxyName
		names = append(names, name)
		for _, suffix, found := strings.Cut(name, "."); found; _, suffix, found = strings.Cut(suffix, ".") {
			names = append(names, suffix)
		}
	}

	// 2. 在核心库批量读取当前账户的结构化服务。
	var candidates []struct {
		ID           string
		Name         string
		ProxyType    string
		CommonConfig datatypes.JSONType[v1.ClientCommonConfig]
	}
	if err := q.db().WithContext(requestDBContext(q.ctx)).Model(&models.FRPClientProxy{}).
		Joins("JOIN frp_clients ON frp_clients.frp_client_id = frp_client_proxies.frp_client_id AND frp_clients.tenant_id = frp_client_proxies.tenant_id").
		Where("frp_clients.tenant_id = ? AND frp_clients.owner_user_id = ?", user.GetTenantID(), user.GetUserID()).
		Scopes(structuredFRPServices).Where("frp_client_proxies.name IN ?", names).
		Select("frp_client_proxies.frp_client_proxy_id AS id, frp_client_proxies.name, frp_client_proxies.proxy_type, frp_clients.common_config").
		Scan(&candidates).Error; err != nil {
		return
	}

	// 3. 按历史流量的 FRP user 前缀规则匹配名称和协议。
	matches := make(map[overviewTrafficKey]string, len(candidates))
	for _, candidate := range candidates {
		name := candidate.Name
		if prefix := candidate.CommonConfig.Data().User; prefix != "" {
			name = prefix + "." + name
		}
		key := overviewTrafficKey{name, candidate.ProxyType}
		id := candidate.ID
		if _, exists := matches[key]; exists {
			id = ""
		}
		matches[key] = id
	}
	for _, service := range services {
		if id := matches[overviewTrafficKey{service.ProxyName, service.ProxyType}]; id != "" {
			service.FrpClientProxyId = proto.String(id)
		}
	}
}
