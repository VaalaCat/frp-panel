package wg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
)

// Create/Update/Get/List WireGuard 基于 pb.WireGuardConfig
// 将 pb 映射到 models.WireGuard + models.Endpoint 列表
func CreateWireGuard(ctx *app.Context, req *pb.CreateWireGuardRequest) (*pb.CreateWireGuardResponse, error) {
	log := ctx.Logger().WithField("op", "CreateWireGuard")

	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}

	cfg := req.GetWireguardConfig()
	if cfg == nil {
		return nil, errors.New("invalid wireguard config")
	}
	// 分发前先校验不变式(D-cli):managed 必须带 agent_id,external 必须不带——MemberKind
	// 是唯一判据,取代此前散落的 wgext- 前缀推断。
	if err := validateMemberAgentID(cfg.GetMemberKind(), cfg.GetAgentId()); err != nil {
		return nil, err
	}

	// external 成员(静态叶子,不跑 frp-panel)走独立的创建流程(spec §5),在下面
	// agent_id 必填校验之前分发——external 请求不提交 agent_id。
	if cfg.GetMemberKind() == defs.WGMemberExternal {
		return createExternalDevice(ctx, req)
	}

	if len(cfg.GetAgentId()) == 0 || len(cfg.GetInterfaceName()) == 0 {
		return nil, errors.New("invalid wireguard config")
	}
	displayName, err := normalizeWireGuardDisplayName(defs.WGMemberManaged, cfg.GetAgentId(), cfg.GetDisplayName())
	if err != nil {
		return nil, err
	}

	// managed 成员只能绑定当前用户拥有的 Agent，由该 Agent 接收并执行 WireGuard 配置。
	if cfg.GetMemberKind() != defs.WGMemberExternal {
		if _, err := dao.NewQuery(ctx).GetAgent(userInfo, cfg.GetAgentId()); err != nil {
			return nil, fmt.Errorf("invalid agent id %q: %w", cfg.GetAgentId(), err)
		}
	}

	q := dao.NewQuery(ctx)
	m := dao.NewMutation(ctx)

	network, err := q.GetNetworkByID(userInfo, uint(cfg.GetNetworkId()))
	if err != nil {
		log.WithError(err).Errorf("get network by id failed")
		return nil, err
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

	if routes := cfg.GetAdvertisedRoutes(); len(routes) > 0 {
		networkPeers, err := q.GetWireGuardsByNetworkID(userInfo, uint(cfg.GetNetworkId()))
		if err != nil {
			log.WithError(err).Errorf("list network members for route validation failed")
			return nil, fmt.Errorf("list network members for route validation: %w", err)
		}
		others := make(map[uint][]string, len(networkPeers))
		for _, p := range networkPeers {
			others[p.ID] = p.AdvertisedRoutes
		}
		if err := wgsvc.ValidateAdvertisedRoutes(routes, network.CIDR, others, uint(cfg.GetId())); err != nil {
			log.WithError(err).Errorf("validate advertised routes failed")
			return nil, err
		}
	}

	keys := wgsvc.GenerateKeys()

	wgModel := &models.WireGuard{}
	wgModel.FromPB(cfg)
	wgModel.UserId = uint32(userInfo.GetUserID())
	wgModel.TenantId = uint32(userInfo.GetTenantID())
	wgModel.PrivateKey = keys.PrivateKeyBase64
	wgModel.DisplayName = displayName

	log.Debugf("create wireguard with config: %+v", wgModel)

	// behavior change: empty local_address is allocated in the same transaction as insert.
	if err := createWireGuardWithAddress(ctx, userInfo, wgModel, cfg.GetLocalAddress()); err != nil {
		return nil, err
	}

	// 处理端点：优先复用已存在的 endpoint（通过 id），否则创建新端点并绑定到该 WireGuard
	for _, ep := range cfg.GetAdvertisedEndpoints() {
		if ep == nil {
			continue
		}
		if ep.GetId() > 0 {
			// 复用现有 Endpoint，要求归属同一 Agent。
			exist, err := q.GetEndpointByID(userInfo, uint(ep.GetId()))
			if err != nil {
				return nil, err
			}
			if exist.AgentID != cfg.GetAgentId() {
				return nil, errors.New("endpoint agent mismatch")
			}
			exist.WireGuardID = &wgModel.ID

			if err := m.UpdateEndpoint(userInfo, uint(exist.ID), exist.EndpointEntity); err != nil {
				return nil, err
			}
		} else {
			// 创建并绑定新端点
			newEp := &models.Endpoint{}
			newEp.FromPB(ep)
			newEp.AgentID = cfg.GetAgentId()
			newEp.WireGuardID = &wgModel.ID
			if err := m.CreateEndpoint(userInfo, newEp.EndpointEntity); err != nil {
				return nil, err
			}
		}
	}

	// HTTP 返回后 Gin 会复用请求上下文，异步推送只保留已验证的用户归属。
	pushCtx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, userInfo), ctx.GetApp())
	go func() {
		if err := emitCreateWireGuardEvent(pushCtx, cfg); err != nil {
			log.WithError(err).Errorf("emit create wireguard event failed")
		}
		log.Infof("emit create wireguard event success, agent id: [%s], wireguard interface: [%s]", cfg.GetAgentId(), cfg.GetInterfaceName())
	}()

	// Task 14: plan 变化会经 PlanAllowedIPsWithState -> OnChange 自动触发推送，但这里无条件
	// 再调一次防抖会自动合并重复调用，覆盖“未触发重算的操作”场景，简单可靠。
	DefaultNotifier.Notify(ctx, uint(cfg.GetNetworkId()))

	wgModel.Network = network
	// behavior change: return the persisted model, including its real ID and allocated address.
	return &pb.CreateWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}, WireguardConfig: wgModel.ToPB()}, nil
}

func emitCreateWireGuardEvent(ctx *app.Context, cfg *pb.WireGuardConfig) error {
	log := ctx.Logger().WithField("op", "emitCreateWireGuardEvent")

	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return errors.New("invalid user")
	}

	q := dao.NewQuery(ctx)

	peers, err := q.GetWireGuardsByNetworkID(userInfo, uint(cfg.GetNetworkId()))
	if err != nil {
		log.WithError(err).Errorf("get wireguards by network id failed")
		return err
	}
	links, err := q.ListWireGuardLinksByNetwork(userInfo, uint(cfg.GetNetworkId()))
	if err != nil {
		log.WithError(err).Errorf("get wireguard links by network id failed")
		return err
	}

	st, _, err := wgsvc.PlanAllowedIPsWithState(
		ctx.GetApp().GetRouteStateCache(), uint(cfg.GetNetworkId()),
		peers, links,
		buildRoutingPolicy(ctx, peers),
		time.Now())
	if err != nil {
		log.WithError(err).Errorf("build peer configs for network failed")
		return err
	}
	peerConfigs, adjs := st.PeerConfigs, st.Adjs

	for _, peer := range peers {
		if peer.MemberKind == defs.WGMemberExternal {
			continue // external 无 Agent,靠 conf 静态配置(spec §5.2 Dynamic=false)
		}

		if peer.AgentIDOrEmpty() == cfg.GetAgentId() {
			if err := emitCreateWireGuardEventToAgent(ctx, peer, peerConfigs[peer.ID], adjs); err != nil {
				log.WithError(err).Errorf("update config to client failed")
			}
			continue
		}

		if err := emitPatchWireGuardEventToAgent(ctx, peer, peerConfigs[peer.ID], adjs); err != nil {
			log.WithError(err).Errorf("add wireguard event send to agent error")
			continue
		}

		log.Debugf("update config to client success, agent id: [%s], wireguard interface: [%s]", peer.AgentIDOrEmpty(), peer.Name)
	}

	return nil
}

func emitCreateWireGuardEventToAgent(ctx *app.Context, peer *models.WireGuard, peerConfigs []*pb.WireGuardPeerConfig, adjs map[uint][]wgsvc.Edge) error {
	log := ctx.Logger().WithField("op", "updateConfigToClient")
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return errors.New("invalid user")
	}

	cfg := peer.ToPB()
	cfg.Peers = peerConfigs
	cfg.Adjs = adjsToPB(adjs)
	resp := &pb.CreateWireGuardResponse{}

	req := &pb.CreateWireGuardRequest{
		WireguardConfig: cfg,
	}

	err := rpc.CallAgentTyped(ctx, peer.AgentIDOrEmpty(), pb.Event_EVENT_CREATE_WIREGUARD, req, resp)
	if err != nil {
		log.WithError(err).Errorf("create wireguard event send to agent error")
		return err
	}

	log.Infof("create wireguard event send to agent success, agent id: [%s], wireguard interface: [%s]",
		peer.AgentIDOrEmpty(), peer.Name)
	return nil
}

func emitPatchWireGuardEventToAgent(ctx *app.Context, peer *models.WireGuard, peerConfigs []*pb.WireGuardPeerConfig, adjs map[uint][]wgsvc.Edge) error {
	log := ctx.Logger().WithField("op", "patchWireGuardToClient")
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return errors.New("invalid user")
	}

	cfg := peer.ToPB()
	cfg.Peers = peerConfigs
	cfg.Adjs = adjsToPB(adjs)

	resp := &pb.UpdateWireGuardResponse{}
	req := &pb.UpdateWireGuardRequest{
		WireguardConfig: cfg,
		UpdateType:      pb.UpdateWireGuardRequest_UPDATE_TYPE_PATCH_PEERS.Enum(),
	}

	err := rpc.CallAgentTyped(ctx, peer.AgentIDOrEmpty(), pb.Event_EVENT_UPDATE_WIREGUARD, req, resp)
	if err != nil {
		log.WithError(err).Errorf("add wireguard event send to agent error")
		return err
	}

	log.Infof("add wireguard event send to agent success, agent id: [%s], wireguard interface: [%s]",
		peer.AgentIDOrEmpty(), peer.Name)
	return nil
}
