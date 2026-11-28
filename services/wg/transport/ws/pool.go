package ws

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/gorilla/websocket"
	"github.com/sourcegraph/conc"
	concpool "github.com/sourcegraph/conc/pool"
)

const (
	dataLaneCount              = 4
	priorityFallbackQueueBytes = 64 * 1024
	dataLaneStickinessBytes    = 1420
)

type packetClass uint8

const (
	packetControl packetClass = iota + 1
	packetData
)

func classifyWireGuardPacket(packet []byte) (packetClass, error) {
	if len(packet) < 4 {
		return 0, errors.New("packet is shorter than WireGuard message type")
	}
	switch binary.LittleEndian.Uint32(packet[:4]) {
	case 1, 2, 3:
		return packetControl, nil
	case 4:
		if len(packet) < 32 {
			return 0, errors.New("WireGuard transport packet is shorter than 32 bytes")
		}
		if len(packet) == 32 {
			return packetControl, nil
		}
		return packetData, nil
	default:
		return 0, errors.New("unknown WireGuard message type")
	}
}

type LaneDialer interface {
	DialLane(context.Context, PeerTarget, http.Header) (*websocket.Conn, error)
}

type websocketLaneDialer struct{ dialer *websocket.Dialer }

func (d websocketLaneDialer) DialLane(ctx context.Context, target PeerTarget, header http.Header) (*websocket.Conn, error) {
	conn, response, err := d.dialer.DialContext(ctx, target.DialURL.String(), header)
	if response != nil {
		_ = response.Body.Close()
	}
	return conn, err
}

type PeerConnPool struct {
	ctx           context.Context
	cancel        context.CancelFunc
	endpoint      *PeerEndpoint
	identity      TransportIdentity
	target        PeerTarget
	auth          *Authenticator
	dialer        LaneDialer
	incoming      chan<- incomingPacket
	sessionID     uint64
	laneOpts      LaneOptions
	random        io.Reader
	controlQ      *PacketQueue
	fallbackQ     *PacketQueue
	fallbackDrops QueueDropStats
	observer      poolObserver
	backoff       func(int) time.Duration

	mu                  sync.Mutex
	priority            *ConnLane
	data                [dataLaneCount]*ConnLane
	dialing             [dataLaneCount + 1]bool
	dialDone            [dataLaneCount + 1]chan struct{}
	laneGeneration      [dataLaneCount + 1]uint64
	laneEverConnected   [dataLaneCount + 1]bool
	lastData            int
	closed              bool
	closeOnce           sync.Once
	closeDone           chan struct{}
	workers             conc.WaitGroup
	dataWorkers         *concpool.Pool
	laneInstalled       func(int, *ConnLane) // test hook
	incomingMonitorDone func(int, uint64)    // test hook
}

type poolObserver struct {
	active      func(int32)
	dialFailure func()
	reconnect   func()
	queueDrop   func(QueueDropStats)
}

type poolRuntimeStats struct {
	priorityConns uint32
	dataConns     uint32
	queuedBytes   uint64
}

func (p *PeerConnPool) runtimeStats() (poolRuntimeStats, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return poolRuntimeStats{}, false
	}
	stats := poolRuntimeStats{queuedBytes: uint64(p.controlQ.QueuedBytes() + p.fallbackQ.QueuedBytes())}
	if p.priority != nil && p.priority.Healthy() {
		stats.priorityConns = 1
	}
	for _, lane := range p.data {
		if lane == nil {
			continue
		}
		if lane.Healthy() {
			stats.dataConns++
		}
		stats.queuedBytes += uint64(lane.dataQ.QueuedBytes())
	}
	return stats, true
}

func NewPeerConnPool(parent context.Context, endpoint *PeerEndpoint, identity TransportIdentity, target PeerTarget, auth *Authenticator, dialer LaneDialer, incoming chan<- incomingPacket) (*PeerConnPool, error) {
	if endpoint == nil || auth == nil || dialer == nil || target.DialURL == nil || incoming == nil {
		return nil, errors.New("websocket peer pool requires endpoint, active target, authenticator, dialer, and incoming channel")
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	pool := &PeerConnPool{
		ctx: ctx, cancel: cancel, endpoint: endpoint, identity: identity,
		target: clonePeerTarget(target), auth: auth, dialer: dialer, incoming: incoming,
		random: rand.Reader, controlQ: NewPacketQueue(controlQueueBytes, 0, nil),
		fallbackQ: NewPacketQueue(priorityFallbackQueueBytes, dataQueueMaxAge, nil),
		backoff:   activeDialBackoff, lastData: -1, closeDone: make(chan struct{}),
		dataWorkers: concpool.New().WithMaxGoroutines(dataLaneCount),
	}
	pool.controlQ.SetDropObserver(pool.recordQueueDrops)
	pool.fallbackQ.SetDropObserver(pool.recordQueueDrops)
	return pool, nil
}

func newPassivePeerConnPool(parent context.Context, endpoint *PeerEndpoint, incoming chan<- incomingPacket) (*PeerConnPool, error) {
	if endpoint == nil || incoming == nil {
		return nil, errors.New("passive websocket peer pool requires endpoint and incoming channel")
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	pool := &PeerConnPool{
		ctx: ctx, cancel: cancel, endpoint: endpoint, incoming: incoming,
		controlQ:  NewPacketQueue(controlQueueBytes, 0, nil),
		fallbackQ: NewPacketQueue(priorityFallbackQueueBytes, dataQueueMaxAge, nil),
		lastData:  -1, closeDone: make(chan struct{}),
		dataWorkers: concpool.New().WithMaxGoroutines(dataLaneCount),
	}
	pool.controlQ.SetDropObserver(pool.recordQueueDrops)
	pool.fallbackQ.SetDropObserver(pool.recordQueueDrops)
	return pool, nil
}

func (p *PeerConnPool) session() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sessionID
}

func (p *PeerConnPool) swapIncomingLane(claims *pb.WSTransAuthClaims, conn *websocket.Conn, opts LaneOptions) (*ConnLane, *ConnLane, error) {
	if claims == nil || conn == nil {
		return nil, nil, errors.New("incoming websocket lane requires claims and connection")
	}
	p.mu.Lock()
	if p.closed || (p.sessionID != 0 && p.sessionID != claims.GetSessionId()) {
		p.mu.Unlock()
		return nil, nil, errors.New("websocket peer pool session changed")
	}
	p.sessionID = claims.GetSessionId()
	if claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_PRIORITY {
		opts.controlQ = p.controlQ
		opts.dataQ = p.fallbackQ
		opts.DataQueueBytes = priorityFallbackQueueBytes
	}
	opts.queueDropped = p.recordQueueDrops
	lane := NewConnLane(p.ctx, claims, conn, p.endpoint, p.incoming, opts)
	var old *ConnLane
	index := 0
	if claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_PRIORITY {
		old, p.priority = p.priority, lane
	} else {
		index = int(claims.GetSlot()) + 1
		old, p.data[claims.GetSlot()] = p.data[claims.GetSlot()], lane
	}
	p.laneGeneration[index]++
	generation := p.laneGeneration[index]
	if index > 0 {
		p.workers.Go(func() { p.monitorIncomingDataLane(index, generation, lane) })
	}
	p.mu.Unlock()
	p.recordLaneConnected(index)
	return lane, old, nil
}

func (p *PeerConnPool) recordLaneConnected(index int) {
	p.mu.Lock()
	reconnected := p.laneEverConnected[index]
	p.laneEverConnected[index] = true
	p.mu.Unlock()
	if reconnected && p.observer.reconnect != nil {
		p.observer.reconnect()
	}
}

func (p *PeerConnPool) recordQueueDrops(dropped QueueDropStats) {
	if (dropped != QueueDropStats{}) && p.observer.queueDrop != nil {
		p.observer.queueDrop(dropped)
	}
}

func (p *PeerConnPool) monitorIncomingDataLane(index int, generation uint64, lane *ConnLane) {
	defer func() {
		if p.incomingMonitorDone != nil {
			p.incomingMonitorDone(index, generation)
		}
	}()
	select {
	case <-p.ctx.Done():
		return
	case <-lane.done:
	}
	for {
		p.mu.Lock()
		if p.closed || p.dialer == nil || p.laneGeneration[index] != generation || p.data[index-1] != lane {
			p.mu.Unlock()
			return
		}
		if !p.dialing[index] {
			p.ensureDialingLocked(index)
			p.mu.Unlock()
			return
		}
		dialDone := p.dialDone[index]
		p.mu.Unlock()
		select {
		case <-p.ctx.Done():
			return
		case <-dialDone:
		}
	}
}

func randomNonZeroSessionID(reader io.Reader) (uint64, error) {
	var raw [8]byte
	for {
		if _, err := io.ReadFull(reader, raw[:]); err != nil {
			return 0, err
		}
		if id := binary.LittleEndian.Uint64(raw[:]); id != 0 {
			return id, nil
		}
	}
}

func (p *PeerConnPool) Send(bufs [][]byte) error {
	classes := make([]packetClass, len(bufs))
	for i, packet := range bufs {
		if len(packet) > maxTLVPacketSize {
			return fmt.Errorf("validate websocket transport packet at batch index %d: packet size %d exceeds %d", i, len(packet), maxTLVPacketSize)
		}
		class, err := classifyWireGuardPacket(packet)
		if err != nil {
			return fmt.Errorf("classify websocket transport packet at batch index %d: %w", i, err)
		}
		classes[i] = class
	}
	if len(bufs) == 0 {
		return nil
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("websocket peer pool is closed")
	}
	if p.sessionID == 0 {
		sessionID, err := randomNonZeroSessionID(p.random)
		if err != nil {
			p.mu.Unlock()
			return fmt.Errorf("generate websocket transport session ID: %w", err)
		}
		p.sessionID = sessionID
	}
	p.mu.Unlock()
	for i, packet := range bufs {
		if err := p.enqueue(packet, classes[i]); err != nil {
			return fmt.Errorf("enqueue websocket transport packet at batch index %d: %w", i, err)
		}
	}
	return nil
}

func (p *PeerConnPool) enqueue(packet []byte, class packetClass) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("websocket peer pool is closed")
	}
	if class == packetData {
		if lane := p.selectDataLaneLocked(cap(packet)); lane != nil {
			p.mu.Unlock()
			if err := lane.EnqueueData(packet); err == nil {
				return nil
			} else if !errors.Is(err, net.ErrClosed) {
				return err
			}
			// behavior change: a lane may fail after selection; preserve the packet
			// by rejoining the normal priority/fallback path.
			p.mu.Lock()
			if p.closed {
				p.mu.Unlock()
				return errors.New("websocket peer pool is closed")
			}
		}
	}
	if p.priority == nil || !p.priority.Healthy() {
		p.ensureDialingLocked(0)
	}
	if class == packetControl {
		_, err := p.controlQ.EnqueueCopy(packet)
		p.mu.Unlock()
		return err
	}
	dropped, err := p.fallbackQ.EnqueueCopy(packet)
	p.fallbackDrops.add(dropped)
	p.mu.Unlock()
	return err
}

func (p *PeerConnPool) selectDataLane(packetBytes int) *ConnLane {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.selectDataLaneLocked(packetBytes)
}

func (p *PeerConnPool) selectDataLaneLocked(packetCapacity int) *ConnLane {
	bestSlot, minBytes := -1, int(^uint(0)>>1)
	for slot, lane := range p.data {
		if lane == nil || !lane.Healthy() {
			continue
		}
		queued := lane.dataQ.QueuedBytes()
		if queued < minBytes {
			bestSlot, minBytes = slot, queued
		}
	}
	if bestSlot < 0 {
		return nil
	}
	if p.lastData >= 0 {
		last := p.data[p.lastData]
		stickiness := min(packetCapacity, dataLaneStickinessBytes)
		if last != nil && last.Healthy() && last.dataQ.QueuedBytes() <= minBytes+stickiness {
			return last
		}
	}
	p.lastData = bestSlot
	return p.data[bestSlot]
}

func (p *PeerConnPool) ensureDialingLocked(index int) {
	if p.closed || p.dialer == nil || p.dialing[index] {
		return
	}
	p.dialing[index] = true
	p.dialDone[index] = make(chan struct{})
	generation := p.laneGeneration[index]
	if index == 0 {
		p.workers.Go(func() { p.dialSlot(index, generation) })
		return
	}
	p.dataWorkers.Go(func() { p.dialSlot(index, generation) })
}

func (p *PeerConnPool) dialSlot(index int, generation uint64) {
	defer func() {
		p.mu.Lock()
		p.dialing[index] = false
		done := p.dialDone[index]
		p.dialDone[index] = nil
		if done != nil {
			close(done)
		}
		p.mu.Unlock()
	}()
	failures := 0
	for {
		p.mu.Lock()
		if p.laneGeneration[index] != generation || p.slotHealthyLocked(index) {
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
		laneType, slot := pb.WSTransLane_WS_TRANS_LANE_PRIORITY, uint32(0)
		if index > 0 {
			laneType, slot = pb.WSTransLane_WS_TRANS_LANE_DATA, uint32(index-1)
		}
		headerValue, err := p.auth.BuildHeader(p.target, laneType, slot, p.sessionID)
		if err == nil {
			header := make(http.Header)
			header.Set(WSTransAuthHeader, headerValue)
			var conn *websocket.Conn
			conn, err = p.dialer.DialLane(p.ctx, p.target, header)
			if err != nil && (p.ctx.Err() != nil || errors.Is(err, context.Canceled)) {
				return
			}
			if err != nil && p.observer.dialFailure != nil {
				p.observer.dialFailure()
			}
			if err == nil {
				queueBytes := dataQueueBytes
				if index == 0 {
					queueBytes = priorityFallbackQueueBytes
				}
				laneOpts := p.laneOpts
				laneOpts.queueDropped = p.recordQueueDrops
				laneOpts.DataQueueBytes = queueBytes
				if index == 0 {
					laneOpts.controlQ = p.controlQ
					laneOpts.dataQ = p.fallbackQ
				}
				lane := NewConnLane(p.ctx, &pb.WSTransAuthClaims{Lane: laneType, Slot: slot, SessionId: p.sessionID}, conn, p.endpoint, p.incoming, laneOpts)
				if !p.installDialedLane(index, generation, lane) {
					return
				}
				lane.Start()
				if p.laneInstalled != nil {
					p.laneInstalled(index, lane)
				}
				wasActive := lane.Healthy()
				if wasActive && p.observer.active != nil {
					p.observer.active(1)
				}
				if wasActive {
					p.recordLaneConnected(index)
				}
				failures = 0
				if index == 0 {
					p.mu.Lock()
					for dataIndex := 1; dataIndex <= dataLaneCount; dataIndex++ {
						p.ensureDialingLocked(dataIndex)
					}
					p.mu.Unlock()
				}
				select {
				case <-p.ctx.Done():
					lane.shutdown()
				case <-lane.done:
				}
				if wasActive && p.observer.active != nil {
					p.observer.active(-1)
				}
				if p.ctx.Err() != nil {
					return
				}
			}
		}
		p.mu.Lock()
		replacedByHealthyLane := p.laneGeneration[index] != generation || p.slotHealthyLocked(index)
		p.mu.Unlock()
		if replacedByHealthyLane {
			return
		}
		wait := p.backoff(failures)
		failures++
		timer := time.NewTimer(wait)
		select {
		case <-p.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (p *PeerConnPool) slotHealthyLocked(index int) bool {
	if index == 0 {
		return p.priority != nil && p.priority.Healthy()
	}
	lane := p.data[index-1]
	return lane != nil && lane.Healthy()
}

func (p *PeerConnPool) installDialedLane(index int, generation uint64, lane *ConnLane) bool {
	p.mu.Lock()
	if p.closed || p.laneGeneration[index] != generation || p.slotHealthyLocked(index) {
		p.mu.Unlock()
		_ = lane.Close()
		return false
	}
	var old *ConnLane
	if index == 0 {
		old, p.priority = p.priority, lane
	} else {
		old, p.data[index-1] = p.data[index-1], lane
	}
	p.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return true
}

func activeDialBackoff(failures int) time.Duration {
	backoffs := [...]time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 30 * time.Second}
	return backoffs[min(failures, len(backoffs)-1)]
}

func (p *PeerConnPool) installLane(index int, lane *ConnLane) bool {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_ = lane.Close()
		return false
	}
	var old *ConnLane
	if index == 0 {
		old, p.priority = p.priority, lane
	} else {
		old, p.data[index-1] = p.data[index-1], lane
	}
	p.mu.Unlock()
	if old != nil && old.conn != nil {
		_ = old.Close()
	}
	return true
}

func (p *PeerConnPool) Close() error {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.cancel()
		lanes := make([]*ConnLane, 0, dataLaneCount+1)
		if p.priority != nil {
			lanes = append(lanes, p.priority)
		}
		for _, lane := range p.data {
			if lane != nil {
				lanes = append(lanes, lane)
			}
		}
		p.priority = nil
		p.data = [dataLaneCount]*ConnLane{}
		p.mu.Unlock()
		for _, lane := range lanes {
			_ = lane.Close()
		}
		p.workers.Wait()
		p.dataWorkers.Wait()
		p.mu.Lock()
		p.dialing = [dataLaneCount + 1]bool{}
		p.dialDone = [dataLaneCount + 1]chan struct{}{}
		p.mu.Unlock()
		p.controlQ.Close()
		p.fallbackQ.Close()
		close(p.closeDone)
	})
	<-p.closeDone
	return nil
}
