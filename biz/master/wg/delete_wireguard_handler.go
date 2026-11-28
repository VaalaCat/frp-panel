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

func DeleteWireGuard(ctx *app.Context, req *pb.DeleteWireGuardRequest) (*pb.DeleteWireGuardResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	log := ctx.Logger().WithField("op", "DeleteWireGuard")
	if !userInfo.Valid() {
		return &pb.DeleteWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID, Message: "invalid user"}}, nil
	}
	id := uint(req.GetId())
	if id == 0 {
		return &pb.DeleteWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID, Message: "invalid id"}}, nil
	}

	q := dao.NewQuery(ctx)
	m := dao.NewMutation(ctx)

	wgToDelete, err := q.GetWireGuardByID(userInfo, id)
	if err != nil {
		log.WithError(err).Errorf("get wireguard by id failed")
		return nil, err
	}

	// D-ap 拒删守卫:仍是某些 external 成员接入点的行拒绝删除(external 自己不可能是接入点,
	// 不用查)。给用户一个带数量的可读错误,而不是让 DB 自引用 FK(Task 5)甩一条生硬的
	// FOREIGN KEY constraint failed。
	if wgToDelete.MemberKind != defs.WGMemberExternal {
		apChildCount, err := q.CountWireGuardsByAccessPointWGID(userInfo, id)
		if err != nil {
			log.WithError(err).Errorf("count access point children failed")
			return nil, err
		}
		if apChildCount > 0 {
			return nil, fmt.Errorf("wireguard %d is still the access point of %d external device(s), reassign or delete them first", id, apChildCount)
		}
	}

	if err := m.DeleteWireGuard(userInfo, id); err != nil {
		log.WithError(err).Errorf("delete wireguard failed")
		return nil, err
	}

	log.Debugf("delete wireguard success, id: %d", id)

	// external 无 Agent(D-cli),不需要发删除事件;endpoint/link 由 D-link 对称 CASCADE +
	// AdvertisedEndpoints 既有 CASCADE 在开 pragma 后由 DB 自动清理,这里不再手工处理。
	if wgToDelete.MemberKind != defs.WGMemberExternal {
		// behavior change: ctx.Background() 只是 NewContext(context.Background(), appInstance)，
		// 会把包括 UserInfoKey 在内的所有 context value 一并丢弃(为了不让这个独立 goroutine 引用
		// 请求生命周期、会被 gin 放回池子复用的 gin.Context)。emitDeleteWireGuardEvent 开头就是
		// common.GetUserInfo(ctx).Valid()，对着丢了 userInfo 的 ctx 调用会在这个独立 goroutine 里对
		// 真nil interface 调方法直接 panic，拖垮整个进程，而不是当前请求报错——managed 分支这条
		// 异步路径此前从未被测试真正跑起来，是既有但未暴露的缺陷，这里顺手把已经拿到的 userInfo
		// 挂回新 context，其余部分依旧脱离请求生命周期。
		ctxBg := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, userInfo), ctx.GetApp())

		go func() {
			if err := emitDeleteWireGuardEvent(ctxBg, wgToDelete); err != nil {
				log.WithError(err).Errorf("emit delete wireguard event failed")
			}
			log.Infof("emit delete wireguard event success, agent id: [%s], wireguard interface: [%s]", wgToDelete.AgentIDOrEmpty(), wgToDelete.Name)
		}()
	}

	// Task 14: 防抖会自动合并重复调用，覆盖“未触发重算的操作”场景，简单可靠。
	DefaultNotifier.Notify(ctx, wgToDelete.NetworkID)

	return &pb.DeleteWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}}, nil
}

func emitDeleteWireGuardEvent(ctx *app.Context, wgToDelete *models.WireGuard) error {
	log := ctx.Logger().WithField("op", "emitDeleteWireGuardEvent")
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return errors.New("invalid user")
	}
	q := dao.NewQuery(ctx)

	// 仅向 managed 成员绑定的 Agent 下发删除指令；external 成员不绑定 Agent。
	if wgToDelete.MemberKind != defs.WGMemberExternal {
		resp := &pb.DeleteWireGuardResponse{}
		err := rpc.CallAgentTyped(ctx, wgToDelete.AgentIDOrEmpty(), pb.Event_EVENT_DELETE_WIREGUARD, &pb.DeleteWireGuardRequest{
			AgentId:       wgToDelete.AgentID,
			InterfaceName: &wgToDelete.Name,
		}, resp)
		if err != nil {
			log.WithError(err).Errorf("delete wireguard event send to agent failed")
		}
	}

	peers, err := q.GetWireGuardsByNetworkID(userInfo, uint(wgToDelete.NetworkID))
	if err != nil {
		log.WithError(err).Errorf("get wireguards by network id failed")
		return err
	}

	if len(peers) == 0 {
		log.Infof("no wireguards in network, network id: [%d]", wgToDelete.NetworkID)
		return nil
	}

	links, err := q.ListWireGuardLinksByNetwork(userInfo, uint(wgToDelete.NetworkID))
	if err != nil {
		log.WithError(err).Errorf("get wireguard links by network id failed")
		return err
	}

	st, _, err := wgsvc.PlanAllowedIPsWithState(
		ctx.GetApp().GetRouteStateCache(), uint(wgToDelete.NetworkID),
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

		if err := emitPatchWireGuardEventToAgent(ctx, peer, peerConfigs[peer.ID], adjs); err != nil {
			log.WithError(err).Errorf("patch wireguard event send to agent error")
			continue
		}

		log.Debugf("update config to client success, agent id: [%s], wireguard interface: [%s]", peer.AgentIDOrEmpty(), peer.Name)
	}

	return nil
}
