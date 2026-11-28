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
	"github.com/samber/lo"
)

// diagnoseTimeout 为每跳诊断保留 10 秒时限；测试可设置更短的值。
var diagnoseTimeout = 10 * time.Second

// callDiagnose 是编排器对单跳下发的注入点；生产实现走 rpc.CallAgentTyped，
// 测试替换为 fake（记录调用序列、按 hop 返回预设结果/错误）。
var callDiagnose = func(ctx *app.Context, agentID string, req *pb.WGDiagnoseRequest) (*pb.WGDiagnoseResponse, error) {
	resp := &pb.WGDiagnoseResponse{}
	if err := rpc.CallAgentTyped(ctx, agentID, pb.Event_EVENT_WG_DIAGNOSE, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// callDiagnoseWithTimeout 包一层超时兜底，包裹的是 callDiagnose 这个注入点本身（而不是只包生产
// 实现）——这样测试也能通过缩短 diagnoseTimeout + fake 里 sleep 来验证兜底确实生效，而不是绕开它。
// 保留既有编排兜底，并让真实 RPC 同时服从这一跳的截止时间。
func callDiagnoseWithTimeout(ctx *app.Context, agentID string, req *pb.WGDiagnoseRequest) (*pb.WGDiagnoseResponse, error) {
	// 在起 goroutine 前把 callDiagnose 读到局部变量并只读它一次:超时后本函数已经返回,
	// 但泄漏的 goroutine 仍会在稍晚调用它——若 goroutine 内直接引用包级变量 callDiagnose，
	// 会跟测试里 defer 恢复原值的写操作构成 data race(-race 可查出，用真实跑分辨真假)。
	fn := callDiagnose
	// 同理,泄漏的 goroutine 不能带着请求生命周期的 ctx 跑:ctx 底层是这次 HTTP 请求的 gin.Context,
	// 请求一结束该 gin.Context 就会被 gin 放回 sync.Pool 复用给后续请求——泄漏的 goroutine 若继续持有
	// 它,读写会和复用它的下一个请求打架。这里在 spawn 前先 ctx.Background() 拿一份脱离请求生命周期的
	// 拷贝(与 config_push.go 的 NetworkChangeNotifier.Notify 存 appCtx、wireguard_delete.go 的
	// `ctxBg := ctx.Background()` 同一先例),goroutine 内只用 bgCtx,不再触碰原始 ctx。
	requestCtx, cancel := context.WithTimeout(ctx.Background(), diagnoseTimeout)
	defer cancel()
	bgCtx := app.NewContext(requestCtx, ctx.GetApp())
	type callResult struct {
		resp *pb.WGDiagnoseResponse
		err  error
	}
	ch := make(chan callResult, 1)
	go func() {
		resp, err := fn(bgCtx, agentID, req)
		ch <- callResult{resp: resp, err: err}
	}()
	select {
	case r := <-ch:
		return r.resp, r.err
	case <-time.After(diagnoseTimeout):
		return nil, fmt.Errorf("diagnose timed out after %s", diagnoseTimeout)
	}
}

// DiagnoseNetwork 聚合编排(spec §8)：先出 plan 预期路径(RouteState)，
// 再对路径上每个 managed 节点逐跳下发诊断，汇总"预期 vs 实测"。
// 单跳下发失败/超时只记录到该 hop 的 Error 字段，不中断编排（继续尝试后续跳）——区别于
// kind 级失败（后者体现在该 hop Results 里逐条 WGDiagnoseResult.Ok=false，由 Agent 产出）。
func DiagnoseNetwork(ctx *app.Context, req *pb.DiagnoseNetworkRequest) (*pb.DiagnoseNetworkResponse, error) {
	log := ctx.Logger().WithField("op", "DiagnoseNetwork")
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	q := dao.NewQuery(ctx)
	src, err := q.GetWireGuardByID(userInfo, uint(req.GetSrcWireguardId()))
	if err != nil {
		return nil, err
	}
	if src.MemberKind == defs.WGMemberExternal {
		return nil, errors.New("external member cannot run diagnostics; pick a managed source")
	}
	dst, err := q.GetWireGuardByID(userInfo, uint(req.GetDstWireguardId()))
	if err != nil {
		return nil, err
	}
	dstIP, _, err := models.ParseIPOrCIDRWithNetip(dst.LocalAddress)
	if err != nil {
		return nil, fmt.Errorf("parse dst address: %w", err)
	}

	networkID := uint(req.GetNetworkId())
	peers, err := q.GetWireGuardsByNetworkID(userInfo, networkID)
	if err != nil {
		return nil, err
	}
	displayNames, labelErr := buildWireGuardDisplayNames(peers)
	if labelErr != nil {
		// behavior change: display labels are best effort and must not fail diagnostics.
		log.WithError(labelErr).WithField("network_id", networkID).
			Warn("build diagnose display names partially failed")
	}
	links, err := q.ListWireGuardLinksByNetwork(userInfo, networkID)
	if err != nil {
		return nil, err
	}
	idToPeer := make(map[uint]*models.WireGuard, len(peers))
	for _, p := range peers {
		idToPeer[p.ID] = p
	}
	policy := buildRoutingPolicy(ctx, peers)

	// 预期路径：复用 PlanAllowedIPsWithState 的冷却复用/重算入口——与 GetNetworkTopology 的 SPF
	// 展示模式同一套代码路径（get_network_typology.go），不重复发明一套"读缓存、未命中则现算"的
	// 逻辑（RouteStateCache 只暴露 WithLock，没有单独的 Get）。
	//
	// F1（Task 17 二期审查）：复用 GetNetworkTopology 同款入口；冷却期外可能触发 plan 重算与配置
	// 推送（EmitChange → WGRouteEvent 落库 + DefaultNotifier 推送），非纯读操作——这与
	// GetNetworkTopology(spf=true) 现状一致，"诊断顺带触发自愈收敛"可论证有益，故此处按现状保留，
	// 不改行为，只在此披露副作用。
	state, _, err := wgsvc.PlanAllowedIPsWithState(ctx.GetApp().GetRouteStateCache(), networkID, peers, links, policy, time.Now())
	if err != nil {
		return nil, err
	}
	path := wgsvc.ExpectedPath(state.FinalEdges, idToPeer, policy, src.ID, dst.ID)

	resp := &pb.DiagnoseNetworkResponse{
		Status:                &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"},
		ExpectedPath:          lo.Map(path, func(id uint, _ int) uint32 { return uint32(id) }),
		WireguardDisplayNames: displayNames.ByID,
	}
	if path == nil {
		return resp, nil // 预期即不可达：直接返回空 hops，前端展示"当前 plan 判定不可达"
	}
	for _, hopID := range path {
		hop := idToPeer[hopID]
		if hop == nil || hop.MemberKind == defs.WGMemberExternal || hopID == dst.ID {
			continue // external 只能作目标，不接收诊断下发；dst 自身不需要自诊(由前一跳探测)
		}
		// behavior change: runtime/history labels resolve current persisted display_name.
		hopResp := &pb.DiagnoseHop{
			WireguardId:          lo.ToPtr(uint32(hopID)),
			VirtualIp:            lo.ToPtr(hop.LocalAddress),
			WireguardDisplayName: lo.ToPtr(displayNames.ByID[uint32(hopID)]),
		}
		out, err := callDiagnoseWithTimeout(ctx, hop.AgentIDOrEmpty(), &pb.WGDiagnoseRequest{
			WireguardId:     uint32(hopID),
			TargetVirtualIp: dstIP.String(),
			Kinds:           req.GetKinds(),
			Port:            req.GetPort(),
		})
		if err != nil {
			hopResp.Error = lo.ToPtr(err.Error())
		} else {
			hopResp.Results = out.GetResults()
		}
		resp.Hops = append(resp.Hops, hopResp)
	}
	return resp, nil
}
