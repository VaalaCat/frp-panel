package ws

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/gorilla/websocket"
	"github.com/sourcegraph/conc"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

var (
	_ conn.Bind = (*WSBind)(nil)
)

const (
	defaultIncomingChanSize = 2048
	defaultBatchSize        = 128             // 批量处理大小
	wsReadBufferSize        = 64 * 1024       // 64KiB
	wsWriteBufferSize       = 64 * 1024       // 64KiB
	wsMaxMessageSize        = 4 * 1024 * 1024 // 4MiB
	maxPooledPayloadCap     = 64 * 1024       // 64KiB
)

// 心跳/超时参数默认值。测试/调用方可通过对应 WSBind 实例的 pongWait/pingPeriod/
// writeWait 字段（构造后、Open() 前设置）覆盖，而非直接改这些包级 const——避免
// 多个 WSBind 实例共享可变全局态引发数据竞争。D2：read deadline + pong 心跳秒级
// 暴露死连接，有界 write deadline 防 Send 永久阻塞。
const (
	defaultWSPongWait   = 45 * time.Second
	defaultWSPingPeriod = 15 * time.Second
	defaultWSWriteWait  = 10 * time.Second
)

type WSBind struct {
	ctx           *app.Context
	identity      TransportIdentity
	lifecycleMu   sync.Mutex // serializes complete Open and Close operations
	authenticator *Authenticator
	sessions      *SessionRegistry
	incomingChan  chan *incomingPacket
	closeSignal   chan struct{} // 每代关闭信号，Close() 时 close，永不 close incomingChan
	genMu         sync.RWMutex  // 保护上面三个 "代" 字段的并发读写：Open() 重开时写，其余读取方读

	epDialer *websocket.Dialer

	// pongWait/pingPeriod/writeWait 心跳/超时参数：构造时从 defaultWSPongWait 等
	// 常量初始化，此后只由持有该 WSBind 的调用方在 Open() 前修改（如测试收缩
	// 时长），不会被除本实例外的任何 goroutine 并发写——每实例独立字段，取代
	// 此前的包级可变 var，消除跨测试/跨实例共享可变全局态引发的数据竞争。
	pongWait   time.Duration
	pingPeriod time.Duration
	writeWait  time.Duration

	opened     atomic.Bool
	packetPool sync.Pool // incomingPacket 对象池
	stats      Stats     // 全 atomic 访问

	// clientEps 以完整 peer target 身份为键。apply 暂存期间新旧 target 可以并存：
	// 成功提交清旧，失败恢复清新，避免 IpcSet 中途 ParseEndpoint 后覆盖旧 endpoint。
	clientEps              map[peerEndpointKey]*PeerEndpoint
	clientEpsMu            sync.Mutex
	peerTargets            atomic.Pointer[PeerTargetIndex]
	parseTargetLoaded      func() // test hook: after initial target lookup, before generation recheck
	beforeAdmissionCommit  func() // test hook: after Upgrade, before reservation commit
	openGenerationReady    func() // test hook: after generation setup, before Open returns
	lifecycleLockContended func() // test hook: after lifecycle TryLock fails, before blocking Lock

	// generationWorkers tracks every bind-owned worker. Pool-owned dial/read/write
	// workers are joined by PeerConnPool.Close before this group is waited.
	generationWorkers conc.WaitGroup
}

func NewWSBind(ctx *app.Context, identity TransportIdentity) (*WSBind, error) {
	if identity.NetworkID == 0 || identity.WireGuardID == 0 {
		return nil, fmt.Errorf("websocket transport identity requires non-zero network and WireGuard IDs")
	}
	if identity.PrivateKey == (wgtypes.Key{}) {
		return nil, fmt.Errorf("websocket transport identity requires a private key")
	}
	wb := &WSBind{
		ctx:      ctx,
		identity: identity,
		epDialer: &websocket.Dialer{
			ReadBufferSize:    wsReadBufferSize,
			WriteBufferSize:   wsWriteBufferSize,
			EnableCompression: false, // WireGuard 数据已加密，压缩无效且浪费 CPU
			HandshakeTimeout:  10 * time.Second,
			WriteBufferPool:   nil,
		},
		clientEps:  make(map[peerEndpointKey]*PeerEndpoint),
		pongWait:   defaultWSPongWait,
		pingPeriod: defaultWSPingPeriod,
		writeWait:  defaultWSWriteWait,
	}
	wb.peerTargets.Store(&PeerTargetIndex{ByID: map[uint32]PeerTarget{}, ByURL: map[string]PeerTarget{}})

	wb.packetPool.New = func() interface{} {
		return &incomingPacket{
			payload: make([]byte, 0, 2048),
		}
	}

	return wb, nil
}

func (w *WSBind) ReplacePeerTargets(targets []PeerTarget) (*PeerTargetIndex, error) {
	next, err := BuildPeerTargetIndex(targets)
	if err != nil {
		return nil, err
	}
	previous := w.peerTargets.Swap(clonePeerTargetIndex(next))
	return clonePeerTargetIndex(previous), nil
}

func (w *WSBind) RestorePeerTargets(previous *PeerTargetIndex) {
	w.peerTargets.Store(clonePeerTargetIndex(previous))
	w.closeReplacedPeerEndpoints()
}

func (w *WSBind) CommitPeerTargets(_ *PeerTargetIndex) {
	w.closeReplacedPeerEndpoints()
}

// BatchSize implements conn.Bind.
func (w *WSBind) BatchSize() int {
	return defaultBatchSize
}

func (w *WSBind) lockLifecycle() {
	if w.lifecycleMu.TryLock() {
		return
	}
	if w.lifecycleLockContended != nil {
		w.lifecycleLockContended()
	}
	w.lifecycleMu.Lock()
}

// Close implements conn.Bind.
// 幂等且不 panic：只信号关闭，不关闭 registerChan/incomingChan 本身——
// incomingChan 可能有 goroutine 正阻塞在发送上，关闭会导致 panic。改为关闭
// closeSignal，由所有阻塞的发送方 select 感知后自行退出，channel 随老一代
// goroutine 退出后变成垃圾，由 GC 回收。
func (w *WSBind) Close() error {
	w.lockLifecycle()
	defer w.lifecycleMu.Unlock()
	return w.closeGenerationLocked()
}

// closeGenerationLocked tears down one complete generation. The caller must
// hold lifecycleMu so no Open or Close can publish state during teardown.
func (w *WSBind) closeGenerationLocked() error {
	w.genMu.Lock()
	wasOpened := w.opened.Swap(false)
	closeSignal := w.closeSignal
	sessions := w.sessions
	authenticator := w.authenticator
	w.sessions = nil
	w.authenticator = nil
	w.incomingChan = nil
	if wasOpened && closeSignal != nil {
		close(closeSignal)
	}
	w.genMu.Unlock()
	if sessions != nil {
		_ = sessions.Close()
	}
	if authenticator != nil {
		authenticator.replay.Reset()
	}

	// behavior change: Close no longer retires stable PeerEndpoints retained by
	// wireguard-go; only their generation-owned pools are detached and closed.
	w.clientEpsMu.Lock()
	stalePools := make([]*PeerConnPool, 0, len(w.clientEps))
	for _, ep := range w.clientEps {
		if pool := ep.detachPool(); pool != nil {
			stalePools = append(stalePools, pool)
		}
	}
	w.clientEpsMu.Unlock()

	for _, pool := range stalePools {
		_ = pool.Close()
	}

	// Wait for bind-owned forwarding workers after their pools have been canceled.
	w.generationWorkers.Wait()

	return nil
}

// Open implements conn.Bind.
func (w *WSBind) Open(port uint16) (fns []conn.ReceiveFunc, actualPort uint16, err error) {
	w.lockLifecycle()
	defer w.lifecycleMu.Unlock()

	if w.opened.Load() {
		w.ctx.Logger().Debugf("ws bind already opened, closing and reopening for port %d", port)
	}
	if closeErr := w.closeGenerationLocked(); closeErr != nil {
		w.ctx.Logger().WithError(closeErr).Warnf("failed to close ws bind before opening")
	}

	w.clientEpsMu.Lock()
	w.openGeneration()
	installErr := w.installCurrentEndpointPoolsLocked()
	w.clientEpsMu.Unlock()
	if installErr != nil {
		_ = w.closeGenerationLocked()
		return nil, 0, fmt.Errorf("install websocket endpoint pools: %w", installErr)
	}
	if w.openGenerationReady != nil {
		w.openGenerationReady()
	}

	return []conn.ReceiveFunc{w.recvFunc}, port, nil
}

func (w *WSBind) openGeneration() {
	w.genMu.Lock()
	w.incomingChan = make(chan *incomingPacket, defaultIncomingChanSize)
	w.closeSignal = make(chan struct{})
	w.sessions = NewSessionRegistry(contextOrBackground(w.ctx), nil, LaneOptions{PingInterval: w.pingPeriod, PongWait: w.pongWait})
	w.sessions.sessionReplaced = func() { atomic.AddUint64(&w.stats.SessionReplacements, 1) }
	w.authenticator = NewAuthenticator(w.identity, nil, nil, nil)
	w.genMu.Unlock()
	w.opened.Store(true)
}

func (w *WSBind) installCurrentEndpointPoolsLocked() error {
	for _, endpoint := range w.clientEps {
		if !endpoint.active() || endpoint.currentPool() != nil {
			continue
		}
		if err := w.installEndpointPool(endpoint); err != nil {
			return err
		}
	}
	return nil
}

func (w *WSBind) installEndpointPool(endpoint *PeerEndpoint) error {
	pool, err := endpoint.makeSessionPool(nil, nil)
	if err != nil {
		return err
	}
	if !endpoint.installPool(pool) {
		_ = pool.Close()
		return errors.New("websocket transport endpoint rejected generation pool")
	}
	return nil
}

// ParseEndpoint implements conn.Bind.
func (w *WSBind) ParseEndpoint(s string) (conn.Endpoint, error) {
	key, _, err := canonicalWSTransURL(s)
	if err != nil {
		return nil, err
	}
	index := w.peerTargets.Load()
	target, ok := index.ByURL[key]
	if !ok {
		return nil, fmt.Errorf("websocket transport endpoint is not an active peer target")
	}
	if w.parseTargetLoaded != nil {
		w.parseTargetLoaded()
	}

	w.clientEpsMu.Lock()
	defer w.clientEpsMu.Unlock()
	w.genMu.RLock()
	closedGeneration := w.closeSignal != nil && !w.opened.Load()
	w.genMu.RUnlock()
	if closedGeneration {
		return nil, net.ErrClosed
	}
	current := w.peerTargets.Load()
	currentTarget, stillActive := current.ByURL[key]
	if !stillActive || targetEndpointKey(currentTarget) != targetEndpointKey(target) {
		return nil, fmt.Errorf("websocket transport endpoint was removed during parsing")
	}
	endpointKey := targetEndpointKey(target)
	if existing, exists := w.clientEps[endpointKey]; exists {
		return existing, nil
	}

	ep := w.newPeerEndpoint(target, key)
	// behavior change: ParseEndpoint may publish a stable endpoint without a
	// pool before the first Open; Open installs its generation-owned pool later.
	if w.opened.Load() {
		if err := w.installEndpointPool(ep); err != nil {
			return nil, err
		}
	}
	w.clientEps[endpointKey] = ep
	return ep, nil
}

func (w *WSBind) newPeerEndpoint(target PeerTarget, dstText string) *PeerEndpoint {
	ep := &PeerEndpoint{dstText: dstText, peerID: target.PeerID}
	ep.newPool = func() (*PeerConnPool, error) {
		poolIncoming := make(chan incomingPacket, defaultIncomingChanSize)
		var pool *PeerConnPool
		var err error
		if target.DialURL == nil {
			pool, err = newPassivePeerConnPool(contextOrBackground(w.ctx), ep, poolIncoming)
		} else {
			w.genMu.RLock()
			authenticator := w.authenticator
			w.genMu.RUnlock()
			pool, err = NewPeerConnPool(contextOrBackground(w.ctx), ep, w.identity, target, authenticator, websocketLaneDialer{dialer: w.epDialer}, poolIncoming)
		}
		if err != nil {
			return nil, err
		}
		pool.laneOpts = LaneOptions{PingInterval: w.pingPeriod, PongWait: w.pongWait}
		pool.observer = poolObserver{
			active: func(delta int32) {
				if delta > 0 {
					atomic.AddUint32(&w.stats.ActiveConns, uint32(delta))
					return
				}
				atomic.AddUint32(&w.stats.ActiveConns, ^uint32(0))
			},
			dialFailure: func() { atomic.AddUint64(&w.stats.DialFailures, 1) },
			reconnect: func() {
				atomic.AddUint64(&w.stats.Reconnects, 1)
				atomic.AddUint64(&w.stats.LaneReconnects, 1)
			},
			queueDrop: func(dropped QueueDropStats) {
				atomic.AddUint64(&w.stats.QueueDroppedPackets, dropped.Packets)
				atomic.AddUint64(&w.stats.QueueDroppedBytes, dropped.Bytes)
			},
		}
		w.generationWorkers.Go(func() { w.forwardPoolIncoming(pool.ctx, poolIncoming) })
		return pool, nil
	}
	return ep
}

func contextOrBackground(ctx *app.Context) context.Context {
	if ctx != nil {
		return ctx
	}
	return context.Background()
}

func (w *WSBind) forwardPoolIncoming(ctx context.Context, source <-chan incomingPacket) {
	for {
		select {
		case <-ctx.Done():
			return
		case packet := <-source:
			copyPacket := w.packetPool.Get().(*incomingPacket)
			copyPacket.payload = packet.payload
			copyPacket.endpoint = packet.endpoint
			for {
				w.genMu.RLock()
				target := w.incomingChan
				w.genMu.RUnlock()
				if target != nil {
					select {
					case target <- copyPacket:
						break
					case <-ctx.Done():
						w.discardPacket(copyPacket)
						return
					}
					break
				}
				select {
				case <-ctx.Done():
					w.discardPacket(copyPacket)
					return
				case <-time.After(10 * time.Millisecond):
				}
			}
		}
	}
}

func (w *WSBind) closeReplacedPeerEndpoints() {
	index := w.peerTargets.Load()
	w.clientEpsMu.Lock()
	stale := make([]*PeerEndpoint, 0)
	stalePools := make([]*PeerConnPool, 0)
	for endpointKey, endpoint := range w.clientEps {
		target, exists := index.ByID[endpointKey.peerID]
		if !exists || endpointKey != targetEndpointKey(target) {
			delete(w.clientEps, endpointKey)
			stale = append(stale, endpoint)
			if pool := endpoint.retire(); pool != nil {
				stalePools = append(stalePools, pool)
			}
		}
	}
	w.clientEpsMu.Unlock()
	w.genMu.RLock()
	sessions := w.sessions
	w.genMu.RUnlock()
	if sessions != nil {
		for _, endpoint := range stale {
			if pool := sessions.RemoveEndpoint(endpoint); pool != nil && !containsPool(stalePools, pool) {
				stalePools = append(stalePools, pool)
			}
		}
	}
	for _, pool := range stalePools {
		_ = pool.Close()
	}
}

type peerEndpointKey struct {
	peerID    uint32
	publicKey wgtypes.Key
	dialURL   string
}

func targetEndpointKey(target PeerTarget) peerEndpointKey {
	key := peerEndpointKey{peerID: target.PeerID, publicKey: target.PublicKey}
	if target.DialURL != nil {
		key.dialURL = target.DialURL.String()
	}
	return key
}

// Send implements conn.Bind.
func (w *WSBind) Send(bufs [][]byte, ep conn.Endpoint) error {
	var err error
	switch endpoint := ep.(type) {
	case *PeerEndpoint:
		if pool := endpoint.currentPool(); pool != nil {
			err = pool.Send(bufs)
		} else {
			err = net.ErrClosed
		}
	default:
		err = fmt.Errorf("wrong endpoint type")
	}
	if err != nil {
		atomic.AddUint64(&w.stats.TxErrors, 1)
		return err
	}
	var packets, bytes uint64
	for _, buf := range bufs {
		packets++
		bytes += uint64(len(buf))
	}
	atomic.AddUint64(&w.stats.TxPackets, packets)
	atomic.AddUint64(&w.stats.TxBytes, bytes)
	return nil
}

// SetMark implements conn.Bind.
func (w *WSBind) SetMark(mark uint32) error {
	return nil
}

func (w *WSBind) HandleHTTP(writer http.ResponseWriter, r *http.Request) error {
	if !w.opened.Load() {
		return net.ErrClosed
	}
	index := w.peerTargets.Load()
	w.genMu.RLock()
	authenticator := w.authenticator
	w.genMu.RUnlock()
	if authenticator == nil {
		return net.ErrClosed
	}
	claims, err := authenticator.VerifyHeader(r.Header.Get(WSTransAuthHeader), peerKeyFinder(index))
	if err != nil {
		atomic.AddUint64(&w.stats.AuthFailures, 1)
		return writeAdmissionUnauthorized(writer)
	}
	target, ok := index.ByID[claims.GetSourceWireguardId()]
	if !ok {
		atomic.AddUint64(&w.stats.AuthFailures, 1)
		return writeAdmissionUnauthorized(writer)
	}
	endpoint, err := w.endpointForIncoming(target)
	if err != nil {
		atomic.AddUint64(&w.stats.AuthFailures, 1)
		return writeAdmissionUnauthorized(writer)
	}
	w.genMu.RLock()
	sessions := w.sessions
	w.genMu.RUnlock()
	if sessions == nil {
		return net.ErrClosed
	}
	reservation, err := sessions.Reserve(claims, endpoint)
	if err != nil {
		atomic.AddUint64(&w.stats.AuthFailures, 1)
		return writeAdmissionUnauthorized(writer)
	}
	defer reservation.Rollback()
	upgrader := websocket.Upgrader{
		ReadBufferSize:    wsReadBufferSize,
		WriteBufferSize:   wsWriteBufferSize,
		EnableCompression: false, // WireGuard 数据已加密，压缩无效且浪费 CPU
		CheckOrigin: func(r *http.Request) bool {
			return true
		},
	}

	conn, err := upgrader.Upgrade(writer, r, nil)
	if err != nil {
		return fmt.Errorf("ws upgrade error: %w", err)
	}
	conn.SetReadLimit(wsMaxMessageSize)
	if w.beforeAdmissionCommit != nil {
		w.beforeAdmissionCommit()
	}
	if _, err := reservation.Commit(conn); err != nil {
		_ = conn.Close()
		return fmt.Errorf("commit websocket transport lane: %w", err)
	}
	return nil
}

func peerKeyFinder(index *PeerTargetIndex) PeerPublicKeyFinder {
	return func(peerID uint32) (wgtypes.Key, bool) {
		if index == nil {
			return wgtypes.Key{}, false
		}
		target, ok := index.ByID[peerID]
		return target.PublicKey, ok
	}
}

func writeAdmissionUnauthorized(writer http.ResponseWriter) error {
	http.Error(writer, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
	return errors.New("websocket transport admission rejected")
}

func (w *WSBind) endpointForIncoming(target PeerTarget) (*PeerEndpoint, error) {
	key := targetEndpointKey(target)
	w.clientEpsMu.Lock()
	defer w.clientEpsMu.Unlock()
	current, ok := w.peerTargets.Load().ByID[target.PeerID]
	if !ok || targetEndpointKey(current) != key {
		return nil, errors.New("websocket transport peer changed during admission")
	}
	if endpoint := w.clientEps[key]; endpoint != nil {
		return endpoint, nil
	}
	dstText := fmt.Sprintf("ws://wireguard/%d", target.PeerID)
	if target.DialURL != nil {
		dstText = target.DialURL.String()
	}
	endpoint := w.newPeerEndpoint(target, dstText)
	w.clientEps[key] = endpoint
	return endpoint, nil
}

// recvFunc receive packets from incoming channel and copy to packets
// idx is the same between packets and sizes and eps
// return the number of batches received
func (w *WSBind) recvFunc(packets [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
	if !w.opened.Load() {
		return 0, net.ErrClosed
	}

	w.genMu.RLock()
	incoming := w.incomingChan
	closed := w.closeSignal
	w.genMu.RUnlock()
	if incoming == nil {
		return 0, net.ErrClosed
	}

	max := max(len(packets), len(sizes), len(eps))

	if max == 0 {
		return 0, nil
	}

	var done <-chan struct{}
	if w.ctx != nil {
		done = w.ctx.Done()
	}

	var (
		pkt *incomingPacket
		ok  bool
	)

	select {
	case <-done:
		return 0, net.ErrClosed
	case <-closed:
		return 0, net.ErrClosed
	case pkt, ok = <-incoming:
		if !ok { // 防御：正常路径不再关闭该 channel
			return 0, net.ErrClosed
		}
	}

	total := 0
	copyPacket := func(idx int, p *incomingPacket) {
		if idx >= max || p == nil {
			return
		}
		buf := packets[idx]
		payload := p.payload
		if len(buf) < len(payload) {
			// may truncate payload when wg-go give small buffer size
			copy(buf, payload[:len(buf)])
			sizes[idx] = len(buf)
		} else {
			copy(buf, payload)
			sizes[idx] = len(payload)
		}
		eps[idx] = p.endpoint
		// 避免把大 buffer 放回 sync.Pool
		if cap(p.payload) > maxPooledPayloadCap {
			p.payload = make([]byte, 0, 2048)
		} else {
			p.payload = p.payload[:0]
		}
		// 归还 packet 到对象池
		w.packetPool.Put(p)
	}

	copyPacket(total, pkt)
	total++

	for total < max {
		select {
		case pkt, ok = <-incoming:
			if !ok {
				return total, nil
			}
			copyPacket(total, pkt)
			total++
		case <-done:
			return total, nil
		default:
			return total, nil
		}
	}

	return total, nil
}

// Stats WS 传输计数器。字段与 pb.TransportStats 对齐（spec §5.4/§6.1）。
type Stats struct {
	TxPackets, TxBytes, TxErrors uint64
	RxPackets, RxBytes           uint64
	RxBlockedNanos               uint64
	Reconnects, DialFailures     uint64
	ActiveConns                  uint32
	ActivePeerPools              uint32
	PriorityConns                uint32
	DataConns                    uint32
	QueuedBytes                  uint64
	QueueDroppedPackets          uint64
	QueueDroppedBytes            uint64
	AuthFailures                 uint64
	SessionReplacements          uint64
	LaneReconnects               uint64
}

func (w *WSBind) Stats() Stats {
	s := Stats{
		TxPackets:           atomic.LoadUint64(&w.stats.TxPackets),
		TxBytes:             atomic.LoadUint64(&w.stats.TxBytes),
		TxErrors:            atomic.LoadUint64(&w.stats.TxErrors),
		RxPackets:           atomic.LoadUint64(&w.stats.RxPackets),
		RxBytes:             atomic.LoadUint64(&w.stats.RxBytes),
		RxBlockedNanos:      atomic.LoadUint64(&w.stats.RxBlockedNanos),
		Reconnects:          atomic.LoadUint64(&w.stats.Reconnects),
		DialFailures:        atomic.LoadUint64(&w.stats.DialFailures),
		QueueDroppedPackets: atomic.LoadUint64(&w.stats.QueueDroppedPackets),
		QueueDroppedBytes:   atomic.LoadUint64(&w.stats.QueueDroppedBytes),
		AuthFailures:        atomic.LoadUint64(&w.stats.AuthFailures),
		SessionReplacements: atomic.LoadUint64(&w.stats.SessionReplacements),
		LaneReconnects:      atomic.LoadUint64(&w.stats.LaneReconnects),
	}
	w.clientEpsMu.Lock()
	pools := make(map[*PeerConnPool]struct{}, len(w.clientEps))
	for _, endpoint := range w.clientEps {
		if pool := endpoint.currentPool(); pool != nil {
			pools[pool] = struct{}{}
		}
	}
	w.clientEpsMu.Unlock()
	for pool := range pools {
		poolStats, active := pool.runtimeStats()
		if !active {
			continue
		}
		s.ActivePeerPools++
		s.PriorityConns += poolStats.priorityConns
		s.DataConns += poolStats.dataConns
		s.QueuedBytes += poolStats.queuedBytes
	}
	s.ActiveConns = s.PriorityConns + s.DataConns
	return s
}

// deliverPacket 阻塞投递（背压交还 TCP）。ch 必须是调用方所在代的 incomingChan——
// 不能读 w.incomingChan，因为 Open() 重开时会重新赋值该字段，在这里读会与其竞态。
// done 或 closed 关闭时放弃并归还 pkt，返回 false。
func (w *WSBind) deliverPacket(ch chan<- *incomingPacket, pkt *incomingPacket, done, closed <-chan struct{}) bool {
	// payloadBytes 必须在 ch <- pkt 之前读取：一旦发送成功，pkt 的所有权就
	// 转移给接收方（recvFunc 的 copyPacket 会立刻改写 pkt.payload 并归还对象
	// 池），发送后再读 len(pkt.payload) 会和接收方的写并发访问同一内存，
	// -race 下必现。
	payloadBytes := uint64(len(pkt.payload))

	select { // 快路径：不满直接投
	case ch <- pkt:
		atomic.AddUint64(&w.stats.RxPackets, 1)
		atomic.AddUint64(&w.stats.RxBytes, payloadBytes)
		return true
	default:
	}

	start := time.Now()
	select {
	case ch <- pkt:
		atomic.AddUint64(&w.stats.RxBlockedNanos, uint64(time.Since(start)))
		atomic.AddUint64(&w.stats.RxPackets, 1)
		atomic.AddUint64(&w.stats.RxBytes, payloadBytes)
		return true
	case <-done:
		atomic.AddUint64(&w.stats.RxBlockedNanos, uint64(time.Since(start)))
		w.discardPacket(pkt)
		return false
	case <-closed:
		atomic.AddUint64(&w.stats.RxBlockedNanos, uint64(time.Since(start)))
		w.discardPacket(pkt)
		return false
	}
}

// discardPacket 放弃投递时归还 pkt 前裁剪 payload，避免把大 buffer 放回 sync.Pool。
func (w *WSBind) discardPacket(pkt *incomingPacket) {
	pkt.payload = pkt.payload[:0]
	if cap(pkt.payload) > maxPooledPayloadCap {
		pkt.payload = make([]byte, 0, 2048)
	}
	w.packetPool.Put(pkt)
}
