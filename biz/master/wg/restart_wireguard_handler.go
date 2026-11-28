package wg

import (
	"context"
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

// RestartWireGuard 重启指定 WireGuard 接口，通知对应客户端执行重启
func RestartWireGuard(ctx *app.Context, req *pb.RestartWireGuardRequest) (*pb.RestartWireGuardResponse, error) {
	log := ctx.Logger().WithField("op", "RestartWireGuard")

	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}

	id := req.GetId()
	if id == 0 {
		return nil, errors.New("invalid id")
	}

	wgRecord, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(id))
	if err != nil {
		log.WithError(err).Errorf("get wireguard by id failed")
		return nil, err
	}

	// behavior change: 同 wireguard_delete.go 的 D-ctx 修复(Task 10)——这个独立 goroutine 之前
	// 直接闭包捕获了请求作用域的 ctx,而 gin 的 *gin.Context 请求结束后会被放回连接池复用;
	// 该 goroutine 若在复用后才跑到 common.GetUserInfo(ctx),拿到的是一个未定类型的 nil,对它
	// 调 .Valid() 会 panic,拖垮整个进程而不是仅本次请求报错。这里把已经拿到的 userInfo 重新
	// 挂到 context.Background() 上,不再引用请求生命周期的 ctx(FINDING Minor-6)。
	ctxBg := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, userInfo), ctx.GetApp())

	go func() {
		// 好像直接restart有点问题
		// 不如直接删掉重开
		// resp := &pb.RestartWireGuardResponse{}
		// if err := rpc.CallAgentTyped(ctx, wgRecord.AgentID, pb.Event_EVENT_RESTART_WIREGUARD, &pb.RestartWireGuardRequest{
		// 	Id:            lo.ToPtr(uint32(wgRecord.ID)),
		// 	AgentId:      lo.ToPtr(wgRecord.AgentID),
		// 	InterfaceName: lo.ToPtr(wgRecord.Name),
		// }, resp); err != nil {
		log.Warnf("restart wireguard event send to client failed, fallback to delete and create")
		if err := emitDeleteWireGuardEvent(ctxBg, wgRecord); err != nil {
			log.WithError(err).Errorf("emit delete wireguard event failed")
			return
		}
		if err := emitCreateWireGuardEvent(ctxBg, wgRecord.ToPB()); err != nil {
			log.WithError(err).Errorf("emit create wireguard event failed")
			return
		}
		log.Infof("emit delete and create wireguard event success, client id: [%s], wireguard interface: [%s]", wgRecord.AgentIDOrEmpty(), wgRecord.Name)
		// }
	}()

	log.Infof("restart wireguard event send to client success, client id: [%s], wireguard interface: [%s]", wgRecord.AgentIDOrEmpty(), wgRecord.Name)

	return &pb.RestartWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}}, nil
}
