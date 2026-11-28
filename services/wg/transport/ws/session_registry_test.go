package ws

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/sourcegraph/conc"
)

func TestSessionRegistryRejectsDataBeforePriority(t *testing.T) {
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()

	reservation, err := registry.Reserve(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41), endpoint)
	if err == nil {
		reservation.Rollback()
		t.Fatal("data lane was reserved before priority established the session")
	}
	if current := registry.currentPool(2); current != nil {
		t.Fatal("rejected reservation created a current pool")
	}
}

func TestSessionRegistryReplacesOnlySameSessionSlot(t *testing.T) {
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()

	priority := commitSessionLane(t, registry, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	data0 := commitSessionLane(t, registry, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41))
	data1 := commitSessionLane(t, registry, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_DATA, 1, 41))
	replacement := commitSessionLane(t, registry, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41))

	pool := registry.currentPool(2)
	pool.mu.Lock()
	gotPriority, gotData0, gotData1 := pool.priority, pool.data[0], pool.data[1]
	pool.mu.Unlock()
	if gotPriority != priority || gotData0 != replacement || gotData1 != data1 {
		t.Fatal("same-slot replacement changed unrelated lanes")
	}
	if data0.Healthy() {
		t.Fatal("replaced data lane remained healthy")
	}
}

func TestSessionRegistryReplacesSessionAndRejectsRetired(t *testing.T) {
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()

	oldPriority := commitSessionLane(t, registry, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	oldData := commitSessionLane(t, registry, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41))
	commitSessionLane(t, registry, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 42))
	if oldPriority.Healthy() || oldData.Healthy() {
		t.Fatal("replaced session lanes remained healthy")
	}
	for _, lane := range []pb.WSTransLane{pb.WSTransLane_WS_TRANS_LANE_PRIORITY, pb.WSTransLane_WS_TRANS_LANE_DATA} {
		if reservation, err := registry.Reserve(sessionClaims(2, lane, 0, 41), endpoint); err == nil {
			reservation.Rollback()
			t.Fatalf("retired %s lane was accepted", lane)
		}
	}
}

func TestSessionRegistryReplacesPoolWhenEndpointGenerationChanges(t *testing.T) {
	registry, oldEndpoint := newSessionRegistryFixture(t)
	defer registry.Close()
	oldLane := commitSessionLane(t, registry, oldEndpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	oldPool := registry.currentPool(2)
	newEndpoint := &PeerEndpoint{dstText: "ws://peer-2/new", peerID: 2}

	commitSessionLane(t, registry, newEndpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	if current := registry.currentPool(2); current == oldPool || current.endpoint != newEndpoint {
		t.Fatal("endpoint generation change reused the old peer pool")
	}
	if oldLane.Healthy() {
		t.Fatal("endpoint generation replacement left old lane healthy")
	}
}

func TestSessionRegistryRetiredTTLAndLimit(t *testing.T) {
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()
	now := time.Unix(1_700_000_000, 0)
	registry.now = func() time.Time { return now }

	for sessionID := uint64(1); sessionID <= 18; sessionID++ {
		commitSessionLane(t, registry, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, sessionID))
		now = now.Add(time.Millisecond)
	}
	registry.mu.Lock()
	retiredCount := len(registry.peers[2].retired)
	registry.mu.Unlock()
	if retiredCount != defaultMaxRetiredSessions {
		t.Fatalf("retired session count = %d, want %d", retiredCount, defaultMaxRetiredSessions)
	}

	now = now.Add(defaultRetiredSessionTTL + time.Second)
	reservation, err := registry.Reserve(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 17), endpoint)
	if err != nil {
		t.Fatalf("expired retired session remained rejected: %v", err)
	}
	reservation.Rollback()
}

func TestSessionRegistryRollbackIsIdempotent(t *testing.T) {
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()
	claims := sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41)

	reservation, err := registry.Reserve(claims, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	reservation.Rollback()
	reservation.Rollback()
	retry, err := registry.Reserve(claims, endpoint)
	if err != nil {
		t.Fatalf("rollback polluted reservation state: %v", err)
	}
	retry.Rollback()
	if registry.currentPool(2) != nil {
		t.Fatal("rollback installed a pool")
	}
}

func TestSessionRegistryLatePriorityCommitCannotOverwriteNewerReservation(t *testing.T) {
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()
	older, err := registry.Reserve(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	newer, err := registry.Reserve(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 42), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	newClient, newServer := websocketTestPair(t)
	defer newClient.Close()
	if _, err := newer.Commit(newServer); err != nil {
		t.Fatal(err)
	}
	oldClient, oldServer := websocketTestPair(t)
	defer oldClient.Close()
	if _, err := older.Commit(oldServer); err == nil {
		t.Fatal("late older priority commit overwrote newer session")
	} else {
		_ = oldServer.Close()
	}
	if got := registry.currentPool(2).session(); got != 42 {
		t.Fatalf("current session = %d, want 42", got)
	}
}

func TestSessionRegistryConcurrentCommitAndRollbackLinearize(t *testing.T) {
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()
	reservation, err := registry.Reserve(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	client, server := websocketTestPair(t)
	defer client.Close()
	var wg conc.WaitGroup
	var commitErr error
	wg.Go(func() {
		_, commitErr = reservation.Commit(server)
	})
	wg.Go(func() {
		reservation.Rollback()
	})
	wg.Wait()
	if commitErr != nil && !errors.Is(commitErr, errReservationConsumed) {
		_ = server.Close()
		t.Fatalf("unexpected commit error: %v", commitErr)
	}
}

func TestSessionRegistryRejectsPriorityCommitAfterTargetCleanup(t *testing.T) {
	bind, endpoint, target := newCleanupReservationFixture(t)
	reservation, err := bind.sessions.Reserve(sessionClaims(target.PeerID, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	cleanupTestTarget(t, bind)
	client, server := websocketTestPair(t)
	defer client.Close()
	if _, err := reservation.Commit(server); err == nil {
		t.Fatal("priority reservation committed after its target was removed")
	}
	server.Close()
	assertCleanupRemovedEndpointState(t, bind, endpoint, target.PeerID)
}

func TestSessionRegistryRejectsDataCommitAfterTargetCleanup(t *testing.T) {
	bind, endpoint, target := newCleanupReservationFixture(t)
	commitSessionLane(t, bind.sessions, endpoint, sessionClaims(target.PeerID, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	oldPool := bind.sessions.currentPool(target.PeerID)
	reservation, err := bind.sessions.Reserve(sessionClaims(target.PeerID, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	cleanupTestTarget(t, bind)
	client, server := websocketTestPair(t)
	defer client.Close()
	if _, err := reservation.Commit(server); err == nil {
		t.Fatal("data reservation committed after its target was removed")
	}
	server.Close()
	if !poolClosed(oldPool) {
		t.Fatal("target cleanup did not close the old current pool")
	}
	assertCleanupRemovedEndpointState(t, bind, endpoint, target.PeerID)
}

func TestSessionRegistryNewSessionCommitFailureIsTransactional(t *testing.T) {
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()
	oldLane := commitSessionLane(t, registry, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	oldPool := registry.currentPool(2)
	registry.mu.Lock()
	retiredBefore := len(registry.peers[2].retired)
	registry.mu.Unlock()

	failedPool, err := newPassivePeerConnPool(context.Background(), endpoint, make(chan incomingPacket, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := failedPool.Close(); err != nil {
		t.Fatal(err)
	}
	endpoint.newPool = func() (*PeerConnPool, error) { return failedPool, nil }
	reservation, err := registry.Reserve(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 42), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	client, server := websocketTestPair(t)
	defer client.Close()
	if _, err := reservation.Commit(server); err == nil {
		t.Fatal("closed replacement pool committed")
	}
	server.Close()
	if registry.currentPool(2) != oldPool || endpoint.currentPool() != oldPool || !oldLane.Healthy() {
		t.Fatal("failed new-session commit changed the old healthy current pool")
	}
	registry.mu.Lock()
	retiredAfter := len(registry.peers[2].retired)
	registry.mu.Unlock()
	if retiredAfter != retiredBefore {
		t.Fatalf("failed commit changed retired sessions: before=%d after=%d", retiredBefore, retiredAfter)
	}
}

func TestSessionRegistryCommitAndTargetCleanupLinearize(t *testing.T) {
	for iteration := 0; iteration < 25; iteration++ {
		registry, endpoint := newSessionRegistryFixture(t)
		reservation, err := registry.Reserve(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, uint64(iteration+1)), endpoint)
		if err != nil {
			t.Fatal(err)
		}
		client, server := websocketTestPair(t)
		var workers conc.WaitGroup
		var commitErr error
		workers.Go(func() {
			_, commitErr = reservation.Commit(server)
		})
		workers.Go(func() {
			pool := endpoint.retire()
			removed := registry.RemoveEndpoint(endpoint)
			for _, candidate := range []*PeerConnPool{pool, removed} {
				if candidate != nil {
					_ = candidate.Close()
				}
			}
		})
		workers.Wait()
		if commitErr != nil {
			_ = server.Close()
		}
		_ = client.Close()
		if endpoint.active() || endpoint.currentPool() != nil || registry.currentPool(2) != nil {
			t.Fatalf("iteration %d left published state after cleanup", iteration)
		}
		_ = registry.Close()
	}
}

func TestSessionRegistrySameTargetIdentityKeepsReservationValid(t *testing.T) {
	bind, endpoint, target := newCleanupReservationFixture(t)
	reservation, err := bind.sessions.Reserve(sessionClaims(target.PeerID, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := bind.ReplacePeerTargets([]PeerTarget{clonePeerTarget(target)})
	if err != nil {
		t.Fatal(err)
	}
	bind.CommitPeerTargets(previous)
	client, server := websocketTestPair(t)
	defer client.Close()
	if _, err := reservation.Commit(server); err != nil {
		server.Close()
		t.Fatalf("same target identity invalidated reservation: %v", err)
	}
}

func TestSessionRegistryCommitsFirstPriority(t *testing.T) {
	registry, endpoint := newSessionRegistryFixture(t)
	defer registry.Close()

	reservation, err := registry.Reserve(sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	client, server := websocketTestPair(t)
	defer client.Close()
	lane, err := reservation.Commit(server)
	if err != nil {
		t.Fatal(err)
	}
	if lane == nil || !lane.Healthy() {
		t.Fatal("priority commit did not install a healthy lane")
	}
	current := registry.currentPool(2)
	if current == nil || current.session() != 41 {
		t.Fatalf("current session = %v, want 41", current)
	}
}

func newSessionRegistryFixture(t *testing.T) (*SessionRegistry, *PeerEndpoint) {
	t.Helper()
	endpoint := &PeerEndpoint{dstText: "ws://peer-2", peerID: 2}
	registry := NewSessionRegistry(context.Background(), make(chan incomingPacket, 16), LaneOptions{})
	return registry, endpoint
}

func commitSessionLane(t *testing.T, registry *SessionRegistry, endpoint *PeerEndpoint, claims *pb.WSTransAuthClaims) *ConnLane {
	t.Helper()
	reservation, err := registry.Reserve(claims, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	client, server := websocketTestPair(t)
	t.Cleanup(func() { _ = client.Close() })
	lane, err := reservation.Commit(server)
	if err != nil {
		_ = server.Close()
		t.Fatal(err)
	}
	return lane
}

func sessionClaims(peerID uint32, lane pb.WSTransLane, slot uint32, sessionID uint64) *pb.WSTransAuthClaims {
	return &pb.WSTransAuthClaims{
		SourceWireguardId: peerID,
		Lane:              lane,
		Slot:              slot,
		SessionId:         sessionID,
	}
}

func newCleanupReservationFixture(t *testing.T) (*WSBind, *PeerEndpoint, PeerTarget) {
	t.Helper()
	bind := newTestWSBind()
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bind.Close() })
	target := testPeerTarget(t, 2, "ws://peer.example")
	target.DialURL = nil
	replaceTestTargets(t, bind, target)
	endpoint, err := bind.endpointForIncoming(target)
	if err != nil {
		t.Fatal(err)
	}
	return bind, endpoint, target
}

func cleanupTestTarget(t *testing.T, bind *WSBind) {
	t.Helper()
	previous, err := bind.ReplacePeerTargets(nil)
	if err != nil {
		t.Fatal(err)
	}
	bind.CommitPeerTargets(previous)
}

func assertCleanupRemovedEndpointState(t *testing.T, bind *WSBind, endpoint *PeerEndpoint, peerID uint32) {
	t.Helper()
	if endpoint.active() || endpoint.currentPool() != nil || bind.sessions.currentPool(peerID) != nil {
		t.Fatal("target cleanup left endpoint or registry state published")
	}
	bind.clientEpsMu.Lock()
	count := len(bind.clientEps)
	bind.clientEpsMu.Unlock()
	if count != 0 {
		t.Fatalf("target cleanup left %d client endpoints", count)
	}
}
