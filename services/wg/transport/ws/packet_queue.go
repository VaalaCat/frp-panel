package ws

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

const pooledPacketCapacity = 2048

var packetDataPool = sync.Pool{New: func() any {
	return make([]byte, pooledPacketCapacity)
}}

type ownedPacket struct {
	data     []byte
	queuedAt time.Time
}

type QueueDropStats struct {
	Packets uint64
	Bytes   uint64
}

type PacketQueue struct {
	mu           sync.Mutex
	packets      []ownedPacket
	bytes        int
	maxBytes     int
	maxAge       time.Duration
	now          func() time.Time
	closed       bool
	available    chan struct{}
	releaseOwned func(ownedPacket)
	dropObserver func(QueueDropStats)
}

func NewPacketQueue(maxBytes int, maxAge time.Duration, now func() time.Time) *PacketQueue {
	if now == nil {
		now = time.Now
	}
	return &PacketQueue{
		maxBytes:     maxBytes,
		maxAge:       maxAge,
		now:          now,
		available:    make(chan struct{}, 1),
		releaseOwned: releaseOwnedPacket,
	}
}

func (q *PacketQueue) EnqueueCopy(packet []byte) (QueueDropStats, error) {
	if len(packet) == 0 {
		return QueueDropStats{}, errors.New("packet queue rejects empty packets")
	}
	if q.maxBytes <= 0 {
		return QueueDropStats{}, errors.New("packet queue capacity must be positive")
	}
	if len(packet) > q.maxBytes {
		return QueueDropStats{}, fmt.Errorf("packet size %d exceeds queue capacity %d", len(packet), q.maxBytes)
	}

	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return QueueDropStats{}, errors.New("packet queue is closed")
	}

	owned := ownedPacket{data: acquirePacketData(len(packet)), queuedAt: q.now()}
	copy(owned.data, packet)
	var dropped QueueDropStats
	for q.bytes+len(owned.data) > q.maxBytes {
		dropped.add(q.dropFrontLocked())
	}
	q.packets = append(q.packets, owned)
	q.bytes += len(owned.data)
	q.signalAvailableLocked()
	observer := q.dropObserver
	q.mu.Unlock()
	if observer != nil && dropped.Packets != 0 {
		observer(dropped)
	}
	return dropped, nil
}

func (q *PacketQueue) Pop() ([]byte, bool) {
	packet, ok := q.takeOwned()
	if !ok {
		return nil, false
	}
	return packet.data, true
}

func (q *PacketQueue) takeOwned() (ownedPacket, bool) {
	q.mu.Lock()
	var dropped QueueDropStats
	for len(q.packets) > 0 {
		packet := q.packets[0]
		q.packets[0] = ownedPacket{}
		q.packets = q.packets[1:]
		q.bytes -= len(packet.data)
		if q.maxAge > 0 && q.now().Sub(packet.queuedAt) > q.maxAge {
			dropped.add(QueueDropStats{Packets: 1, Bytes: uint64(len(packet.data))})
			q.releaseOwned(packet)
			continue
		}
		q.signalAvailableLocked()
		observer := q.dropObserver
		q.mu.Unlock()
		if observer != nil && dropped.Packets != 0 {
			observer(dropped)
		}
		return packet, true
	}
	observer := q.dropObserver
	q.mu.Unlock()
	if observer != nil && dropped.Packets != 0 {
		observer(dropped)
	}
	return ownedPacket{}, false
}

func (q *PacketQueue) SetDropObserver(observer func(QueueDropStats)) {
	q.mu.Lock()
	q.dropObserver = observer
	q.mu.Unlock()
}

func (q *PacketQueue) QueuedBytes() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.bytes
}

func (q *PacketQueue) Close() QueueDropStats {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return QueueDropStats{}
	}
	q.closed = true
	var dropped QueueDropStats
	for len(q.packets) > 0 {
		dropped.add(q.dropFrontLocked())
	}
	q.signalAvailableLocked()
	observer := q.dropObserver
	q.mu.Unlock()
	if observer != nil && dropped.Packets != 0 {
		observer(dropped)
	}
	return dropped
}

func (q *PacketQueue) waitSignal() <-chan struct{} {
	return q.available
}

func (q *PacketQueue) dropFrontLocked() QueueDropStats {
	packet := q.packets[0]
	q.packets[0] = ownedPacket{}
	q.packets = q.packets[1:]
	q.bytes -= len(packet.data)
	stats := QueueDropStats{Packets: 1, Bytes: uint64(len(packet.data))}
	q.releaseOwned(packet)
	return stats
}

func (q *PacketQueue) signalAvailableLocked() {
	select {
	case q.available <- struct{}{}:
	default:
	}
}

func (s *QueueDropStats) add(other QueueDropStats) {
	s.Packets += other.Packets
	s.Bytes += other.Bytes
}

func acquirePacketData(size int) []byte {
	if size <= pooledPacketCapacity {
		return packetDataPool.Get().([]byte)[:size]
	}
	return make([]byte, size)
}

func releaseOwnedPacket(packet ownedPacket) {
	data := packet.data
	if cap(data) == pooledPacketCapacity {
		packetDataPool.Put(data[:pooledPacketCapacity])
	}
}
