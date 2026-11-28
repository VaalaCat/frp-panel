package wg

import (
	"encoding/json"
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
)

// ListRouteEvents 返回某 network 最近的路由翻动事件（倒序）。
func ListRouteEvents(ctx *app.Context, req *pb.ListRouteEventsRequest) (*pb.ListRouteEventsResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	networkID := uint(req.GetNetworkId())
	if networkID == 0 {
		return nil, errors.New("invalid network id")
	}

	q := dao.NewQuery(ctx)
	// dao.ListRouteEvents 本身不做 user/tenant 归属过滤，这里显式校验 network 归属（照 GetNetwork 的做法）。
	if _, err := q.GetNetworkByID(userInfo, networkID); err != nil {
		return nil, err
	}

	evs, err := q.ListRouteEvents(networkID, int(req.GetLimit()))
	if err != nil {
		return nil, err
	}
	involvedIDs := routeEventWireGuardIDs(evs)
	displayNameIDs := make([]uint, 0, len(involvedIDs))
	for id := range involvedIDs {
		displayNameIDs = append(displayNameIDs, uint(id))
	}
	// behavior change: history labels resolve current persisted display_name without loading keys or associations.
	displayNames, err := q.GetWireGuardDisplayNamesByIDs(userInfo, networkID, displayNameIDs)
	if err != nil {
		return nil, err
	}

	return &pb.ListRouteEventsResponse{
		Status:                &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"},
		Events:                lo.Map(evs, func(e *models.WGRouteEvent, _ int) *pb.RouteEvent { return routeEventToPB(e) }),
		WireguardDisplayNames: displayNames,
	}, nil
}

func routeEventWireGuardIDs(events []*models.WGRouteEvent) map[uint32]bool {
	ids := make(map[uint32]bool)
	for _, event := range events {
		if event == nil {
			continue
		}
		summary := event.ChangeSummary.Data()
		for _, edge := range summary.Added {
			addRouteEventEdgeIDs(ids, edge)
		}
		for _, edge := range summary.Removed {
			addRouteEventEdgeIDs(ids, edge)
		}
	}
	return ids
}

func addRouteEventEdgeIDs(ids map[uint32]bool, edge models.EdgeRef) {
	if edge.From != 0 {
		ids[edge.From] = true
	}
	if edge.To != 0 {
		ids[edge.To] = true
	}
}

func routeEventToPB(ev *models.WGRouteEvent) *pb.RouteEvent {
	if ev == nil {
		return nil
	}
	sum, _ := json.Marshal(ev.ChangeSummary.Data())
	return &pb.RouteEvent{
		Id:                lo.ToPtr(uint32(ev.ID)),
		CreatedAtUnix:     lo.ToPtr(ev.CreatedAt.Unix()),
		PlanHash:          lo.ToPtr(ev.PlanHash),
		ChangeSummaryJson: lo.ToPtr(string(sum)),
	}
}
