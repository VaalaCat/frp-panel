package wg

import (
	"sync"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/utils"
)

// ReportInterval 是 pingProber 周期探测并上报状态的间隔(原 wireguard_report.go)。
const (
	ReportInterval = time.Second * 60
)

// pingProber 持有探测状态(EWMA 平滑、连败计数)并周期执行 pingPeers。
// embedded 与 kernel 后端共用:探测走 ICMP/TCP,与数据面实现无关(spec §4.2)。
type pingProber struct {
	endpointPingMap *utils.SyncMap[uint32, uint32] // ms
	virtAddrPingMap *utils.SyncMap[string, uint32] // ms

	pingAggMu        sync.Mutex
	endpointPingEWMA map[uint32]float64
	virtAddrPingEWMA map[string]float64

	// useGvisorNet 为 true 时跳过虚拟地址(virt addr)探测:gvisor netstack 下本机通常
	// 没有到对端 virtIP 的路由,探测必然失败(与原 wireGuard.useGvisorNet 语义一致)。
	useGvisorNet bool

	getIfceConfig func() (*defs.WireGuardConfig, error)
	log           *logrus.Entry
}

func newPingProber(getIfceConfig func() (*defs.WireGuardConfig, error), log *logrus.Entry) *pingProber {
	return &pingProber{
		endpointPingMap:  &utils.SyncMap[uint32, uint32]{},
		virtAddrPingMap:  &utils.SyncMap[string, uint32]{},
		endpointPingEWMA: make(map[uint32]float64, 64),
		virtAddrPingEWMA: make(map[string]float64, 64),
		getIfceConfig:    getIfceConfig,
		log:              log,
	}
}

// run 周期执行探测,直到 done 关闭(原 wireguard_report.go reportStatusTask 主体)。
//
// 发现 N1：done 曾是结构体字段(p.done)，由 resetRunCtxLocked 在每次 Start 时整体重写。
// RestartService 复用同一个 wireGuard/kernelWireGuard 对象时（Stop→Start），上一轮 Stop
// 已 cancel 的旧 ctx.Done() 与本轮 resetRunCtxLocked 刚写入的新 ctx.Done() 是同一个字段——
// 旧一代仍在这个 for-select 里跑的 goroutine 下一次读到的就是新 done，永远等不到自己那次
// Stop 的取消信号，每次重启净增一个探测 goroutine，且该字段的并发读写本身就是一个 -race
// 能捕获的 data race。改成 done 由调用方按值传入、被这次 run() 调用捕获在函数参数里，各代
// goroutine 只认自己启动时拿到的那个 done，不再共享可变状态。
func (p *pingProber) run(done <-chan struct{}, interval time.Duration) {
	for {
		select {
		case <-done:
			return
		default:
			p.pingPeers()
			time.Sleep(interval)
		}
	}
}
