package ws

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/gorilla/websocket"
	"github.com/sourcegraph/conc"
)

func TestConnLaneConcurrentEnqueueUsesSingleWriter(t *testing.T) {
	client, server := websocketTestPair(t)
	incoming := make(chan incomingPacket, 1)
	lane := NewConnLane(context.Background(), dataLaneClaims(1), client, &PeerEndpoint{dstText: "peer-2"}, incoming, LaneOptions{
		MaxBatchBytes: 128 * 1024,
		MaxBatchWait:  200 * time.Microsecond,
		PingInterval:  time.Hour,
	})
	lane.Start()
	t.Cleanup(func() { _ = lane.Close() })

	var wg conc.WaitGroup
	for i := 0; i < 100; i++ {
		i := i
		wg.Go(func() {
			if err := lane.EnqueueData([]byte(fmt.Sprintf("packet-%03d", i))); err != nil {
				t.Errorf("enqueue: %v", err)
			}
		})
	}
	wg.Wait()

	received := 0
	deadline := time.Now().Add(3 * time.Second)
	_ = server.SetReadDeadline(deadline)
	for received < 100 {
		messageType, reader, err := server.NextReader()
		if err != nil {
			t.Fatalf("read frame after %d packets: %v", received, err)
		}
		if messageType != websocket.BinaryMessage {
			continue
		}
		frameBytes := 0
		err = readTLVBatch(reader, 65535, func(packet []byte) error {
			received++
			frameBytes += len(packet) + 2
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if frameBytes > 128*1024 {
			t.Fatalf("frame size %d exceeds batch limit", frameBytes)
		}
	}
}

func TestConnLaneControlDoesNotWaitForDataBatch(t *testing.T) {
	client, server := websocketTestPair(t)
	lane := NewConnLane(context.Background(), priorityLaneClaims(9), client, &PeerEndpoint{dstText: "peer-2"}, make(chan incomingPacket), LaneOptions{
		MaxBatchBytes: 128 * 1024,
		MaxBatchWait:  300 * time.Millisecond,
		PingInterval:  time.Hour,
	})
	lane.Start()
	t.Cleanup(func() { _ = lane.Close() })
	start := time.Now()
	if err := lane.EnqueueControl([]byte("handshake")); err != nil {
		t.Fatal(err)
	}
	_ = server.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	_, reader, err := server.NextReader()
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 150*time.Millisecond {
		t.Fatalf("control waited for batch: %v", elapsed)
	}
	if err := readTLVBatch(reader, 65535, func(packet []byte) error {
		if string(packet) != "handshake" {
			t.Fatalf("packet = %q", packet)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestConnLaneDataFlushesAtBatchDeadline(t *testing.T) {
	client, server := websocketTestPair(t)
	batchStarted := make(chan struct{})
	flush := make(chan time.Time, 1)
	lane := NewConnLane(context.Background(), dataLaneClaims(10), client, &PeerEndpoint{dstText: "peer-2"}, make(chan incomingPacket), LaneOptions{
		MaxBatchBytes: 128 * 1024,
		PingInterval:  time.Hour,
		batchStarted:  func() { close(batchStarted) },
		newBatchTimer: func(time.Duration) (<-chan time.Time, func()) {
			return flush, func() {}
		},
	})
	lane.Start()
	t.Cleanup(func() { _ = lane.Close() })
	result := make(chan error, 1)
	go func() {
		_, reader, err := server.NextReader()
		if err == nil {
			err = readTLVBatch(reader, 65535, func(packet []byte) error {
				if string(packet) != "delayed-data" {
					return fmt.Errorf("packet = %q", packet)
				}
				return nil
			})
		}
		result <- err
	}()
	if err := lane.EnqueueData([]byte("delayed-data")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-batchStarted:
	case <-time.After(time.Second):
		t.Fatal("data did not enter aggregation")
	}
	select {
	case err := <-result:
		t.Fatalf("data flushed before batch deadline: %v", err)
	case <-time.After(10 * time.Millisecond):
	}
	flush <- time.Now()
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("data did not flush at batch deadline")
	}
}

func TestConnLaneRejectsOversizedDataAndEnqueueAfterClose(t *testing.T) {
	client, _ := websocketTestPair(t)
	lane := NewConnLane(context.Background(), dataLaneClaims(12), client, &PeerEndpoint{dstText: "peer-2"}, make(chan incomingPacket), LaneOptions{
		MaxBatchBytes: 16,
		PingInterval:  time.Hour,
	})
	if err := lane.EnqueueData(make([]byte, 15)); err == nil {
		t.Fatal("oversized data accepted")
	}
	if err := lane.Close(); err != nil {
		t.Fatal(err)
	}
	if err := lane.EnqueueControl([]byte("closed")); err == nil {
		t.Fatal("enqueue after close succeeded")
	}
}

func TestConnLaneOptionsCapBatchLimits(t *testing.T) {
	client, _ := websocketTestPair(t)
	lane := NewConnLane(context.Background(), dataLaneClaims(13), client, &PeerEndpoint{dstText: "peer-2"}, make(chan incomingPacket), LaneOptions{
		MaxBatchBytes: 256 * 1024,
		MaxBatchWait:  time.Second,
	})
	t.Cleanup(func() { _ = lane.Close() })
	if lane.opts.MaxBatchBytes != 128*1024 {
		t.Fatalf("MaxBatchBytes=%d", lane.opts.MaxBatchBytes)
	}
	if lane.opts.MaxBatchWait != 200*time.Microsecond {
		t.Fatalf("MaxBatchWait=%v", lane.opts.MaxBatchWait)
	}
}

func TestConnLaneControlInterruptsDataAggregation(t *testing.T) {
	client, server := websocketTestPair(t)
	batchStarted := make(chan struct{})
	neverFlush := make(chan time.Time)
	lane := NewConnLane(context.Background(), priorityLaneClaims(14), client, &PeerEndpoint{dstText: "peer-2"}, make(chan incomingPacket), LaneOptions{
		PingInterval: time.Hour,
		batchStarted: func() { close(batchStarted) },
		newBatchTimer: func(time.Duration) (<-chan time.Time, func()) {
			return neverFlush, func() {}
		},
	})
	lane.Start()
	t.Cleanup(func() { _ = lane.Close() })
	if err := lane.EnqueueData([]byte("data")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-batchStarted:
	case <-time.After(time.Second):
		t.Fatal("data did not enter aggregation")
	}
	if err := lane.EnqueueControl([]byte("control")); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, 2)
	_ = server.SetReadDeadline(time.Now().Add(time.Second))
	for len(got) < 2 {
		_, reader, err := server.NextReader()
		if err != nil {
			t.Fatal(err)
		}
		if err := readTLVBatch(reader, maxTLVPacketSize, func(packet []byte) error {
			got = append(got, string(packet))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got[0] != "data" || got[1] != "control" {
		t.Fatalf("write order=%v", got)
	}
}

func TestConnLaneWriterErrorReleasesBatchAndPendingOnlyOnce(t *testing.T) {
	oldClient, _ := websocketTestPair(t)
	newClient, _ := websocketTestPair(t)
	endpoint := &PeerEndpoint{dstText: "stable-peer"}
	var releaseMu sync.Mutex
	releases := make(map[*byte]int)
	release := func(packet ownedPacket) {
		releaseMu.Lock()
		releases[&packet.data[:1][0]]++
		releaseMu.Unlock()
		releaseOwnedPacket(packet)
	}
	batchStarted := make(chan struct{})
	neverFlush := make(chan time.Time)
	writerEntered := make(chan struct{})
	failWriter := make(chan struct{})
	oldLane := NewConnLane(context.Background(), dataLaneClaims(15), oldClient, endpoint, make(chan incomingPacket), LaneOptions{
		MaxBatchBytes: 20,
		PingInterval:  time.Hour,
		releaseOwned:  release,
		batchStarted:  func() { close(batchStarted) },
		newBatchTimer: func(time.Duration) (<-chan time.Time, func()) {
			return neverFlush, func() {}
		},
		nextWriter: func(*websocket.Conn) (io.WriteCloser, error) {
			close(writerEntered)
			<-failWriter
			return nil, errors.New("injected NextWriter failure")
		},
	})
	newLane := NewConnLane(context.Background(), dataLaneClaims(16), newClient, endpoint, make(chan incomingPacket), LaneOptions{PingInterval: time.Hour})
	oldLane.Start()
	newLane.Start()
	t.Cleanup(func() { _ = oldLane.Close(); _ = newLane.Close() })
	if err := oldLane.EnqueueData([]byte("1234567890")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-batchStarted:
	case <-time.After(time.Second):
		t.Fatal("first packet did not enter aggregation")
	}
	if err := oldLane.EnqueueData([]byte("abcdefghij")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-writerEntered:
	case <-time.After(time.Second):
		t.Fatal("writer was not reached with pending packet")
	}
	close(failWriter)
	deadline := time.Now().Add(time.Second)
	for oldLane.Healthy() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if oldLane.Healthy() {
		t.Fatal("writer error did not close lane")
	}
	if !newLane.Healthy() {
		t.Fatal("writer error closed replacement lane")
	}
	releaseMu.Lock()
	defer releaseMu.Unlock()
	if len(releases) != 2 {
		t.Fatalf("released buffers=%d want=2", len(releases))
	}
	for pointer, count := range releases {
		if count != 1 {
			t.Fatalf("buffer %p released=%d want=1", pointer, count)
		}
	}
}

func TestConnLaneSuccessfulWriteReleasesBufferOnce(t *testing.T) {
	client, server := websocketTestPair(t)
	released := make(chan struct{}, 2)
	lane := NewConnLane(context.Background(), dataLaneClaims(19), client, &PeerEndpoint{dstText: "peer-2"}, make(chan incomingPacket), LaneOptions{
		PingInterval: time.Hour,
		releaseOwned: func(packet ownedPacket) {
			releaseOwnedPacket(packet)
			released <- struct{}{}
		},
	})
	lane.Start()
	if err := lane.EnqueueData([]byte("success")); err != nil {
		t.Fatal(err)
	}
	_ = server.SetReadDeadline(time.Now().Add(time.Second))
	_, reader, err := server.NextReader()
	if err != nil {
		t.Fatal(err)
	}
	if err := readTLVBatch(reader, maxTLVPacketSize, func([]byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("successful write did not release buffer")
	}
	if err := lane.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-released:
		t.Fatal("successful write released buffer twice")
	case <-time.After(10 * time.Millisecond):
	}
}

func TestConnLaneCloseIsIdempotentAndReleasesActiveOwnership(t *testing.T) {
	client, _ := websocketTestPair(t)
	var releaseMu sync.Mutex
	releases := make(map[*byte]int)
	batchStarted := make(chan struct{})
	neverFlush := make(chan time.Time)
	writerEntered := make(chan struct{})
	finishWriter := make(chan struct{})
	lane := NewConnLane(context.Background(), dataLaneClaims(17), client, &PeerEndpoint{dstText: "peer-2"}, make(chan incomingPacket), LaneOptions{
		MaxBatchBytes: 20,
		PingInterval:  time.Hour,
		releaseOwned: func(packet ownedPacket) {
			releaseMu.Lock()
			releases[&packet.data[:1][0]]++
			releaseMu.Unlock()
			releaseOwnedPacket(packet)
		},
		batchStarted: func() { close(batchStarted) },
		newBatchTimer: func(time.Duration) (<-chan time.Time, func()) {
			return neverFlush, func() {}
		},
		nextWriter: func(*websocket.Conn) (io.WriteCloser, error) {
			close(writerEntered)
			<-finishWriter
			return nil, errors.New("close writer")
		},
	})
	lane.Start()
	if err := lane.EnqueueData([]byte("1234567890")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-batchStarted:
	case <-time.After(time.Second):
		t.Fatal("first packet did not enter aggregation")
	}
	if err := lane.EnqueueData([]byte("abcdefghij")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-writerEntered:
	case <-time.After(time.Second):
		t.Fatal("writer did not retain batch and pending")
	}
	if err := lane.EnqueueData([]byte("queued-data")); err != nil {
		t.Fatal(err)
	}
	if err := lane.EnqueueControl([]byte("queued-control")); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var closers conc.WaitGroup
	for i := 0; i < 2; i++ {
		closers.Go(func() { results <- lane.Close() })
	}
	select {
	case err := <-results:
		t.Fatalf("Close returned before in-flight writer exited: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(finishWriter)
	for i := 0; i < 2; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("concurrent Close did not wait for workers")
		}
	}
	closers.Wait()
	releaseMu.Lock()
	defer releaseMu.Unlock()
	if len(releases) != 4 {
		t.Fatalf("released buffers=%d want=4", len(releases))
	}
	for pointer, count := range releases {
		if count != 1 {
			t.Fatalf("buffer %p released=%d want=1", pointer, count)
		}
	}
}

func TestConnLaneHeartbeatClosesHalfOpenPeer(t *testing.T) {
	client, _ := websocketTestPair(t) // peer never reads, so it never processes ping or returns pong
	lane := NewConnLane(context.Background(), dataLaneClaims(18), client, &PeerEndpoint{dstText: "peer-2"}, make(chan incomingPacket), LaneOptions{
		PingInterval: 20 * time.Millisecond,
		PongWait:     70 * time.Millisecond,
	})
	lane.Start()
	deadline := time.Now().Add(500 * time.Millisecond)
	for lane.Healthy() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if lane.Healthy() {
		t.Fatal("half-open peer remained healthy past pong wait")
	}
	closed := make(chan struct{})
	go func() {
		_ = lane.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close did not wait for workers to exit")
	}
}

func TestConnLaneWatchdogClosesWhileReaderBlocksOnIncoming(t *testing.T) {
	client, server := websocketTestPair(t)
	lane := NewConnLane(context.Background(), dataLaneClaims(21), client, &PeerEndpoint{dstText: "peer-2"}, make(chan incomingPacket), LaneOptions{
		PingInterval: 20 * time.Millisecond,
		PongWait:     70 * time.Millisecond,
	})
	lane.Start()
	initialActivity := lane.lastActivity.Load()
	time.Sleep(5 * time.Millisecond)
	writer, err := server.NextWriter(websocket.BinaryMessage)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeTLVBatch(writer, [][]byte{[]byte("blocks-on-delivery")}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for lane.lastActivity.Load() == initialActivity && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if lane.lastActivity.Load() == initialActivity {
		t.Fatal("reader never observed frame before blocking on incoming")
	}
	for lane.Healthy() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if lane.Healthy() {
		t.Fatal("watchdog did not close lane blocked on incoming delivery")
	}
	closed := make(chan struct{})
	var closer conc.WaitGroup
	closer.Go(func() {
		_ = lane.Close()
		close(closed)
	})
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close blocked after watchdog shutdown")
	}
	closer.Wait()
}

func TestConnLaneReadActivityRenewsDeadline(t *testing.T) {
	client, server := websocketTestPair(t)
	incoming := make(chan incomingPacket, 16)
	lane := NewConnLane(context.Background(), dataLaneClaims(20), client, &PeerEndpoint{dstText: "peer-2"}, incoming, LaneOptions{
		PingInterval: 20 * time.Millisecond,
		PongWait:     70 * time.Millisecond,
	})
	lane.Start()
	t.Cleanup(func() { _ = lane.Close() })
	for i := 0; i < 5; i++ {
		writer, err := server.NextWriter(websocket.BinaryMessage)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writeTLVBatch(writer, [][]byte{[]byte("activity")}); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-incoming:
		case <-time.After(time.Second):
			t.Fatal("activity packet not delivered")
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !lane.Healthy() {
		t.Fatal("valid read activity did not renew deadline")
	}
	deadline := time.Now().Add(300 * time.Millisecond)
	for lane.Healthy() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if lane.Healthy() {
		t.Fatal("lane remained healthy after read activity stopped")
	}
}

func TestConnLaneReaderDeliversLogicalEndpoint(t *testing.T) {
	client, server := websocketTestPair(t)
	endpoint := &PeerEndpoint{dstText: "stable-peer"}
	incoming := make(chan incomingPacket, 1)
	lane := NewConnLane(context.Background(), dataLaneClaims(11), client, endpoint, incoming, LaneOptions{PingInterval: time.Hour})
	lane.Start()
	t.Cleanup(func() { _ = lane.Close() })
	writer, err := server.NextWriter(websocket.BinaryMessage)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeTLVBatch(writer, [][]byte{[]byte("payload")}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case packet := <-incoming:
		if packet.endpoint != endpoint || string(packet.payload) != "payload" {
			t.Fatalf("incoming = endpoint %p payload %q", packet.endpoint, packet.payload)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for incoming packet")
	}
}

func TestConnLaneFailureIsLocalToLane(t *testing.T) {
	oldClient, oldServer := websocketTestPair(t)
	newClient, _ := websocketTestPair(t)
	endpoint := &PeerEndpoint{dstText: "stable-peer"}
	oldLane := NewConnLane(context.Background(), dataLaneClaims(1), oldClient, endpoint, make(chan incomingPacket), LaneOptions{PingInterval: time.Hour})
	newLane := NewConnLane(context.Background(), dataLaneClaims(2), newClient, endpoint, make(chan incomingPacket), LaneOptions{PingInterval: time.Hour})
	oldLane.Start()
	newLane.Start()
	t.Cleanup(func() { _ = oldLane.Close(); _ = newLane.Close() })
	_ = oldServer.Close()

	deadline := time.Now().Add(time.Second)
	for oldLane.Healthy() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if oldLane.Healthy() {
		t.Fatal("old lane stayed healthy after read error")
	}
	if !newLane.Healthy() {
		t.Fatal("old lane error closed replacement lane")
	}
}

func websocketTestPair(t *testing.T) (*websocket.Conn, *websocket.Conn) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err == nil {
			accepted <- conn
		}
	}))
	t.Cleanup(server.Close)
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	peer := <-accepted
	t.Cleanup(func() { _ = client.Close(); _ = peer.Close() })
	return client, peer
}

func dataLaneClaims(session uint64) *pb.WSTransAuthClaims {
	return &pb.WSTransAuthClaims{Lane: pb.WSTransLane_WS_TRANS_LANE_DATA, Slot: 0, SessionId: session}
}

func priorityLaneClaims(session uint64) *pb.WSTransAuthClaims {
	return &pb.WSTransAuthClaims{Lane: pb.WSTransLane_WS_TRANS_LANE_PRIORITY, Slot: 0, SessionId: session}
}

// 边界：ping 周期必须短于 pong 等待，write 超时为正（否则心跳形同虚设）。
func TestHeartbeatParams_PingBeforePong(t *testing.T) {
	if !(defaultWSPingPeriod < defaultWSPongWait) {
		t.Fatalf("ping period (%v) must be < pong wait (%v)", defaultWSPingPeriod, defaultWSPongWait)
	}
	if defaultWSWriteWait <= 0 {
		t.Fatalf("write wait must be positive, got %v", defaultWSWriteWait)
	}
}

// 成功路径：会 pong 的健康对端，连接应存活远超 pongWait（防止修复过激误杀健康连接）。
func TestHeartbeat_HealthyPeerStaysConnected(t *testing.T) {
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(wr http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(wr, r, nil)
		if err != nil {
			return
		}
		for { // 持续读取：gorilla 在 read 期间自动回 pong，保持连接存活
			if _, _, err := c.NextReader(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	bind := newTestWSBind()
	bind.pongWait, bind.pingPeriod, bind.writeWait = 200*time.Millisecond, 50*time.Millisecond, 100*time.Millisecond
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	defer bind.Close()

	rawURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	replaceTestTargets(t, bind, testPeerTarget(t, 2, rawURL))
	ep, err := bind.ParseEndpoint(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	wsEp := ep.(*PeerEndpoint)

	connected := false
	for i := 0; i < 100; i++ {
		_ = bind.Send([][]byte{wgPacket(1, 148)}, ep)
		if endpointConnected(wsEp) {
			connected = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !connected {
		t.Fatal("never connected to healthy server")
	}

	time.Sleep(3 * bind.pongWait)
	if !endpointConnected(wsEp) {
		t.Fatal("healthy peer should stay connected")
	}
}

// 核心缺陷：半开对端（升级后 park，不读不 pong）应被心跳/read deadline 检测并关闭，
// PeerConnPool 的 lane worker 独立重连使 Reconnects 多次递增；若无心跳，首个连接永不死，Reconnects 停在 1。
func TestHeartbeat_HalfOpenPeerDetectedAndRedialed(t *testing.T) {
	done := make(chan struct{})
	var priorityDials atomic.Int32
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(wr http.ResponseWriter, r *http.Request) {
		claims := decodeRecordedClaims(r.Header.Get(WSTransAuthHeader))
		if claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_PRIORITY {
			priorityDials.Add(1)
		}
		c, err := up.Upgrade(wr, r, nil)
		if err != nil {
			return
		}
		_ = c
		<-done // park：不读不 pong（半开），测试结束时释放
	}))
	defer srv.Close()
	defer close(done) // LIFO：先释放 park 的 handler，再 srv.Close()

	bind := newTestWSBind()
	bind.pongWait, bind.pingPeriod, bind.writeWait = 150*time.Millisecond, 50*time.Millisecond, 100*time.Millisecond
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	defer bind.Close()

	rawURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	replaceTestTargets(t, bind, testPeerTarget(t, 2, rawURL))
	ep, err := bind.ParseEndpoint(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = bind.Send([][]byte{wgPacket(1, 148)}, ep)
	deadline := time.Now().Add(3 * time.Second)
	for priorityDials.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := priorityDials.Load(); got < 2 {
		t.Fatalf("expected heartbeat-driven priority redial, got %d priority dials", got)
	}
	if bind.Stats().Reconnects == 0 {
		t.Fatal("priority reconnect was not counted")
	}
}

// 回归：wireguard-go 会在每次 UAPI peer 更新（含无实质变化的churn，约每 30s 一次）时
// 对同一 peer 的 endpoint 字符串重新调用 ParseEndpoint。修复前每次调用都会 new 一个
// PeerEndpoint 并塞进 clientEps，从不清理，导致该 map 无界增长。
// 同一 URL 重复解析必须复用同一个 PeerEndpoint 且不增长 clientEps。
func TestParseEndpoint_DedupesByURL(t *testing.T) {
	bind := newTestWSBind()
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	defer bind.Close()

	const rawURL = "ws://127.0.0.1:1/some/path"
	replaceTestTargets(t, bind, testPeerTarget(t, 2, rawURL))

	ep1, err := bind.ParseEndpoint(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	ep2, err := bind.ParseEndpoint(rawURL)
	if err != nil {
		t.Fatal(err)
	}

	if ep1 != ep2 {
		t.Fatalf("expected ParseEndpoint to return the same PeerEndpoint for the same URL, got %p != %p", ep1, ep2)
	}

	bind.clientEpsMu.Lock()
	n := len(bind.clientEps)
	bind.clientEpsMu.Unlock()
	if n != 1 {
		t.Fatalf("expected clientEps to have exactly 1 entry after 2 ParseEndpoint calls with the same URL, got %d", n)
	}
}

// 发布新 peer target generation 并提交后，被删除 target 的 endpoint 必须立即清理，
// 仍在新 generation 中的 endpoint 保持连接。
func TestReplacePeerTargets_PrunesRemovedEndpoints(t *testing.T) {
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(wr http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(wr, r, nil)
		if err != nil {
			return
		}
		for { // 持续读取：gorilla 在 read 期间自动回 pong，保持连接存活
			if _, _, err := c.NextReader(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	bind := newTestWSBind()
	bind.pongWait, bind.pingPeriod, bind.writeWait = 2*time.Second, 30*time.Millisecond, 100*time.Millisecond
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	defer bind.Close()

	base := "ws" + strings.TrimPrefix(srv.URL, "http")
	staleURL := base + "/stale"
	freshURL := base + "/fresh"
	staleTarget := testPeerTarget(t, 2, staleURL)
	freshTarget := testPeerTarget(t, 3, freshURL)
	replaceTestTargets(t, bind, staleTarget, freshTarget)

	staleEpAny, err := bind.ParseEndpoint(staleURL)
	if err != nil {
		t.Fatal(err)
	}
	staleEp := staleEpAny.(*PeerEndpoint)
	freshEpAny, err := bind.ParseEndpoint(freshURL)
	if err != nil {
		t.Fatal(err)
	}
	freshEp := freshEpAny.(*PeerEndpoint)

	connected := endpointConnected

	// 触发两者各自建立一次真实连接，轮询直到都连上。
	for i := 0; i < 200 && !(connected(staleEp) && connected(freshEp)); i++ {
		_ = bind.Send([][]byte{wgPacket(1, 148)}, staleEp)
		_ = bind.Send([][]byte{wgPacket(1, 148)}, freshEp)
		time.Sleep(10 * time.Millisecond)
	}
	if !connected(staleEp) || !connected(freshEp) {
		t.Fatal("both endpoints should have connected before the staleness test begins")
	}

	previous, err := bind.ReplacePeerTargets([]PeerTarget{freshTarget})
	if err != nil {
		t.Fatal(err)
	}
	bind.CommitPeerTargets(previous)

	bind.clientEpsMu.Lock()
	_, staleStillThere := bind.clientEps[targetEndpointKey(staleTarget)]
	_, freshStillThere := bind.clientEps[targetEndpointKey(freshTarget)]
	bind.clientEpsMu.Unlock()

	if staleStillThere {
		t.Fatal("stale endpoint (not refreshed via ParseEndpoint) should have been pruned from clientEps")
	}
	if !freshStillThere {
		t.Fatal("repeatedly refreshed endpoint should NOT be pruned from clientEps")
	}
	if connected(staleEp) {
		t.Fatal("pruned stale endpoint's connection should have been closed")
	}
	if !connected(freshEp) {
		t.Fatal("refreshed endpoint's connection should remain connected")
	}
}

func endpointConnected(ep *PeerEndpoint) bool {
	pool := ep.currentPool()
	if pool == nil {
		return false
	}
	pool.mu.Lock()
	defer pool.mu.Unlock()
	return pool.priority != nil && pool.priority.Healthy()
}
