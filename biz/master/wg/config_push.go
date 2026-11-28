package wg

import (
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
)

// NetworkChangeNotifier 在网络配置变化后通知网络内的在线 Agent 立即拉取配置。
// 按网络防抖合并；离线或推送失败时由 Agent 的定时同步拉取最新配置。
type NetworkChangeNotifier struct {
	mu       sync.Mutex
	debounce time.Duration
	pending  map[uint]*time.Timer
	sendFn   func(networkID uint) // 测试注入点；生产为 sendToNetwork
	appCtx   *app.Context
}

func NewNetworkChangeNotifier(debounce time.Duration) *NetworkChangeNotifier {
	n := &NetworkChangeNotifier{debounce: debounce, pending: map[uint]*time.Timer{}}
	n.sendFn = n.sendToNetwork
	return n
}

// SetSendFn 线程安全地替换发送函数(测试注入点)。DefaultNotifier 是进程内单例，若干个测试
// 文件里都会用不同的内存 DB/ctx 反复替换它，且旧调用的 debounce 定时器可能仍在飞行中——直接
// 裸赋值 n.sendFn 会跟 Notify 里定时器回调对同一字段的读构成数据竞争(-race 可查出)，这里统一
// 走加锁的 setter。
func (n *NetworkChangeNotifier) SetSendFn(fn func(networkID uint)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sendFn = fn
}

// DefaultNotifier 是 master 进程内的全局单例：providers.go 的 RouteStateCache.OnChange 回调与
// 各 WireGuard/Link CRUD handler 的成功路径共用；不为它单独扩 Application 接口（YAGNI）。
var DefaultNotifier = NewNetworkChangeNotifier(500 * time.Millisecond)

// Notify 防抖触发：窗口内多次调用只会在窗口结束后发送一次。
//
// appCtx 只记住第一个非 nil 调用者传入的 ctx（脱离其请求生命周期后的 Background 版本），并复用于此后
// 所有 network 的发送——因为真正的发送发生在 debounce 定时器触发之后，往往晚于调用方所在的
// HTTP/RPC 请求已经结束，直接存调用方原始 ctx 可能在发送时已被取消（对照 wireguard_delete.go 里
// `ctxBg := ctx.Background()` 的既有写法），所以这里显式 ctx.Background() 后再保存。
func (n *NetworkChangeNotifier) Notify(ctx *app.Context, networkID uint) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if ctx != nil && n.appCtx == nil {
		n.appCtx = ctx.Background()
	}
	if _, ok := n.pending[networkID]; ok {
		return // 窗口内已挂起
	}
	n.pending[networkID] = time.AfterFunc(n.debounce, func() {
		n.mu.Lock()
		delete(n.pending, networkID)
		fn := n.sendFn
		n.mu.Unlock()
		fn(networkID)
	})
}

func (n *NetworkChangeNotifier) sendToNetwork(networkID uint) {
	ctx := n.appCtx
	if ctx == nil {
		return
	}
	log := ctx.Logger().WithField("op", "NotifyNetworkChanged")

	wgs, err := dao.NewQuery(ctx).AdminListWireGuardsWithNetworkIDs([]uint{networkID})
	if err != nil {
		log.WithError(err).Warn("list network wireguards failed")
		return
	}
	seen := map[string]struct{}{}
	for _, w := range wgs {
		if w == nil {
			continue
		}
		if w.MemberKind == defs.WGMemberExternal {
			continue // external 使用独立 WireGuard 配置，不接收 Agent 控制消息。
		}
		if w.AgentID == nil {
			continue // 不变式外的防御性兜底:managed 恒有 agent_id,理论不会发生
		}
		if _, ok := seen[*w.AgentID]; ok {
			continue
		}
		seen[*w.AgentID] = struct{}{}
		resp := &pb.CommonResponse{}
		if err := rpc.CallAgentTyped(ctx, *w.AgentID, pb.Event_EVENT_PULL_WIREGUARD_CONFIG, &pb.CommonRequest{}, resp); err != nil {
			log.WithError(err).Debugf("push pull-config to client [%s] failed (offline?), rely on periodic pull", *w.AgentID)
		}
	}
}
