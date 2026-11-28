package wg

import (
	"errors"
	"fmt"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
)

// createExternalDevice 处理 member_kind=external 的创建(spec §5):
// 静态叶子成员——不跑 frp-panel,以标准 WG 协议经接入点入网。
func createExternalDevice(ctx *app.Context, req *pb.CreateWireGuardRequest) (*pb.CreateWireGuardResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	cfg := req.GetWireguardConfig()
	if cfg == nil || cfg.GetNetworkId() == 0 || cfg.GetAccessPointWgId() == 0 {
		return nil, errors.New("external device requires display_name, network_id and access_point_wg_id")
	}
	displayName, err := normalizeWireGuardDisplayName(defs.WGMemberExternal, "", cfg.GetDisplayName())
	if err != nil {
		return nil, err
	}

	q := dao.NewQuery(ctx)
	accessPoint, err := validateAccessPoint(ctx, q, userInfo, uint(cfg.GetAccessPointWgId()), uint(cfg.GetNetworkId()))
	if err != nil {
		return nil, err
	}

	// 密钥双模式(spec §5.4):用户提交公钥则只存公钥(私钥不由面板持有);否则面板生成一对新密钥。
	var privKey, pubKey string
	if supplied := cfg.GetPublicKey(); supplied != "" {
		key, err := wgtypes.ParseKey(supplied)
		if err != nil {
			return nil, fmt.Errorf("parse public key: %w", err)
		}
		pubKey = key.String()
	} else {
		keys := wgsvc.GenerateKeys()
		privKey = keys.PrivateKeyBase64
	}

	// 宣告子网校验(spec §6:external 也可宣告,路由器场景)
	network, err := q.GetNetworkByID(userInfo, uint(cfg.GetNetworkId()))
	if err != nil {
		return nil, err
	}
	if routes := cfg.GetAdvertisedRoutes(); len(routes) > 0 {
		peers, err := q.GetWireGuardsByNetworkID(userInfo, uint(cfg.GetNetworkId()))
		if err != nil {
			return nil, err
		}
		others := make(map[uint][]string, len(peers))
		for _, p := range peers {
			others[p.ID] = p.AdvertisedRoutes
		}
		if err := wgsvc.ValidateAdvertisedRoutes(routes, network.CIDR, others, 0); err != nil {
			return nil, err
		}
	}

	wgModel := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{}}
	wgModel.FromPB(cfg)
	wgModel.Model.ID = 0
	wgModel.UserId = uint32(userInfo.GetUserID())
	wgModel.TenantId = uint32(userInfo.GetTenantID())
	// external 成员不绑定 Agent；入口已校验 agent_id 为空，FromPB 将其保存为 nil。
	wgModel.MemberKind = defs.WGMemberExternal
	wgModel.BackendType = "" // external 无本机后端
	wgModel.PrivateKey = privKey
	wgModel.PublicKey = pubKey
	wgModel.DisplayName = displayName
	// external 成员没有 Agent 宿主机上的接口名称。
	wgModel.Name = ""
	// external 的 agent_id 为 NULL，(agent_id, listen_port) 唯一索引不会相互冲突，
	// 多台外部设备的 ListenPort/WsListenPort 都写 0 不会撞索引(spec §5.1,D-idx)。
	wgModel.ListenPort = 0
	wgModel.WsListenPort = 0
	wgModel.AdvertisedEndpoints = nil // external 不发布 endpoint,设备主动连入接入点

	if err := createWireGuardWithAddress(ctx, userInfo, wgModel, ""); err != nil {
		return nil, fmt.Errorf("create external device: %w", err)
	}

	wgModel.Network = network
	wgModel.AccessPoint = accessPoint
	DefaultNotifier.Notify(ctx, uint(cfg.GetNetworkId())) // 接入点与全网 peers 变化,推送收敛(一期机制)
	return &pb.CreateWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}, WireguardConfig: wgModel.ToPB()}, nil
}

// validateAccessPoint 校验接入点资格(spec §5.2/§5.3):同网络 managed 成员、
// 运行时 relay 能力、至少一个 UDP advertised endpoint。
func validateAccessPoint(ctx *app.Context, q dao.Query, userInfo models.UserInfo, apID, networkID uint) (*models.WireGuard, error) {
	ap, err := q.GetWireGuardByID(userInfo, apID)
	if err != nil {
		return nil, fmt.Errorf("load access point %d: %w", apID, err)
	}
	if ap.NetworkID != networkID {
		return nil, fmt.Errorf("access point %d is not in network %d", apID, networkID)
	}
	if ap.MemberKind == defs.WGMemberExternal {
		return nil, errors.New("an external device cannot be an access point")
	}
	if !ctx.GetApp().GetNetworkTopologyCache().GetRelayCapable(apID) {
		return nil, fmt.Errorf("access point %d is not relay capable (is ip_forward enabled on it?)", apID)
	}
	hasUDP := false
	for _, ep := range ap.AdvertisedEndpoints {
		if wgsvc.EndpointTransportName(ep) == defs.TransportUDP {
			hasUDP = true
			break
		}
	}
	if !hasUDP {
		return nil, fmt.Errorf("access point %d has no udp advertised endpoint; external devices only speak standard wireguard udp", apID)
	}
	return ap, nil
}

// updateExternalDevice 只更新 external 成员的展示名、接入点、宣告路由、NAT 开关和标签，
// 保留成员类型、所属网络及密钥。external 成员不绑定 Agent，配置变更通过
// NetworkChangeNotifier 通知网络中的 Agent 更新其 WireGuard 配置。
func updateExternalDevice(ctx *app.Context, userInfo models.UserInfo, existing *models.WireGuard, cfg *pb.WireGuardConfig) (*pb.UpdateWireGuardResponse, error) {
	q := dao.NewQuery(ctx)
	m := dao.NewMutation(ctx)

	if routes := cfg.GetAdvertisedRoutes(); len(routes) > 0 {
		network, err := q.GetNetworkByID(userInfo, existing.NetworkID)
		if err != nil {
			return nil, fmt.Errorf("get network by id for route validation: %w", err)
		}
		peers, err := q.GetWireGuardsByNetworkID(userInfo, existing.NetworkID)
		if err != nil {
			return nil, fmt.Errorf("list network members for route validation: %w", err)
		}
		others := make(map[uint][]string, len(peers))
		for _, p := range peers {
			others[p.ID] = p.AdvertisedRoutes
		}
		if err := wgsvc.ValidateAdvertisedRoutes(routes, network.CIDR, others, existing.ID); err != nil {
			return nil, err
		}
	}

	// 更换接入点(spec §11)时重跑 validateAccessPoint;未提交或与当前一致则跳过校验。
	if newAP := uint(cfg.GetAccessPointWgId()); newAP != 0 && (existing.AccessPointWGID == nil || newAP != *existing.AccessPointWGID) {
		if _, err := validateAccessPoint(ctx, q, userInfo, newAP, existing.NetworkID); err != nil {
			return nil, err
		}
		existing.AccessPointWGID = &newAP
	}

	displayName, err := normalizeWireGuardDisplayName(defs.WGMemberExternal, "", cfg.GetDisplayName())
	if err != nil {
		return nil, err
	}
	existing.Name = ""
	existing.DisplayName = displayName
	existing.AdvertisedRoutes = models.GormArray[string](cfg.GetAdvertisedRoutes())
	existing.AdvertisedRoutesMasquerade = cfg.GetAdvertisedRoutesMasquerade()
	existing.Tags = models.GormArray[string](cfg.GetTags())

	if err := m.UpdateWireGuard(userInfo, existing.ID, existing); err != nil {
		if isDisplayNameUniqueConflict(err) {
			return nil, loadDisplayNameConflict(ctx, userInfo, existing)
		}
		return nil, err
	}

	DefaultNotifier.Notify(ctx, existing.NetworkID)

	return &pb.UpdateWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}, WireguardConfig: existing.ToPB()}, nil
}
