package ws

import (
	"bytes"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sourcegraph/conc"
)

func TestPacketQueueCopiesAndPreservesNewest(t *testing.T) {
	now := time.Unix(1, 0)
	q := NewPacketQueue(6, time.Second, func() time.Time { return now })
	first := []byte("abc")
	if dropped, err := q.EnqueueCopy(first); err != nil || dropped != (QueueDropStats{}) {
		t.Fatalf("enqueue first: dropped=%+v err=%v", dropped, err)
	}
	first[0] = 'x'
	got, ok := q.Pop()
	if !ok || !bytes.Equal(got, []byte("abc")) {
		t.Fatalf("copied packet = %q, %v", got, ok)
	}
	releaseOwnedPacket(ownedPacket{data: got})
	if _, err := q.EnqueueCopy([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := q.EnqueueCopy([]byte("de")); err != nil {
		t.Fatal(err)
	}
	dropped, err := q.EnqueueCopy([]byte("fg"))
	if err != nil {
		t.Fatal(err)
	}
	if dropped.Packets != 1 || dropped.Bytes != 3 {
		t.Fatalf("unexpected drops: %+v", dropped)
	}
	got, ok = q.Pop()
	if !ok || !bytes.Equal(got, []byte("de")) {
		t.Fatalf("first pop = %q, %v", got, ok)
	}
	releaseOwnedPacket(ownedPacket{data: got})
	got, ok = q.Pop()
	if !ok || !bytes.Equal(got, []byte("fg")) {
		t.Fatalf("second pop = %q, %v", got, ok)
	}
	releaseOwnedPacket(ownedPacket{data: got})
}

func TestPacketQueueCapacityAndExpiryBoundaries(t *testing.T) {
	now := time.Unix(10, 0)
	q := NewPacketQueue(4, 100*time.Millisecond, func() time.Time { return now })
	if dropped, err := q.EnqueueCopy([]byte("1234")); err != nil || dropped.Packets != 0 {
		t.Fatalf("exact capacity: dropped=%+v err=%v", dropped, err)
	}
	now = now.Add(100 * time.Millisecond)
	packet, ok := q.Pop()
	if !ok || string(packet) != "1234" {
		t.Fatalf("packet at exact max age = %q, %v", packet, ok)
	}
	releaseOwnedPacket(ownedPacket{data: packet})
	if _, err := q.EnqueueCopy([]byte("12")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(100*time.Millisecond + time.Nanosecond)
	if packet, ok := q.Pop(); ok || packet != nil {
		t.Fatalf("expired packet returned: %q", packet)
	}
	if q.QueuedBytes() != 0 {
		t.Fatalf("queued bytes after expiry = %d", q.QueuedBytes())
	}
}

func TestPacketQueueRejectsInvalidAndClosedInput(t *testing.T) {
	q := NewPacketQueue(3, time.Second, nil)
	for _, packet := range [][]byte{nil, {}, []byte("1234")} {
		if _, err := q.EnqueueCopy(packet); err == nil {
			t.Fatalf("expected error for packet length %d", len(packet))
		}
	}
	if _, err := q.EnqueueCopy([]byte("12")); err != nil {
		t.Fatal(err)
	}
	if dropped := q.Close(); dropped.Packets != 1 || dropped.Bytes != 2 {
		t.Fatalf("close drops = %+v", dropped)
	}
	if _, err := q.EnqueueCopy([]byte("1")); err == nil {
		t.Fatal("enqueue after close succeeded")
	}
	if dropped := q.Close(); dropped != (QueueDropStats{}) {
		t.Fatalf("second close drops = %+v", dropped)
	}
}

func TestPacketQueueCloseObservesAggregateExactlyOnce(t *testing.T) {
	q := NewPacketQueue(32, time.Second, nil)
	var calls int
	var observed QueueDropStats
	q.SetDropObserver(func(drop QueueDropStats) {
		calls++
		observed.add(drop)
	})
	for _, packet := range [][]byte{[]byte("one"), []byte("two2"), []byte("three")} {
		if _, err := q.EnqueueCopy(packet); err != nil {
			t.Fatal(err)
		}
	}
	if dropped := q.Close(); dropped != (QueueDropStats{Packets: 3, Bytes: 12}) {
		t.Fatalf("close drops = %+v", dropped)
	}
	if calls != 1 || observed != (QueueDropStats{Packets: 3, Bytes: 12}) {
		t.Fatalf("close observer calls=%d drops=%+v", calls, observed)
	}
	if dropped := q.Close(); dropped != (QueueDropStats{}) || calls != 1 {
		t.Fatalf("idempotent close drops=%+v calls=%d", dropped, calls)
	}
}

func TestPacketQueueConcurrentEnqueuePopClose(t *testing.T) {
	q := NewPacketQueue(16*1024, time.Second, nil)
	var wg conc.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			for j := 0; j < 1000; j++ {
				_, _ = q.EnqueueCopy([]byte("packet"))
				if packet, ok := q.Pop(); ok {
					releaseOwnedPacket(ownedPacket{data: packet})
				}
			}
		})
	}
	time.Sleep(time.Millisecond)
	q.Close()
	wg.Wait()
}

func TestPacketQueueReleasesEachOwnedBufferExactlyOnce(t *testing.T) {
	now := time.Unix(100, 0)
	q := NewPacketQueue(4000, 100*time.Millisecond, func() time.Time { return now })
	released := make(map[*byte]int)
	q.releaseOwned = func(packet ownedPacket) {
		released[&packet.data[:1][0]]++
		releaseOwnedPacket(packet)
	}
	if _, err := q.EnqueueCopy(bytes.Repeat([]byte{'a'}, 3000)); err != nil {
		t.Fatal(err)
	}
	if _, err := q.EnqueueCopy(bytes.Repeat([]byte{'b'}, 2000)); err != nil { // evicts aaa
		t.Fatal(err)
	}
	now = now.Add(100*time.Millisecond + time.Nanosecond)
	if _, ok := q.Pop(); ok { // expires bb
		t.Fatal("expired packet returned")
	}
	if _, err := q.EnqueueCopy(bytes.Repeat([]byte{'c'}, 2500)); err != nil {
		t.Fatal(err)
	}
	q.Close() // releases c
	if len(released) != 3 {
		t.Fatalf("released %d buffers, want 3", len(released))
	}
	for pointer, count := range released {
		if count != 1 {
			t.Fatalf("buffer %p released %d times", pointer, count)
		}
	}
}

func newTestBind(chanSize int) *WSBind {
	wb := newTestWSBind()
	wb.incomingChan = make(chan *incomingPacket, chanSize)
	wb.closeSignal = make(chan struct{})
	wb.opened.Store(true)
	return wb
}

func TestBackpressureBlocksInsteadOfDropping(t *testing.T) {
	wb := newTestBind(1)
	wb.incomingChan <- &incomingPacket{} // 占满

	done := make(chan struct{})
	delivered := atomic.Bool{}
	go func() {
		ok := wb.deliverPacket(wb.incomingChan, &incomingPacket{}, done, wb.closeSignal)
		delivered.Store(ok)
	}()

	time.Sleep(50 * time.Millisecond)
	if delivered.Load() {
		t.Fatalf("deliver must block while channel full")
	}
	<-wb.incomingChan // 腾出空间
	deadline := time.Now().Add(time.Second)
	for !delivered.Load() {
		if time.Now().After(deadline) {
			t.Fatalf("deliver did not complete after space freed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := atomic.LoadUint64(&wb.stats.RxBlockedNanos); got == 0 {
		t.Fatalf("expect RxBlockedNanos > 0, got 0")
	}
}

func TestDeliverPacket_DoneCancelsAndReturnsFalse(t *testing.T) {
	wb := newTestBind(1)
	wb.incomingChan <- &incomingPacket{}
	done := make(chan struct{})
	close(done)
	if wb.deliverPacket(wb.incomingChan, &incomingPacket{}, done, wb.closeSignal) {
		t.Fatalf("deliver must return false when done closed")
	}
}

func TestDeliverPacket_CountsRx(t *testing.T) {
	wb := newTestBind(4)
	pkt := &incomingPacket{payload: []byte{1, 2, 3}}
	if !wb.deliverPacket(wb.incomingChan, pkt, nil, wb.closeSignal) {
		t.Fatalf("deliver failed")
	}
	if atomic.LoadUint64(&wb.stats.RxPackets) != 1 || atomic.LoadUint64(&wb.stats.RxBytes) != 3 {
		t.Fatalf("rx counters wrong: %+v", wb.stats)
	}
}

func TestDeliverPacket_CloseDoesNotPanic(t *testing.T) {
	wb := newTestBind(1)
	incoming, closed := wb.incomingChan, wb.closeSignal
	incoming <- &incomingPacket{} // 占满
	doneCh := make(chan bool, 1)
	go func() {
		doneCh <- wb.deliverPacket(incoming, &incomingPacket{payload: []byte{1}}, nil, closed)
	}()
	time.Sleep(30 * time.Millisecond) // 让 goroutine 挂起在阻塞 send 上
	if err := wb.Close(); err != nil {
		t.Fatal(err)
	}
	if delivered := <-doneCh; delivered {
		t.Fatalf("blocked deliver must abort on close, not deliver")
	}
	// 二次 Close 幂等不 panic
	if err := wb.Close(); err != nil {
		t.Fatal(err)
	}
}
