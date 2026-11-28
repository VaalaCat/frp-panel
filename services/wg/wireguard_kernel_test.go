package wg

import (
	"context"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sirupsen/logrus"
	"sync"
	"testing"
)

// TestKernelWireGuardPatchPeersUpdateAdjsRace 是发现 1（kernel 侧）的回归探针：并发调用
// PatchPeers 与 UpdateAdjs 时，PatchPeers 的 merge 段（mergeConnectablePeersFromAdj）不得在
// 无锁状态下读 k.ifce，否则与 UpdateAdjs 在 k.Lock() 内对 k.ifce.Adjs 的写构成 data race。
//
// 修复前 -race 实测（记录于 task-9-report.md）：
//
//	WARNING: DATA RACE
//	Write at 0x... by goroutine (UpdateAdjs): wireguard_kernel.go:472 k.ifce.Adjs = adjs
//	Previous read at 0x... by goroutine (PatchPeers->mergeConnectablePeersFromAdj):
//	  peers_diff.go:76 adjs := ifce.GetAdjs()
//
// 两个 goroutine 都刻意保持"空 diff"（k.ifce.Peers 全程为空、adjs 引用的 peer id 既不在
// desired 也不在 peerDirectory 中），使 PatchPeers 在两条调用路径下都会在触碰 k.wgClient 之前
// 提前 return——因此不需要真实 wgctrl 设备/root 权限即可覆盖被修复的锁路径。
func TestKernelWireGuardPatchPeersUpdateAdjsRace(t *testing.T) {
	k := &kernelWireGuard{
		ifce: &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			Id:            1,
			InterfaceName: "frpp-race0",
		}},
		peerDirectory:   map[uint32]*pb.WireGuardPeerConfig{},
		preconnectPeers: map[uint32]struct{}{},
	}

	const iterations = 500
	var wg sync.WaitGroup
	wg.Add(2)

	go func() { // 模拟 PatchPeers 的高频调用方（如上层收到路由规划结果后下发）
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			if _, err := k.PatchPeers(nil); err != nil {
				t.Errorf("PatchPeers: %v", err)
				return
			}
		}
	}()

	go func() { // 模拟拓扑变化触发的 UpdateAdjs
		defer wg.Done()
		adjs := map[uint32]*pb.WireGuardLinks{
			1: {Links: []*pb.WireGuardLink{{ToWireguardId: 2}}},
		}
		for i := 0; i < iterations; i++ {
			if err := k.UpdateAdjs(adjs); err != nil {
				t.Errorf("UpdateAdjs: %v", err)
				return
			}
		}
	}()

	wg.Wait()
}

// TestKernelResetRunCtxLocked_RebuildsAfterCancel 是发现 N2 的回归探针。
//
// 修复前：kernelWireGuard.Start 从不重建运行期 ctx，pingProber 的 done 在 NewKernelWireGuard
// 构造时就定死。RestartService 复用同一对象时（Stop→Start），Stop 已经 cancel 掉的旧 ctx
// 会被下一次 Start 直接拿来起新一代 pingProber.run，其 done 第一次 select 就命中立刻返回，
// 探测永久停摆——这正是 f20f444 给 embedded 后端修的问题 1b，但当时没有同步应用到 kernel。
//
// 不需要 root/netlink：resetRunCtxLocked 只是重建 k.ctx/k.cancel 这个 seam，直接构造
// kernelWireGuard 即可测试，不必调用需要真实 netlink 链路的 Start()。
func TestKernelResetRunCtxLocked_RebuildsAfterCancel(t *testing.T) {
	parent := app.NewContext(context.Background(), nil)
	child, cancel := parent.CopyWithCancel()
	k := &kernelWireGuard{
		svcLogger: logrus.NewEntry(logrus.New()),
		parentCtx: parent,
		ctx:       child,
		cancel:    cancel,
	}

	k.cancel() // 模拟一次 Stop
	if k.ctx.Err() == nil {
		t.Fatal("old ctx should be cancelled after cancel()")
	}
	oldDone := k.ctx.Done()

	k.resetRunCtxLocked() // 镜像 Start 里在起 pingProber 之前的调用

	if k.ctx.Err() != nil {
		t.Fatal("rebuilt ctx must not be already cancelled")
	}
	select {
	case <-k.ctx.Done():
		t.Fatal("rebuilt ctx.Done() must be open — a restarted prober bound to it must not exit immediately")
	default:
	}
	if k.ctx.Done() == oldDone {
		t.Fatal("ctx.Done() must be refreshed to a new channel on restart")
	}
}
