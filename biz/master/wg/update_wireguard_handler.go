package wg

import (
	"errors"
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/samber/lo"
)

func UpdateWireGuard(ctx *app.Context, req *pb.UpdateWireGuardRequest) (*pb.UpdateWireGuardResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	cfg := req.GetWireguardConfig()
	if cfg == nil || cfg.GetId() == 0 {
		return nil, errors.New("invalid wireguard config")
	}

	q := dao.NewQuery(ctx)

	// external 成员的更新走独立白名单分支(spec §11):不要求 agent_id/private_key 非空
	// (用户提交公钥模式下 private_key 本就是空),且只允许改动展示态字段。分发前必须先加载
	// 现有行才知道 MemberKind,所以放在下面完整字段校验之前。
	existing, err := q.GetWireGuardByID(userInfo, uint(cfg.GetId()))
	if err != nil {
		return nil, err
	}
	if existing.MemberKind == defs.WGMemberExternal {
		return updateExternalDevice(ctx, userInfo, existing, cfg)
	}

	// 用 existing.MemberKind(DB 权威,此刻已确定是 managed)校验,不用 cfg.GetMemberKind()——
	// 见本 task 顶部"关键设计决策"。
	if err := validateMemberAgentID(existing.MemberKind, cfg.GetAgentId()); err != nil {
		return nil, err
	}
	if len(cfg.GetInterfaceName()) == 0 || len(cfg.GetPrivateKey()) == 0 || len(cfg.GetLocalAddress()) == 0 {
		return nil, errors.New("invalid wireguard config")
	}
	displayName, err := normalizeWireGuardDisplayName(existing.MemberKind, cfg.GetAgentId(), cfg.GetDisplayName())
	if err != nil {
		return nil, err
	}

	// IDOR 加固:managed 成员 update 把 agent_id 改到别人名下必须被拒,否则能把成员归属
	// "过户"给受害者,间接把 WG 配置推给对方。用 existing.MemberKind(DB 权威,上面已确定不是
	// external)判断,不用 cfg.GetMemberKind()——与本函数上方 validateMemberAgentID 的调用同款语义。
	if existing.MemberKind != defs.WGMemberExternal {
		if _, err := q.GetAgent(userInfo, cfg.GetAgentId()); err != nil {
			return nil, fmt.Errorf("invalid agent id %q: %w", cfg.GetAgentId(), err)
		}
	}

	for _, endpoint := range cfg.GetAdvertisedEndpoints() {
		if endpoint.GetId() == 0 {
			continue
		}
		existingEndpoint, err := q.GetEndpointByID(userInfo, uint(endpoint.GetId()))
		if err != nil {
			return nil, err
		}
		if existingEndpoint.AgentID != cfg.GetAgentId() {
			return nil, errors.New("endpoint agent mismatch")
		}
	}

	if _, err := q.GetNetworkByID(userInfo, uint(cfg.GetNetworkId())); err != nil {
		return nil, err
	}

	m := dao.NewMutation(ctx)

	model := &models.WireGuard{}
	model.FromPB(cfg)
	model.UserId = uint32(userInfo.GetUserID())
	model.TenantId = uint32(userInfo.GetTenantID())
	model.DisplayName = displayName

	// managed 编辑表单不提交 external 语义字段；整条 Save 覆盖下必须从 existing 回填，
	// 否则 MemberKind 等会被静默清空 (审查发现的数据完整性加固)
	model.MemberKind = existing.MemberKind
	model.PublicKey = existing.PublicKey
	model.AccessPointWGID = existing.AccessPointWGID
	model.ConfGeneratedAt = existing.ConfGeneratedAt

	if routes := cfg.GetAdvertisedRoutes(); len(routes) > 0 {
		network, err := q.GetNetworkByID(userInfo, model.NetworkID)
		if err != nil {
			return nil, fmt.Errorf("get network by id for route validation: %w", err)
		}
		networkPeers, err := q.GetWireGuardsByNetworkID(userInfo, model.NetworkID)
		if err != nil {
			return nil, fmt.Errorf("list network members for route validation: %w", err)
		}
		others := make(map[uint][]string, len(networkPeers))
		for _, p := range networkPeers {
			others[p.ID] = p.AdvertisedRoutes
		}
		if err := wgsvc.ValidateAdvertisedRoutes(routes, network.CIDR, others, uint(cfg.GetId())); err != nil {
			return nil, err
		}
	}

	if err := m.UpdateWireGuard(userInfo, uint(cfg.GetId()), model); err != nil {
		if isDisplayNameUniqueConflict(err) {
			return nil, loadDisplayNameConflict(ctx, userInfo, model)
		}
		return nil, err
	}

	// 端点赋值与解绑
	// 1) 读取当前绑定的端点
	currentList, err := q.ListEndpointsWithFilters(userInfo, 1, 1000, "", uint(cfg.GetId()), "")
	if err != nil {
		return nil, err
	}
	currentSet := lo.SliceToMap(currentList, func(e *models.Endpoint) (uint, struct{}) { return uint(e.ID), struct{}{} })

	// 2) 处理本次配置中的端点：存在则更新并绑定；不存在则创建绑定
	newSet := map[uint]struct{}{}
	for _, ep := range cfg.GetAdvertisedEndpoints() {
		if ep == nil {
			continue
		}
		if ep.GetId() > 0 {
			exist, err := q.GetEndpointByID(userInfo, uint(ep.GetId()))
			if err != nil {
				return nil, err
			}
			// 必须属于相同 Agent
			if exist.AgentID != cfg.GetAgentId() {
				return nil, errors.New("endpoint agent mismatch")
			}
			wgID := uint(cfg.GetId())
			exist.WireGuardID = &wgID

			if err := m.UpdateEndpoint(userInfo, uint(exist.ID), exist.EndpointEntity); err != nil {
				return nil, err
			}
			newSet[uint(exist.ID)] = struct{}{}
		} else {

			entity := &models.Endpoint{}
			entity.FromPB(ep)
			wgID := uint(cfg.GetId())
			entity.WireGuardID = &wgID
			entity.AgentID = cfg.GetAgentId()

			if err := m.CreateEndpoint(userInfo, entity.EndpointEntity); err != nil {
				return nil, err
			}
		}
	}

	// 3) 解绑本次未包含的端点（将 WireGuardID 置 0）
	for id := range currentSet {
		if _, ok := newSet[id]; ok {
			continue
		}
		exist, err := q.GetEndpointByID(userInfo, id)
		if err != nil {
			return nil, err
		}
		entity := &models.Endpoint{}
		entity.FromPB(exist.ToPB())
		entity.WireGuardID = nil
		if err := m.UpdateEndpoint(userInfo, id, entity.EndpointEntity); err != nil {
			return nil, err
		}
	}
	// Task 14: 防抖会自动合并重复调用，覆盖“未触发重算的操作”场景（如仅改名），简单可靠。
	DefaultNotifier.Notify(ctx, model.NetworkID)

	updated, err := q.GetWireGuardByID(userInfo, uint(cfg.GetId()))
	if err != nil {
		return nil, fmt.Errorf("reload updated wireguard: %w", err)
	}
	return &pb.UpdateWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}, WireguardConfig: updated.ToPB()}, nil
}
