package ws

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/gorilla/websocket"
	"github.com/sourcegraph/conc"
)

const (
	defaultLaneBatchBytes = 128 * 1024
	defaultLaneBatchWait  = 200 * time.Microsecond
	defaultLanePing       = 15 * time.Second
	defaultLanePongWait   = 45 * time.Second
	defaultLaneWriteWait  = 10 * time.Second
	minimumLanePing       = 10 * time.Millisecond
	controlQueueBytes     = 64 * 1024
	dataQueueBytes        = 256 * 1024
	dataQueueMaxAge       = 100 * time.Millisecond
)

type ConnLane struct {
	laneType pb.WSTransLane
	slot     uint32
	session  uint64
	conn     *websocket.Conn
	endpoint *PeerEndpoint
	controlQ *PacketQueue
	dataQ    *PacketQueue
	cancel   context.CancelFunc
	done     chan struct{}
	workers  conc.WaitGroup

	ctx          context.Context
	incoming     chan<- incomingPacket
	opts         LaneOptions
	started      sync.Once
	stop         sync.Once
	lifecycle    sync.Mutex
	healthy      atomic.Bool
	lastActivity atomic.Int64
	releaseOwned func(ownedPacket)
	nextWriter   func(*websocket.Conn) (io.WriteCloser, error)
	ownQueues    bool
}

type LaneOptions struct {
	MaxBatchBytes  int
	MaxBatchWait   time.Duration
	PingInterval   time.Duration
	PongWait       time.Duration
	DataQueueBytes int
	controlQ       *PacketQueue
	dataQ          *PacketQueue

	releaseOwned  func(ownedPacket)
	nextWriter    func(*websocket.Conn) (io.WriteCloser, error)
	batchStarted  func()
	newBatchTimer func(time.Duration) (<-chan time.Time, func())
	queueDropped  func(QueueDropStats)
}

func NewConnLane(
	parent context.Context,
	claims *pb.WSTransAuthClaims,
	conn *websocket.Conn,
	endpoint *PeerEndpoint,
	incoming chan<- incomingPacket,
	opts LaneOptions,
) *ConnLane {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	opts = laneOptionsWithDefaults(opts)
	controlQ := opts.controlQ
	dataQ := opts.dataQ
	ownQueues := controlQ == nil && dataQ == nil
	if controlQ == nil {
		controlQ = NewPacketQueue(controlQueueBytes, 0, nil)
	}
	if dataQ == nil {
		dataQ = NewPacketQueue(opts.DataQueueBytes, dataQueueMaxAge, nil)
	}
	lane := &ConnLane{
		conn:         conn,
		endpoint:     endpoint,
		controlQ:     controlQ,
		dataQ:        dataQ,
		cancel:       cancel,
		done:         make(chan struct{}),
		ctx:          ctx,
		incoming:     incoming,
		opts:         opts,
		releaseOwned: opts.releaseOwned,
		nextWriter:   opts.nextWriter,
		ownQueues:    ownQueues,
	}
	if ownQueues {
		lane.controlQ.releaseOwned = opts.releaseOwned
		lane.dataQ.releaseOwned = opts.releaseOwned
	}
	lane.controlQ.SetDropObserver(opts.queueDropped)
	lane.dataQ.SetDropObserver(opts.queueDropped)
	if claims != nil {
		lane.laneType = claims.GetLane()
		lane.slot = claims.GetSlot()
		lane.session = claims.GetSessionId()
	}
	lane.healthy.Store(conn != nil && endpoint != nil && incoming != nil)
	return lane
}

func (l *ConnLane) Start() {
	l.lifecycle.Lock()
	defer l.lifecycle.Unlock()
	l.started.Do(func() {
		if !l.healthy.Load() {
			l.shutdown()
			return
		}
		if err := l.renewReadDeadline(); err != nil {
			l.shutdown()
			return
		}
		l.recordReadActivity()
		l.conn.SetPongHandler(func(string) error {
			l.recordReadActivity()
			return l.renewReadDeadline()
		})
		l.workers.Go(l.readLoop)
		l.workers.Go(l.writeLoop)
		l.workers.Go(l.heartbeatLoop)
		l.workers.Go(l.livenessWatchdog)
	})
}

func (l *ConnLane) EnqueueControl(packet []byte) error {
	if !l.Healthy() {
		return net.ErrClosed
	}
	if len(packet) > maxTLVPacketSize {
		return errors.New("control packet exceeds TLV limit")
	}
	_, err := l.controlQ.EnqueueCopy(packet)
	if err != nil && !l.Healthy() {
		return net.ErrClosed
	}
	return err
}

func (l *ConnLane) EnqueueData(packet []byte) error {
	if !l.Healthy() {
		return net.ErrClosed
	}
	if len(packet) > maxTLVPacketSize {
		return errors.New("data packet exceeds TLV limit")
	}
	if len(packet)+2 > l.opts.MaxBatchBytes {
		return errors.New("data packet exceeds lane batch limit")
	}
	_, err := l.dataQ.EnqueueCopy(packet)
	if err != nil && !l.Healthy() {
		return net.ErrClosed
	}
	return err
}

func (l *ConnLane) Close() error {
	l.lifecycle.Lock()
	l.shutdown()
	l.lifecycle.Unlock()
	l.workers.Wait()
	return nil
}

func (l *ConnLane) Healthy() bool {
	return l != nil && l.healthy.Load()
}

func (l *ConnLane) shutdown() {
	if l == nil {
		return
	}
	l.stop.Do(func() {
		l.healthy.Store(false)
		if l.cancel != nil {
			l.cancel()
		}
		if l.ownQueues && l.controlQ != nil {
			l.controlQ.Close()
		}
		if l.ownQueues && l.dataQ != nil {
			l.dataQ.Close()
		}
		if l.conn != nil {
			_ = l.conn.Close()
		}
		if l.done != nil {
			close(l.done)
		}
	})
}

func (l *ConnLane) readLoop() {
	for {
		messageType, reader, err := l.conn.NextReader()
		if err != nil {
			l.shutdown()
			return
		}
		if err := l.renewReadDeadline(); err != nil {
			l.shutdown()
			return
		}
		l.recordReadActivity()
		if messageType != websocket.BinaryMessage {
			continue
		}
		err = readTLVBatch(reader, maxTLVPacketSize, func(packet []byte) error {
			incoming := incomingPacket{payload: packet, endpoint: l.endpoint}
			select {
			case l.incoming <- incoming:
				return nil
			case <-l.ctx.Done():
				return l.ctx.Err()
			}
		})
		if err != nil {
			l.shutdown()
			return
		}
	}
}

func (l *ConnLane) writeLoop() {
	var pending ownedPacket
	for {
		if packet, ok := l.controlQ.takeOwned(); ok {
			if err := l.writePacketBatch([]ownedPacket{packet}); err != nil {
				l.shutdown()
				return
			}
			continue
		}

		first := pending
		pending = ownedPacket{}
		if first.data == nil {
			first, _ = l.dataQ.takeOwned()
		}
		if first.data != nil {
			batch, next := l.collectDataBatch(first)
			pending = next
			if err := l.writePacketBatch(batch); err != nil {
				if pending.data != nil {
					l.releaseOwned(pending)
				}
				l.shutdown()
				return
			}
			continue
		}

		select {
		case <-l.ctx.Done():
			l.shutdown()
			return
		case <-l.controlQ.waitSignal():
		case <-l.dataQ.waitSignal():
		}
	}
}

func (l *ConnLane) collectDataBatch(first ownedPacket) ([]ownedPacket, ownedPacket) {
	batch := []ownedPacket{first}
	bytes := len(first.data) + 2
	timerC, stopTimer := l.opts.newBatchTimer(l.opts.MaxBatchWait)
	defer stopTimer()
	if l.opts.batchStarted != nil {
		l.opts.batchStarted()
	}
	for {
		if packet, ok := l.dataQ.takeOwned(); ok {
			need := len(packet.data) + 2
			if bytes+need > l.opts.MaxBatchBytes {
				return batch, packet
			}
			batch = append(batch, packet)
			bytes += need
			if bytes == l.opts.MaxBatchBytes {
				return batch, ownedPacket{}
			}
			continue
		}
		select {
		case <-l.ctx.Done():
			return batch, ownedPacket{}
		case <-l.controlQ.waitSignal():
			return batch, ownedPacket{}
		case <-l.dataQ.waitSignal():
		case <-timerC:
			return batch, ownedPacket{}
		}
	}
}

func (l *ConnLane) writePacketBatch(packets []ownedPacket) error {
	defer func() {
		for _, packet := range packets {
			l.releaseOwned(packet)
		}
	}()
	writer, err := l.nextWriter(l.conn)
	if err != nil {
		return err
	}
	payloads := make([][]byte, len(packets))
	for i := range packets {
		payloads[i] = packets[i].data
	}
	_, writeErr := writeTLVBatch(writer, payloads)
	closeErr := writer.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func (l *ConnLane) heartbeatLoop() {
	ticker := time.NewTicker(l.opts.PingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-ticker.C:
			writeWait := min(l.opts.PingInterval, defaultLaneWriteWait)
			deadline := time.Now().Add(writeWait)
			if err := l.conn.WriteControl(websocket.PingMessage, nil, deadline); err != nil {
				l.shutdown()
				return
			}
		}
	}
}

func (l *ConnLane) livenessWatchdog() {
	checkEvery := min(l.opts.PingInterval, l.opts.PongWait/3)
	ticker := time.NewTicker(checkEvery)
	defer ticker.Stop()
	for {
		select {
		case <-l.ctx.Done():
			return
		case now := <-ticker.C:
			last := l.lastActivity.Load()
			if last != 0 && time.Duration(now.UnixNano()-last) > l.opts.PongWait {
				l.shutdown()
				return
			}
		}
	}
}

func laneOptionsWithDefaults(opts LaneOptions) LaneOptions {
	if opts.DataQueueBytes <= 0 {
		opts.DataQueueBytes = dataQueueBytes
	}
	if opts.MaxBatchBytes <= 0 {
		opts.MaxBatchBytes = defaultLaneBatchBytes
	}
	if opts.MaxBatchBytes > defaultLaneBatchBytes {
		opts.MaxBatchBytes = defaultLaneBatchBytes
	}
	if opts.MaxBatchWait <= 0 {
		opts.MaxBatchWait = defaultLaneBatchWait
	}
	if opts.MaxBatchWait > defaultLaneBatchWait {
		opts.MaxBatchWait = defaultLaneBatchWait
	}
	if opts.PingInterval <= 0 {
		opts.PingInterval = defaultLanePing
	}
	if opts.PingInterval < minimumLanePing {
		opts.PingInterval = minimumLanePing
	}
	if opts.PongWait <= 0 {
		opts.PongWait = defaultLanePongWait
	}
	if opts.PongWait < 3*opts.PingInterval {
		opts.PongWait = 3 * opts.PingInterval
	}
	if opts.releaseOwned == nil {
		opts.releaseOwned = releaseOwnedPacket
	}
	if opts.nextWriter == nil {
		opts.nextWriter = func(conn *websocket.Conn) (io.WriteCloser, error) {
			return conn.NextWriter(websocket.BinaryMessage)
		}
	}
	if opts.newBatchTimer == nil {
		opts.newBatchTimer = func(wait time.Duration) (<-chan time.Time, func()) {
			timer := time.NewTimer(wait)
			return timer.C, func() { timer.Stop() }
		}
	}
	return opts
}

func (l *ConnLane) renewReadDeadline() error {
	return l.conn.SetReadDeadline(time.Now().Add(l.opts.PongWait))
}

func (l *ConnLane) recordReadActivity() {
	l.lastActivity.Store(time.Now().UnixNano())
}
