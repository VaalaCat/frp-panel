package wg

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/wg"
)

func GetNetworkTopology(ctx *app.Context, req *pb.GetNetworkTopologyRequest) (*pb.GetNetworkTopologyResponse, error) {
	log := ctx.Logger().WithField("op", "GetNetworkTopology")

	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}

	networkID := uint(req.GetId())
	if networkID == 0 {
		return nil, errors.New("invalid id")
	}

	q := dao.NewQuery(ctx)

	peers, err := q.GetWireGuardsByNetworkID(userInfo, networkID)
	if err != nil {
		log.WithError(err).Errorf("failed to get wireguard peers by network id: %d", networkID)
		return nil, err
	}
	links, err := q.ListWireGuardLinksByNetwork(userInfo, networkID)
	if err != nil {
		log.WithError(err).Errorf("failed to get wireguard links by network id: %d", networkID)
		return nil, err
	}

	if len(peers) == 0 {
		log.Errorf("no wireguard peers found")
		return nil, fmt.Errorf("no wireguard peers found")
	}

	policy := buildRoutingPolicy(ctx, peers)

	if req.GetSpf() {
		// SPF 模式：展示“真实下发的路由表”（即 PeerConfig.AllowedIps），确保与实际一致。
		st, _, err := wg.PlanAllowedIPsWithState(ctx.GetApp().GetRouteStateCache(), networkID, peers, links, policy, time.Now())
		if err != nil {
			log.WithError(err).Errorf("failed to plan allowed ips")
			return nil, err
		}
		adjs := peerConfigsToPBAdjs(st.PeerConfigs, st.Adjs)
		annotateTopologyEdges(ctx, adjs, st, peers)

		return &pb.GetNetworkTopologyResponse{
			Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"},
			Adjs:   adjs,
		}, nil
	}

	resp, err := wg.NewDijkstraAllowedIPsPlanner(policy).BuildGraph(peers, links)
	if err != nil {
		log.WithError(err).Errorf("failed to build graph")
		return nil, err
	}
	adjs := adjsToPB(resp)
	annotateTopologyEdges(ctx, adjs, nil, peers)

	return &pb.GetNetworkTopologyResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"},
		Adjs:   adjs,
	}, nil
}

// annotateTopologyEdges 只读本端缓存的Peer观测；配置端点不能代替实际连接端点。
func annotateTopologyEdges(ctx *app.Context, adjs map[uint32]*pb.WireGuardLinks, st *wg.RouteState, peers []*models.WireGuard) {
	topoCache := ctx.GetApp().GetNetworkTopologyCache()
	pkByWGID := peerPublicKeyByWGID(peers)

	for ownerID, links := range adjs {
		rates := topoCache.GetPeerRates(uint(ownerID))
		runtimeByKey := map[string]*pb.WGPeerRuntimeInfo{}
		if info, ok := topoCache.GetRuntimeInfo(uint(ownerID)); ok {
			for _, peer := range info.GetPeers() {
				key := peer.GetPublicKey()
				if raw, err := hex.DecodeString(key); err == nil && len(raw) == 32 {
					key = base64.StdEncoding.EncodeToString(raw)
				}
				runtimeByKey[key] = peer
			}
		}
		for _, l := range links.GetLinks() {
			key := wg.NormalizeEdgeKey(uint(ownerID), uint(l.GetToWireguardId()))
			if st != nil {
				_, l.InUse = st.UsedEdges[key]
			}
			l.ActiveTransport = ""
			l.RuntimeEndpoint = nil

			if pk := pkByWGID[uint(l.GetToWireguardId())]; pk != "" {
				if r, ok := rates[pk]; ok {
					l.RateBps = r.TxBps + r.RxBps
				} else if raw, err := base64.StdEncoding.DecodeString(pk); err == nil {
					if r, ok := rates[hex.EncodeToString(raw)]; ok {
						l.RateBps = r.TxBps + r.RxBps
					}
				}
				if peer := runtimeByKey[pk]; peer != nil {
					endpoint := peer.GetEndpoint()
					l.RuntimeEndpoint = &endpoint
					l.ActiveTransport = peer.GetActiveTransport()
				}
			}

		}
	}
}
