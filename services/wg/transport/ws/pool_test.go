package ws

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/gorilla/websocket"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"google.golang.org/protobuf/proto"
)

func TestPeerConnPoolConstructsWithoutDialing(t *testing.T) {
	pool, dialer := newPoolFixture(t)
	defer pool.Close()
	if got := dialer.callCount(); got != 0 {
		t.Fatalf("constructor dialed %d times", got)
	}
	if pool.sessionID != 0 {
		t.Fatal("constructor generated a session eagerly")
	}
}

func TestSelectDataLaneUsesQueueBytesStickinessAndHealth(t *testing.T) {
	pool, _ := newPoolFixture(t)
	defer pool.Close()
	for i := range pool.data {
		pool.data[i] = fakeHealthyLane(100 + i*100)
	}
	pool.lastData = 2
	if got := pool.selectDataLane(1420); got != pool.data[2] {
		t.Fatal("MTU-sized difference should retain last lane")
	}
	pool.data[2].dataQ = queueWithBytes(t, 200)
	if got := pool.selectDataLane(100); got != pool.data[2] {
		t.Fatal("stickiness equality should retain last lane")
	}
	pool.data[2].dataQ = queueWithBytes(t, 201)
	if got := pool.selectDataLane(100); got != pool.data[0] {
		t.Fatal("stickiness must use packet capacity, not fixed MTU")
	}
	pool.data[2].dataQ = queueWithBytes(t, 1521)
	if got := pool.selectDataLane(1420); got != pool.data[0] {
		t.Fatal("queue beyond stickiness should switch to least queued lane")
	}
	pool.data[0].healthy.Store(false)
	if got := pool.selectDataLane(1420); got != pool.data[1] {
		t.Fatal("unhealthy least-queued lane was not excluded")
	}
	pool.lastData = -1
	pool.data[1].dataQ = queueWithBytes(t, 200)
	pool.data[3].dataQ = queueWithBytes(t, 200)
	if got := pool.selectDataLane(1420); got != pool.data[1] {
		t.Fatal("equal queues must select the lowest stable slot")
	}
}

func TestPeerConnPoolSendDeepCopiesAndSeparatesFallbackFromControl(t *testing.T) {
	pool, _ := newPoolFixture(t)
	defer pool.Close()
	data := wgPacket(4, 64)
	control := wgPacket(1, 148)
	if err := pool.Send([][]byte{data, control}); err != nil {
		t.Fatal(err)
	}
	data[8] = 99
	control[8] = 88
	gotData, ok := pool.fallbackQ.Pop()
	if !ok || gotData[8] != 0 {
		t.Fatal("fallback data retained caller buffer")
	}
	gotControl, ok := pool.controlQ.Pop()
	if !ok || gotControl[8] != 0 {
		t.Fatal("control retained caller buffer or shared fallback queue")
	}
}

func TestPeerConnPoolSendReportsInvalidBatchIndex(t *testing.T) {
	pool, _ := newPoolFixture(t)
	defer pool.Close()
	err := pool.Send([][]byte{wgPacket(1, 148), make([]byte, 3)})
	if err == nil || err.Error() != "classify websocket transport packet at batch index 1: packet is shorter than WireGuard message type" {
		t.Fatalf("unexpected error: %v", err)
	}
	if pool.controlQ.QueuedBytes() != 0 {
		t.Fatal("invalid batch partially enqueued its first packet")
	}
	tooLarge := wgPacket(4, maxTLVPacketSize+1)
	if err := pool.Send([][]byte{tooLarge}); err == nil {
		t.Fatal("65536-byte packet unexpectedly accepted")
	}
	if err := pool.Send(nil); err != nil {
		t.Fatalf("empty batch: %v", err)
	}
}

func TestPeerConnPoolLazySessionGenerationFailureIsAtomic(t *testing.T) {
	pool, dialer := newPoolFixture(t)
	defer pool.Close()
	pool.random = errorReader{}
	if err := pool.Send(nil); err != nil {
		t.Fatal(err)
	}
	if pool.sessionID != 0 {
		t.Fatal("empty send generated session")
	}
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err == nil {
		t.Fatal("random failure unexpectedly succeeded")
	}
	if pool.sessionID != 0 || pool.controlQ.QueuedBytes() != 0 || dialer.callCount() != 0 {
		t.Fatal("random failure mutated pool or dialed")
	}
	pool.random = bytes.NewReader([]byte{1, 2, 3, 4, 5, 6, 7, 8})
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	if pool.sessionID == 0 {
		t.Fatal("first valid send did not generate session")
	}
}

func TestPeerConnPoolFallbackDropsOldestAndTracksStats(t *testing.T) {
	pool, _ := newPoolFixture(t)
	defer pool.Close()
	first, second := wgPacket(4, 40000), wgPacket(4, 40001)
	first[10], second[10] = 1, 2
	if err := pool.Send([][]byte{first, second, wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	got, ok := pool.fallbackQ.Pop()
	if !ok || got[10] != 2 {
		t.Fatal("fallback did not preserve newest packet")
	}
	if pool.fallbackDrops.Packets != 1 || pool.fallbackDrops.Bytes != uint64(len(first)) {
		t.Fatalf("drops = %+v", pool.fallbackDrops)
	}
	if pool.controlQ.QueuedBytes() != 148 {
		t.Fatal("fallback pressure affected control queue")
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("injected random failure") }

func TestPeerConnPoolTargetReplaceRollbackAndCommit(t *testing.T) {
	bind := newTestWSBind()
	defer bind.Close()
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	oldTarget := testPeerTarget(t, 2, "ws://old.example/ws")
	newTarget := testPeerTarget(t, 2, "ws://new.example/ws")
	replaceTestTargets(t, bind, oldTarget)
	oldAny, err := bind.ParseEndpoint(oldTarget.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	oldEndpoint := oldAny.(*PeerEndpoint)
	previous, err := bind.ReplacePeerTargets([]PeerTarget{newTarget})
	if err != nil {
		t.Fatal(err)
	}
	newAny, err := bind.ParseEndpoint(newTarget.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	newEndpoint := newAny.(*PeerEndpoint)
	newPool := newEndpoint.currentPool()
	oldPool := oldEndpoint.currentPool()
	if _, err := newPool.controlQ.EnqueueCopy(wgPacket(1, 148)); err != nil {
		t.Fatal(err)
	}
	bind.RestorePeerTargets(previous)
	if !poolClosed(newPool) {
		t.Fatal("rollback did not close staged endpoint pool")
	}
	if poolClosed(oldPool) {
		t.Fatal("rollback closed restored endpoint pool")
	}
	if _, err := newPool.controlQ.EnqueueCopy(wgPacket(1, 148)); err == nil {
		t.Fatal("rollback left staged pool queues open")
	}
	if _, err := oldPool.controlQ.EnqueueCopy(wgPacket(1, 148)); err != nil {
		t.Fatalf("rollback affected restored pool: %v", err)
	}

	previous, err = bind.ReplacePeerTargets([]PeerTarget{newTarget})
	if err != nil {
		t.Fatal(err)
	}
	bind.CommitPeerTargets(previous)
	if !poolClosed(oldPool) {
		t.Fatal("commit did not close replaced endpoint pool")
	}
	if _, err := oldPool.controlQ.EnqueueCopy(wgPacket(1, 148)); err == nil {
		t.Fatal("commit left old pool queues open")
	}
}

func TestActiveDialUsesOneSessionFreshNonceAndCorrectClaims(t *testing.T) {
	pool, dialer := newPoolFixture(t)
	defer pool.Close()
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	calls := dialer.waitCalls(t, 5)
	if calls[0].claims.GetLane() != pb.WSTransLane_WS_TRANS_LANE_PRIORITY || calls[0].claims.GetSlot() != 0 {
		t.Fatalf("first dial claims = %+v", calls[0].claims)
	}
	seenSlots := map[uint32]bool{}
	nonces := map[string]bool{}
	for _, call := range calls {
		if call.claims.GetSessionId() != pool.sessionID || call.claims.GetSessionId() == 0 {
			t.Fatalf("unexpected session %d", call.claims.GetSessionId())
		}
		if n := string(call.claims.GetNonce()); nonces[n] {
			t.Fatal("dial attempts reused nonce")
		} else {
			nonces[n] = true
		}
		if call.targetURL != pool.target.DialURL.String() {
			t.Fatalf("target URL=%q want=%q", call.targetURL, pool.target.DialURL.String())
		}
		if len(call.header) != 1 || call.header.Get(WSTransAuthHeader) == "" {
			t.Fatalf("unexpected auth headers: %#v", call.header)
		}
		if call.claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_DATA {
			seenSlots[call.claims.GetSlot()] = true
		}
	}
	for slot := uint32(0); slot < dataLaneCount; slot++ {
		if !seenSlots[slot] {
			t.Fatalf("data slot %d was not dialed", slot)
		}
	}
}

func TestActiveDialReconnectsPriorityAndDataWithStats(t *testing.T) {
	pool, dialer := newPoolFixture(t)
	pool.backoff = func(int) time.Duration { return 0 }
	var active, reconnects atomic.Int32
	pool.observer.active = func(delta int32) { active.Add(delta) }
	pool.observer.reconnect = func() { reconnects.Add(1) }
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	dialer.waitCalls(t, 5)
	deadline := time.Now().Add(time.Second)
	var priority, data *ConnLane
	for time.Now().Before(deadline) {
		pool.mu.Lock()
		priority, data = pool.priority, pool.data[2]
		pool.mu.Unlock()
		if priority != nil && data != nil && priority.Healthy() && data.Healthy() {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if priority == nil || data == nil {
		t.Fatal("initial lanes were not installed")
	}
	_ = priority.conn.Close()
	_ = data.conn.Close()
	calls := dialer.waitCalls(t, 7)
	deadline = time.Now().Add(time.Second)
	for (active.Load() != 5 || reconnects.Load() != 2) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if reconnects.Load() != 2 || active.Load() != 5 {
		t.Fatalf("active=%d reconnects=%d", active.Load(), reconnects.Load())
	}
	priorityCalls, dataCalls := 0, 0
	for _, call := range calls {
		if call.claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_PRIORITY {
			priorityCalls++
		}
		if call.claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_DATA && call.claims.GetSlot() == 2 {
			dataCalls++
		}
	}
	if priorityCalls != 2 || dataCalls != 2 {
		t.Fatalf("priority calls=%d data slot2 calls=%d", priorityCalls, dataCalls)
	}
	nonces := map[string]bool{}
	for _, call := range calls {
		if call.claims.GetSessionId() != pool.sessionID || call.claims.GetSessionId() == 0 {
			t.Fatal("reconnect changed session")
		}
		nonce := string(call.claims.GetNonce())
		if nonces[nonce] {
			t.Fatal("reconnect reused nonce")
		}
		nonces[nonce] = true
		if call.targetURL != pool.target.DialURL.String() || len(call.header) != 1 {
			t.Fatal("reconnect changed URL or auth header contract")
		}
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if active.Load() != 0 {
		t.Fatalf("active after Close=%d", active.Load())
	}
}

func TestPeerConnPoolDialFailureObserver(t *testing.T) {
	pool, _ := newPoolFixture(t)
	dialer := &failingLaneDialer{called: make(chan struct{}, 1)}
	pool.dialer = dialer
	pool.backoff = func(int) time.Duration { return time.Hour }
	var failures atomic.Int32
	pool.observer.dialFailure = func() { failures.Add(1) }
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	<-dialer.called
	deadline := time.Now().Add(time.Second)
	for failures.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if failures.Load() != 1 {
		t.Fatalf("dial failures=%d want1", failures.Load())
	}
}

type failingLaneDialer struct{ called chan struct{} }

func (d *failingLaneDialer) DialLane(context.Context, PeerTarget, http.Header) (*websocket.Conn, error) {
	d.called <- struct{}{}
	return nil, errors.New("injected dial failure")
}

func TestActiveDialStartsOnlyOnePriorityAttemptWhileBlocked(t *testing.T) {
	privateKey, _ := wgtypes.GeneratePrivateKey()
	peerKey, _ := wgtypes.GeneratePrivateKey()
	identity := TransportIdentity{NetworkID: 1, WireGuardID: 1, PrivateKey: privateKey}
	target := PeerTarget{PeerID: 2, PublicKey: peerKey.PublicKey(), DialURL: mustURL(t, "ws://peer.example/ws")}
	dialer := &blockingLaneDialer{started: make(chan struct{}, 8)}
	endpoint := &PeerEndpoint{peerID: 2, dstText: target.DialURL.String()}
	pool, err := NewPeerConnPool(context.Background(), endpoint, identity, target, NewAuthenticator(identity, nil, nil, nil), dialer, make(chan incomingPacket, 1))
	if err != nil {
		t.Fatal(err)
	}
	endpoint.pool = pool
	for i := 0; i < 20; i++ {
		if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-dialer.started:
	case <-time.After(time.Second):
		t.Fatal("priority dial did not start")
	}
	time.Sleep(20 * time.Millisecond)
	if got := dialer.calls.Load(); got != 1 {
		t.Fatalf("concurrent sends started %d priority dials", got)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestActiveDialCloseCancelsAndWaitsForDialer(t *testing.T) {
	privateKey, _ := wgtypes.GeneratePrivateKey()
	peerKey, _ := wgtypes.GeneratePrivateKey()
	identity := TransportIdentity{NetworkID: 1, WireGuardID: 1, PrivateKey: privateKey}
	target := PeerTarget{PeerID: 2, PublicKey: peerKey.PublicKey(), DialURL: mustURL(t, "ws://peer.example/ws")}
	dialer := &blockingLaneDialer{started: make(chan struct{}, 1), exited: make(chan struct{})}
	endpoint := &PeerEndpoint{peerID: 2, dstText: target.DialURL.String()}
	pool, err := NewPeerConnPool(context.Background(), endpoint, identity, target, NewAuthenticator(identity, nil, nil, nil), dialer, make(chan incomingPacket, 1))
	if err != nil {
		t.Fatal(err)
	}
	endpoint.pool = pool
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	<-dialer.started
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-dialer.exited:
	default:
		t.Fatal("Close returned before dialer exited")
	}
}

func TestPeerConnPoolConcurrentCloseWaitsAndClosesLateDial(t *testing.T) {
	privateKey, _ := wgtypes.GeneratePrivateKey()
	peerKey, _ := wgtypes.GeneratePrivateKey()
	identity := TransportIdentity{NetworkID: 1, WireGuardID: 1, PrivateKey: privateKey}
	target := PeerTarget{PeerID: 2, PublicKey: peerKey.PublicKey(), DialURL: mustURL(t, "ws://peer.example/ws")}
	client, server := websocketTestPair(t)
	dialer := &lateLaneDialer{started: make(chan struct{}), release: make(chan struct{}), conn: client}
	endpoint := &PeerEndpoint{peerID: 2, dstText: target.DialURL.String()}
	pool, err := NewPeerConnPool(context.Background(), endpoint, identity, target, NewAuthenticator(identity, nil, nil, nil), dialer, make(chan incomingPacket, 1))
	if err != nil {
		t.Fatal(err)
	}
	endpoint.pool = pool
	var releases atomic.Int32
	pool.controlQ.releaseOwned = func(packet ownedPacket) { releases.Add(1); releaseOwnedPacket(packet) }
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	<-dialer.started
	returned := make(chan struct{}, 8)
	for i := 0; i < 8; i++ {
		go func() { _ = pool.Close(); returned <- struct{}{} }()
	}
	select {
	case <-returned:
		t.Fatal("Close returned before in-flight dial completed")
	case <-time.After(20 * time.Millisecond):
	}
	close(dialer.release)
	for i := 0; i < 8; i++ {
		select {
		case <-returned:
		case <-time.After(time.Second):
			t.Fatal("concurrent Close did not return")
		}
	}
	if releases.Load() != 1 {
		t.Fatalf("persistent queue releases=%d want1", releases.Load())
	}
	_ = server.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := server.NextReader(); err == nil {
		t.Fatal("late dial connection remained open")
	}
}

func TestPeerConnPoolPriorityQueuesSurvivePhysicalLaneClose(t *testing.T) {
	pool, _ := newPoolFixture(t)
	defer pool.Close()
	client, server := websocketTestPair(t)
	lane := NewConnLane(context.Background(), priorityLaneClaims(1), client, pool.endpoint, make(chan incomingPacket, 1), LaneOptions{controlQ: pool.controlQ, dataQ: pool.fallbackQ, PingInterval: time.Hour})
	lane.Start()
	_ = lane.Close()
	control, data := wgPacket(1, 148), wgPacket(4, 64)
	if _, err := pool.controlQ.EnqueueCopy(control); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.fallbackQ.EnqueueCopy(data); err != nil {
		t.Fatal(err)
	}
	client2, server2 := websocketTestPair(t)
	lane2 := NewConnLane(context.Background(), priorityLaneClaims(1), client2, pool.endpoint, make(chan incomingPacket, 1), LaneOptions{controlQ: pool.controlQ, dataQ: pool.fallbackQ, PingInterval: time.Hour})
	lane2.Start()
	defer lane2.Close()
	_ = server2.SetReadDeadline(time.Now().Add(time.Second))
	_, reader, err := server2.NextReader()
	if err != nil {
		t.Fatal(err)
	}
	var got [][]byte
	if err := readTLVBatch(reader, maxTLVPacketSize, func(packet []byte) error { got = append(got, packet); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || binary.LittleEndian.Uint32(got[0]) != 1 {
		t.Fatal("reconnected priority lane did not send control first")
	}
	_ = server.Close()
}

func TestPeerConnPoolIncomingPrioritySuppressesActiveDialUntilItCloses(t *testing.T) {
	pool, dialer := newPoolFixture(t)
	defer pool.Close()
	client, server := websocketTestPair(t)
	defer client.Close()
	lane, old, err := pool.swapIncomingLane(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41), server, pool.laneOpts)
	if err != nil || old != nil {
		t.Fatalf("install incoming priority: old=%v err=%v", old, err)
	}
	lane.Start()
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if got := dialer.priorityCallCount(); got != 0 {
		t.Fatalf("healthy incoming priority triggered %d reverse dials", got)
	}
	if err := lane.Close(); err != nil {
		t.Fatal(err)
	}
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	dialer.waitPriorityCalls(t, 1)
}

func TestPeerConnPoolOutgoingLoopStopsAfterIncomingReplacement(t *testing.T) {
	pool, dialer := newPoolFixture(t)
	defer pool.Close()
	pool.backoff = func(int) time.Duration { return 5 * time.Millisecond }
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	dialer.waitPriorityCalls(t, 1)
	deadline := time.Now().Add(time.Second)
	for {
		pool.mu.Lock()
		outgoing := pool.priority
		pool.mu.Unlock()
		if outgoing != nil && outgoing.Healthy() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("outgoing priority did not become healthy")
		}
		time.Sleep(time.Millisecond)
	}
	client, server := websocketTestPair(t)
	defer client.Close()
	incoming, replaced, err := pool.swapIncomingLane(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, pool.session()), server, pool.laneOpts)
	if err != nil {
		t.Fatal(err)
	}
	incoming.Start()
	if replaced != nil {
		_ = replaced.Close()
	}
	deadline = time.Now().Add(time.Second)
	for {
		pool.mu.Lock()
		dialing := pool.dialing[0]
		pool.mu.Unlock()
		if !dialing {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("old priority dial loop did not exit")
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)
	if got := dialer.priorityCallCount(); got != 1 {
		t.Fatalf("old outgoing loop redialed over incoming priority: calls=%d", got)
	}
}

func TestPeerConnPoolInFlightOutgoingCannotOverwriteClosedIncomingReplacement(t *testing.T) {
	pool, _ := newPoolFixture(t)
	defer pool.Close()
	dialClient, dialServer := websocketTestPair(t)
	defer dialServer.Close()
	dialer := &gatedSuccessfulLaneDialer{started: make(chan struct{}), release: make(chan struct{}), conn: dialClient}
	pool.dialer = dialer
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	<-dialer.started
	incomingClient, incomingServer := websocketTestPair(t)
	defer incomingClient.Close()
	incoming, replaced, err := pool.swapIncomingLane(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, pool.session()), incomingServer, pool.laneOpts)
	if err != nil {
		t.Fatal(err)
	}
	incoming.Start()
	if replaced != nil {
		_ = replaced.Close()
	}
	if err := incoming.Close(); err != nil {
		t.Fatal(err)
	}
	close(dialer.release)
	deadline := time.Now().Add(time.Second)
	for {
		pool.mu.Lock()
		dialing, current := pool.dialing[0], pool.priority
		pool.mu.Unlock()
		if !dialing {
			if current != incoming {
				t.Fatal("stale in-flight outgoing dial overwrote incoming replacement")
			}
			break
		}
		if time.Now().After(deadline) {
			pool.cancel()
			t.Fatal("stale in-flight dial did not exit")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestPeerConnPoolIncomingDataLossRedialsReplacedActiveSlot(t *testing.T) {
	pool, _ := newPoolFixture(t)
	dialer := newScriptedSlotDialer()
	pool.dialer = dialer
	installed := make(chan installedSlotLane, 2)
	pool.laneInstalled = func(index int, lane *ConnLane) { installed <- installedSlotLane{index: index, lane: lane} }
	pool.mu.Lock()
	pool.sessionID = 41
	pool.ensureDialingLocked(1)
	oldDialDone := pool.dialDone[1]
	pool.mu.Unlock()

	firstCall := dialer.nextCall(t)
	assertDataSlotCall(t, firstCall, 0)
	outgoingClient, outgoingServer := websocketTestPair(t)
	firstCall.result <- outgoingClient
	assertInstalledSlot(t, nextInstalled(t, installed), 1)

	incomingClient, incomingServer := websocketTestPair(t)
	incoming, replaced, err := pool.swapIncomingLane(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41), incomingServer, pool.laneOpts)
	if err != nil {
		t.Fatal(err)
	}
	incoming.Start()
	if replaced == nil {
		t.Fatal("incoming data did not replace outgoing slot")
	}
	_ = replaced.Close()
	waitSignal(t, oldDialDone, "old outgoing data dial")
	if err := incoming.Close(); err != nil {
		t.Fatal(err)
	}

	recoveryCall := dialer.nextCall(t)
	assertDataSlotCall(t, recoveryCall, 0)
	recoveryClient, recoveryServer := websocketTestPair(t)
	recoveryCall.result <- recoveryClient
	recoveredInstall := nextInstalled(t, installed)
	assertInstalledSlot(t, recoveredInstall, 1)
	recovered := recoveredInstall.lane
	if recovered == incoming || !recovered.Healthy() || dialer.callCount() != 2 {
		t.Fatalf("recovery lane=%p incoming=%p healthy=%v calls=%d", recovered, incoming, recovered.Healthy(), dialer.callCount())
	}

	_ = pool.Close()
	_ = incomingClient.Close()
	_ = outgoingServer.Close()
	_ = recoveryServer.Close()
}

func TestPeerConnPoolReplacedIncomingDataMonitorDoesNotRedial(t *testing.T) {
	pool, dialer := newPoolFixture(t)
	monitorDone := make(chan uint64, 2)
	pool.incomingMonitorDone = func(_ int, generation uint64) { monitorDone <- generation }
	firstClient, firstServer := websocketTestPair(t)
	first, _, err := pool.swapIncomingLane(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41), firstServer, pool.laneOpts)
	if err != nil {
		t.Fatal(err)
	}
	first.Start()
	secondClient, secondServer := websocketTestPair(t)
	second, replaced, err := pool.swapIncomingLane(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41), secondServer, pool.laneOpts)
	if err != nil {
		t.Fatal(err)
	}
	second.Start()
	if replaced != first {
		t.Fatal("second incoming lane did not replace first")
	}
	_ = replaced.Close()
	waitMonitorDone(t, monitorDone)
	if dialer.callCount() != 0 {
		t.Fatal("stale incoming data monitor triggered a dial")
	}
	_ = pool.Close()
	waitMonitorDone(t, monitorDone)
	if dialer.callCount() != 0 {
		t.Fatal("pool close triggered a data dial")
	}
	_ = firstClient.Close()
	_ = secondClient.Close()
}

func TestPeerConnPoolPassiveIncomingDataMonitorNeverDialsAndCloseWaits(t *testing.T) {
	endpoint := &PeerEndpoint{peerID: 2, dstText: "ws://peer-2"}
	pool, err := newPassivePeerConnPool(context.Background(), endpoint, make(chan incomingPacket, 1))
	if err != nil {
		t.Fatal(err)
	}
	monitorDone := make(chan uint64, 1)
	pool.incomingMonitorDone = func(_ int, generation uint64) { monitorDone <- generation }
	client, server := websocketTestPair(t)
	lane, _, err := pool.swapIncomingLane(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41), server, pool.laneOpts)
	if err != nil {
		t.Fatal(err)
	}
	lane.Start()
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	waitMonitorDone(t, monitorDone)
	pool.mu.Lock()
	dialing := pool.dialing[1]
	pool.mu.Unlock()
	if dialing {
		t.Fatal("passive close started a data dial")
	}
	_ = client.Close()
}

type lateLaneDialer struct {
	started chan struct{}
	release chan struct{}
	conn    *websocket.Conn
}

func (d *lateLaneDialer) DialLane(context.Context, PeerTarget, http.Header) (*websocket.Conn, error) {
	close(d.started)
	<-d.release
	return d.conn, nil
}

func TestActiveDialBackoffSequence(t *testing.T) {
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 30 * time.Second, 30 * time.Second}
	for failures, expected := range want {
		if got := activeDialBackoff(failures); got != expected {
			t.Fatalf("failure %d backoff = %v, want %v", failures, got, expected)
		}
	}
}

type blockingLaneDialer struct {
	calls   atomic.Int32
	started chan struct{}
	exited  chan struct{}
}

type gatedSuccessfulLaneDialer struct {
	started chan struct{}
	release chan struct{}
	conn    *websocket.Conn
	once    sync.Once
}

type scriptedSlotDial struct {
	claims *pb.WSTransAuthClaims
	result chan *websocket.Conn
}

type installedSlotLane struct {
	index int
	lane  *ConnLane
}

type scriptedSlotDialer struct {
	calls chan scriptedSlotDial
	count atomic.Int32
}

func newScriptedSlotDialer() *scriptedSlotDialer {
	return &scriptedSlotDialer{calls: make(chan scriptedSlotDial, 8)}
}

func (d *scriptedSlotDialer) DialLane(ctx context.Context, _ PeerTarget, header http.Header) (*websocket.Conn, error) {
	call := scriptedSlotDial{claims: decodeRecordedClaims(header.Get(WSTransAuthHeader)), result: make(chan *websocket.Conn, 1)}
	d.count.Add(1)
	select {
	case d.calls <- call:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case conn := <-call.result:
		return conn, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (d *scriptedSlotDialer) nextCall(t *testing.T) scriptedSlotDial {
	t.Helper()
	select {
	case call := <-d.calls:
		return call
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for slot dial")
		return scriptedSlotDial{}
	}
}

func (d *scriptedSlotDialer) callCount() int { return int(d.count.Load()) }

func assertDataSlotCall(t *testing.T, call scriptedSlotDial, slot uint32) {
	t.Helper()
	if call.claims.GetLane() != pb.WSTransLane_WS_TRANS_LANE_DATA || call.claims.GetSlot() != slot {
		t.Fatalf("dial claims lane=%s slot=%d", call.claims.GetLane(), call.claims.GetSlot())
	}
}

func assertInstalledSlot(t *testing.T, installed installedSlotLane, index int) {
	t.Helper()
	if installed.index != index || installed.lane == nil {
		t.Fatalf("installed slot=%d lane=%p, want slot=%d", installed.index, installed.lane, index)
	}
}

func nextInstalled(t *testing.T, installed <-chan installedSlotLane) installedSlotLane {
	t.Helper()
	select {
	case event := <-installed:
		return event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for lane installation")
		return installedSlotLane{}
	}
}

func waitMonitorDone(t *testing.T, done <-chan uint64) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for incoming data monitor")
	}
}

func waitSignal(t *testing.T, done <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for %s", name)
	}
}

func (d *gatedSuccessfulLaneDialer) DialLane(ctx context.Context, _ PeerTarget, _ http.Header) (*websocket.Conn, error) {
	d.once.Do(func() { close(d.started) })
	select {
	case <-d.release:
		return d.conn, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (d *blockingLaneDialer) DialLane(ctx context.Context, _ PeerTarget, _ http.Header) (*websocket.Conn, error) {
	d.calls.Add(1)
	d.started <- struct{}{}
	<-ctx.Done()
	if d.exited != nil {
		close(d.exited)
	}
	return nil, ctx.Err()
}

type recordedDial struct {
	claims    *pb.WSTransAuthClaims
	targetURL string
	header    http.Header
}

type recordingLaneDialer struct {
	mu    sync.Mutex
	calls []recordedDial
	wake  chan struct{}
	url   string
}

func (d *recordingLaneDialer) DialLane(_ context.Context, target PeerTarget, header http.Header) (*websocket.Conn, error) {
	claims := decodeRecordedClaims(header.Get(WSTransAuthHeader))
	d.mu.Lock()
	d.calls = append(d.calls, recordedDial{claims: claims, targetURL: target.DialURL.String(), header: header.Clone()})
	d.mu.Unlock()
	select {
	case d.wake <- struct{}{}:
	default:
	}
	client, _, err := websocket.DefaultDialer.Dial(d.url, nil)
	return client, err
}

func (d *recordingLaneDialer) callCount() int { d.mu.Lock(); defer d.mu.Unlock(); return len(d.calls) }
func (d *recordingLaneDialer) priorityCallCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	count := 0
	for _, call := range d.calls {
		if call.claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_PRIORITY {
			count++
		}
	}
	return count
}
func (d *recordingLaneDialer) waitPriorityCalls(t *testing.T, count int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for d.priorityCallCount() < count {
		if time.Now().After(deadline) {
			t.Fatalf("got %d priority calls, want %d", d.priorityCallCount(), count)
		}
		select {
		case <-d.wake:
		case <-time.After(time.Millisecond):
		}
	}
}
func (d *recordingLaneDialer) waitCalls(t *testing.T, count int) []recordedDial {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for d.callCount() < count {
		select {
		case <-d.wake:
		case <-deadline:
			t.Fatalf("got %d dial calls, want %d", d.callCount(), count)
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]recordedDial(nil), d.calls...)
}

func newPoolFixture(t *testing.T) (*PeerConnPool, *recordingLaneDialer) {
	t.Helper()
	privateKey, _ := wgtypes.GeneratePrivateKey()
	peerKey, _ := wgtypes.GeneratePrivateKey()
	identity := TransportIdentity{NetworkID: 1, WireGuardID: 1, PrivateKey: privateKey}
	target := PeerTarget{PeerID: 2, PublicKey: peerKey.PublicKey(), DialURL: &url.URL{Scheme: "ws", Host: "peer.example", Path: "/ws", RawQuery: "tenant=7&mode=x"}}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			for {
				if _, _, err := conn.NextReader(); err != nil {
					return
				}
			}
		}()
	}))
	t.Cleanup(server.Close)
	dialer := &recordingLaneDialer{wake: make(chan struct{}, 16), url: "ws" + strings.TrimPrefix(server.URL, "http")}
	endpoint := &PeerEndpoint{peerID: 2, dstText: target.DialURL.String()}
	pool, err := NewPeerConnPool(context.Background(), endpoint, identity, target, NewAuthenticator(identity, nil, nil, nil), dialer, make(chan incomingPacket, 32))
	if err != nil {
		t.Fatal(err)
	}
	endpoint.pool = pool
	return pool, dialer
}

func fakeHealthyLane(bytes int) *ConnLane {
	lane := &ConnLane{controlQ: NewPacketQueue(controlQueueBytes, 0, nil), dataQ: NewPacketQueue(dataQueueBytes, 0, nil)}
	lane.healthy.Store(true)
	if bytes > 0 {
		_, _ = lane.dataQ.EnqueueCopy(make([]byte, bytes))
	}
	return lane
}

func queueWithBytes(t *testing.T, bytes int) *PacketQueue {
	t.Helper()
	q := NewPacketQueue(dataQueueBytes, 0, nil)
	if bytes > 0 {
		if _, err := q.EnqueueCopy(make([]byte, bytes)); err != nil {
			t.Fatal(err)
		}
	}
	return q
}

func poolClosed(pool *PeerConnPool) bool { pool.mu.Lock(); defer pool.mu.Unlock(); return pool.closed }

func decodeRecordedClaims(encoded string) *pb.WSTransAuthClaims {
	raw, _ := base64.RawURLEncoding.DecodeString(encoded)
	var envelope pb.WSTransAuthEnvelope
	_ = proto.Unmarshal(raw, &envelope)
	var claims pb.WSTransAuthClaims
	_ = proto.Unmarshal(envelope.GetClaims(), &claims)
	return &claims
}

func TestClassifyWireGuardPacket(t *testing.T) {
	tests := []struct {
		name    string
		packet  []byte
		want    packetClass
		wantErr bool
	}{
		{name: "short", packet: make([]byte, 3), wantErr: true},
		{name: "handshake initiation", packet: wgPacket(1, 4), want: packetControl},
		{name: "handshake response", packet: wgPacket(2, 4), want: packetControl},
		{name: "cookie reply", packet: wgPacket(3, 4), want: packetControl},
		{name: "transport too short", packet: wgPacket(4, 31), wantErr: true},
		{name: "keepalive", packet: wgPacket(4, 32), want: packetControl},
		{name: "transport data", packet: wgPacket(4, 33), want: packetData},
		{name: "unknown type", packet: wgPacket(5, 32), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := classifyWireGuardPacket(tt.packet)
			if (err != nil) != tt.wantErr {
				t.Fatalf("classify error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("class = %v, want %v", got, tt.want)
			}
		})
	}
}

func wgPacket(messageType uint32, size int) []byte {
	packet := make([]byte, size)
	if size >= 4 {
		binary.LittleEndian.PutUint32(packet, messageType)
	}
	return packet
}

func TestReconnectBoundProductionWorkerCyclesOneSlot(t *testing.T) {
	factory := newReconnectSocketFactory(t)
	pool, _ := newPoolFixture(t)
	pool.target.DialURL = factory.url()
	dialer := &boundedReconnectDialer{factory: factory, connectedPeers: make(chan *websocket.Conn, 1)}
	pool.dialer = dialer
	pool.backoff = func(int) time.Duration { return 0 }
	pool.sessionID = 41
	pool.laneOpts = LaneOptions{PingInterval: time.Hour, PongWait: time.Hour}
	var reconnects atomic.Uint64
	pool.observer.reconnect = func() { reconnects.Add(1) }
	var active, maxActive atomic.Int32
	pool.observer.active = func(delta int32) {
		current := active.Add(delta)
		for current > maxActive.Load() && !maxActive.CompareAndSwap(maxActive.Load(), current) {
		}
	}
	installed := make(chan *ConnLane, 1)
	pool.laneInstalled = func(_ int, lane *ConnLane) { installed <- lane }
	pool.mu.Lock()
	pool.ensureDialingLocked(4)
	pool.mu.Unlock()

	for i := 0; i < 1000; i++ {
		lane := <-installed
		peer := <-dialer.connectedPeers
		if !lane.Healthy() {
			t.Fatalf("iteration %d installed unhealthy lane", i)
		}
		if err := peer.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := reconnects.Load(); got != 999 {
		t.Fatalf("lane reconnects = %d, want 999", got)
	}
	if dialer.maxConcurrent.Load() != 1 || maxActive.Load() > 1 {
		t.Fatalf("duplicate slot dial/lane: maxDial=%d maxActive=%d", dialer.maxConcurrent.Load(), maxActive.Load())
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	pool.mu.Lock()
	slotsClear := pool.priority == nil
	for _, lane := range pool.data {
		slotsClear = slotsClear && lane == nil
	}
	dialingClear := true
	for _, dialing := range pool.dialing {
		dialingClear = dialingClear && !dialing
	}
	pool.mu.Unlock()
	if !slotsClear || !dialingClear || active.Load() != 0 || dialer.inFlight.Load() != 0 {
		t.Fatalf("Close retained slot/worker/socket state: slots=%v dialing=%v active=%d inFlight=%d", slotsClear, dialingClear, active.Load(), dialer.inFlight.Load())
	}
	if stats, active := pool.runtimeStats(); active || stats != (poolRuntimeStats{}) || pool.controlQ.QueuedBytes() != 0 || pool.fallbackQ.QueuedBytes() != 0 {
		t.Fatalf("closed pool retained runtime resources: active=%v stats=%+v", active, stats)
	}
}

func TestReconnectBoundExpiredQueuePacketIsObserved(t *testing.T) {
	now := time.Unix(100, 0)
	queue := NewPacketQueue(64, time.Second, func() time.Time { return now })
	var observed QueueDropStats
	queue.SetDropObserver(func(drop QueueDropStats) { observed.add(drop) })
	if _, err := queue.EnqueueCopy([]byte("expired")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if _, ok := queue.Pop(); ok {
		t.Fatal("expired packet was returned")
	}
	if observed.Packets != 1 || observed.Bytes != uint64(len("expired")) {
		t.Fatalf("expired drop not observed: %+v", observed)
	}
}

func TestReconnectBoundSessionReplacementAndRetiredCap(t *testing.T) {
	factory := newReconnectSocketFactory(t)
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()
	registry.laneOpts = LaneOptions{PingInterval: time.Hour, PongWait: time.Hour}
	var replacements atomic.Uint64
	registry.sessionReplaced = func() { replacements.Add(1) }

	for session := uint64(1); session <= 1000; session++ {
		claims := &pb.WSTransAuthClaims{SourceWireguardId: endpoint.peerID, Lane: pb.WSTransLane_WS_TRANS_LANE_PRIORITY, SessionId: session}
		reservation, err := registry.Reserve(claims, endpoint)
		if err != nil {
			t.Fatal(err)
		}
		client, peer, err := factory.pair(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := reservation.Commit(client); err != nil {
			_ = client.Close()
			_ = peer.Close()
			t.Fatal(err)
		}
		_ = peer.Close()
	}
	if replacements.Load() != 999 {
		t.Fatalf("session replacements = %d, want 999", replacements.Load())
	}
	registry.mu.Lock()
	retired := len(registry.peers[endpoint.peerID].retired)
	registry.mu.Unlock()
	if retired > defaultMaxRetiredSessions {
		t.Fatalf("retired sessions = %d, want <= %d", retired, defaultMaxRetiredSessions)
	}
}

type reconnectSocketFactory struct {
	server   *httptest.Server
	accepted chan *websocket.Conn
	mu       sync.Mutex
	peers    map[*websocket.Conn]struct{}
}

func newReconnectSocketFactory(t *testing.T) *reconnectSocketFactory {
	t.Helper()
	factory := &reconnectSocketFactory{accepted: make(chan *websocket.Conn, 4), peers: make(map[*websocket.Conn]struct{})}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	factory.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conn, err := upgrader.Upgrade(writer, request, nil)
		if err != nil {
			return
		}
		factory.mu.Lock()
		factory.peers[conn] = struct{}{}
		factory.mu.Unlock()
		factory.accepted <- conn
	}))
	t.Cleanup(func() {
		factory.mu.Lock()
		for peer := range factory.peers {
			_ = peer.Close()
		}
		factory.mu.Unlock()
		factory.server.Close()
	})
	return factory
}

func (f *reconnectSocketFactory) url() *url.URL {
	parsed, err := url.Parse("ws" + strings.TrimPrefix(f.server.URL, "http"))
	if err != nil {
		panic(err)
	}
	return parsed
}

func (f *reconnectSocketFactory) pair(ctx context.Context) (*websocket.Conn, *websocket.Conn, error) {
	client, _, err := websocket.DefaultDialer.DialContext(ctx, f.url().String(), nil)
	if err != nil {
		return nil, nil, err
	}
	select {
	case peer := <-f.accepted:
		return client, peer, nil
	case <-ctx.Done():
		_ = client.Close()
		return nil, nil, ctx.Err()
	}
}

type boundedReconnectDialer struct {
	factory        *reconnectSocketFactory
	inFlight       atomic.Int32
	maxConcurrent  atomic.Int32
	connectedPeers chan *websocket.Conn
}

func (d *boundedReconnectDialer) DialLane(ctx context.Context, _ PeerTarget, _ http.Header) (*websocket.Conn, error) {
	current := d.inFlight.Add(1)
	defer d.inFlight.Add(-1)
	for {
		maximum := d.maxConcurrent.Load()
		if current <= maximum || d.maxConcurrent.CompareAndSwap(maximum, current) {
			break
		}
	}
	client, peer, err := d.factory.pair(ctx)
	if err == nil {
		d.connectedPeers <- peer
	}
	return client, err
}

var _ LaneDialer = (*boundedReconnectDialer)(nil)

func TestReconnectBoundQueueEvictionsAreObserved(t *testing.T) {
	pool, _ := newPoolFixture(t)
	defer pool.Close()
	var packets, bytes atomic.Uint64
	pool.observer.queueDrop = func(drop QueueDropStats) {
		packets.Add(drop.Packets)
		bytes.Add(drop.Bytes)
	}
	packet := wgPacket(4, 32*1024)
	for i := 0; i < 4; i++ {
		if err := pool.enqueue(packet, packetData); err != nil {
			t.Fatal(err)
		}
	}
	if packets.Load() != 2 || bytes.Load() != 64*1024 {
		t.Fatalf("observed drops = %d packets/%d bytes", packets.Load(), bytes.Load())
	}
}

func TestReconnectBoundPoolCloseObservesPersistentAndLaneQueues(t *testing.T) {
	pool, _ := newPoolFixture(t)
	var observed QueueDropStats
	pool.observer.queueDrop = func(drop QueueDropStats) { observed.add(drop) }
	if _, err := pool.controlQ.EnqueueCopy([]byte("control")); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.fallbackQ.EnqueueCopy([]byte("fallback")); err != nil {
		t.Fatal(err)
	}
	lane := NewConnLane(context.Background(), dataLaneClaims(1), nil, pool.endpoint, make(chan incomingPacket, 1), LaneOptions{queueDropped: pool.recordQueueDrops})
	if _, err := lane.dataQ.EnqueueCopy([]byte("data")); err != nil {
		t.Fatal(err)
	}
	pool.data[0] = lane
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if observed != (QueueDropStats{Packets: 3, Bytes: uint64(len("control") + len("fallback") + len("data"))}) {
		t.Fatalf("pool close drops = %+v", observed)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if observed.Packets != 3 {
		t.Fatalf("idempotent pool close observed again: %+v", observed)
	}
}

func TestReconnectBoundNonceWindow(t *testing.T) {
	window := NewReplayWindow(authNonceTTL, authNonceLimit, nil)
	for i := 0; i < 1000; i++ {
		var nonce [authNonceBytes]byte
		nonce[0] = byte(i)
		nonce[1] = byte(i >> 8)
		if err := window.CheckAndRemember(2, nonce); err != nil {
			t.Fatal(err)
		}
	}
	window.mu.Lock()
	got := len(window.byPeer[2].known)
	window.mu.Unlock()
	if got > authNonceLimit {
		t.Fatalf("nonce count = %d, want <= %d", got, authNonceLimit)
	}
}
