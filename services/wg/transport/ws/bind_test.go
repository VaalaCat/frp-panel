package ws

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/gorilla/websocket"
	"github.com/sourcegraph/conc"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func TestPeerTargetNewWSBindValidatesIdentity(t *testing.T) {
	privateKey, _ := wgtypes.GeneratePrivateKey()
	tests := []struct {
		name     string
		identity TransportIdentity
		wantErr  bool
	}{
		{name: "valid", identity: TransportIdentity{NetworkID: 1, WireGuardID: 2, PrivateKey: privateKey}},
		{name: "zero network", identity: TransportIdentity{WireGuardID: 2, PrivateKey: privateKey}, wantErr: true},
		{name: "zero wireguard ID", identity: TransportIdentity{NetworkID: 1, PrivateKey: privateKey}, wantErr: true},
		{name: "zero private key", identity: TransportIdentity{NetworkID: 1, WireGuardID: 2}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bind, err := NewWSBind(nil, tt.identity)
			if (err != nil) != tt.wantErr {
				t.Fatalf("NewWSBind error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && bind == nil {
				t.Fatal("valid identity returned nil bind")
			}
		})
	}
}

func TestParseEndpointRequiresCurrentActiveTargetAndStaysStable(t *testing.T) {
	bind := newIdentityTestBind(t)
	active := testPeerTarget(t, 2, "ws://active.example?tenant=7#old")
	passive := testPeerTarget(t, 3, "ws://unused.example")
	passive.DialURL = nil
	if _, err := bind.ReplacePeerTargets([]PeerTarget{active, passive}); err != nil {
		t.Fatal(err)
	}

	ep1, err := bind.ParseEndpoint("ws://active.example" + defs.DefaultWSHandlerPath + "?tenant=7#new")
	if err != nil {
		t.Fatalf("ParseEndpoint active: %v", err)
	}
	ep2, err := bind.ParseEndpoint("ws://active.example?tenant=7")
	if err != nil {
		t.Fatalf("ParseEndpoint canonical variant: %v", err)
	}
	if ep1 != ep2 {
		t.Fatal("same peer did not return a stable endpoint")
	}
	if _, err := bind.ParseEndpoint("ws://unused.example"); err == nil {
		t.Fatal("passive target unexpectedly dialable")
	}
	if _, err := bind.ParseEndpoint("ws://unknown.example"); err == nil {
		t.Fatal("unregistered target unexpectedly dialable")
	}

	if _, err := bind.ReplacePeerTargets(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := bind.ParseEndpoint("ws://active.example?tenant=7"); err == nil {
		t.Fatal("removed generation target unexpectedly dialable")
	}
}

func TestParseEndpointRejectsTargetReplacedAfterInitialLookup(t *testing.T) {
	bind := newIdentityTestBind(t)
	oldTarget := testPeerTarget(t, 2, "ws://rotated.example")
	newTarget := testPeerTarget(t, 2, "ws://rotated.example")
	replaceTestTargets(t, bind, oldTarget)

	loaded := make(chan struct{})
	release := make(chan struct{})
	var hookCalls atomic.Int32
	bind.parseTargetLoaded = func() {
		if hookCalls.Add(1) == 1 {
			close(loaded)
			<-release
		}
	}
	result := make(chan error, 1)
	go func() {
		_, err := bind.ParseEndpoint("ws://rotated.example")
		result <- err
	}()
	<-loaded
	previous, err := bind.ReplacePeerTargets([]PeerTarget{newTarget})
	if err != nil {
		t.Fatal(err)
	}
	bind.CommitPeerTargets(previous)
	close(release)
	if err := <-result; err == nil {
		t.Fatal("ParseEndpoint returned an endpoint from the replaced public key generation")
	}

	bind.parseTargetLoaded = nil
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bind.Close() })
	ep, err := bind.ParseEndpoint("ws://rotated.example")
	if err != nil {
		t.Fatal(err)
	}
	if ep.(*PeerEndpoint).pool.target.PublicKey != newTarget.PublicKey {
		t.Fatal("current generation did not create the rotated-key endpoint")
	}
	bind.clientEpsMu.Lock()
	endpointCount := len(bind.clientEps)
	bind.clientEpsMu.Unlock()
	if endpointCount != 1 {
		t.Fatalf("stale endpoint remained in registry: count=%d", endpointCount)
	}
}

func newIdentityTestBind(t *testing.T) *WSBind {
	t.Helper()
	return newTestWSBind()
}

func newTestWSBind() *WSBind {
	return newTestWSBindWithContext(nil)
}

func newTestWSBindWithContext(ctx *app.Context) *WSBind {
	privateKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		panic(err)
	}
	bind, err := NewWSBind(ctx, TransportIdentity{NetworkID: 1, WireGuardID: 1, PrivateKey: privateKey})
	if err != nil {
		panic(err)
	}
	return bind
}

func defaultWSPath() string { return defs.DefaultWSHandlerPath }

func replaceTestTargets(t *testing.T, bind *WSBind, targets ...PeerTarget) {
	t.Helper()
	if _, err := bind.ReplacePeerTargets(targets); err != nil {
		t.Fatal(err)
	}
}

type admissionFixture struct {
	server         *WSBind
	httpServer     *httptest.Server
	serverIdentity TransportIdentity
	clientIdentity TransportIdentity
	clientAuth     *Authenticator
	serverTarget   PeerTarget
}

func TestAdmissionAcceptsAuthenticatedPriority(t *testing.T) {
	fixture := newAdmissionFixture(t)
	header := fixture.header(t, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41)
	conn, response, err := dialAdmission(fixture.wsURL(), header)
	if err != nil {
		t.Fatalf("authenticated dial: %v (status=%v)", err, responseStatus(response))
	}
	defer conn.Close()
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", response.StatusCode)
	}
	if pool := fixture.server.sessions.currentPool(fixture.clientIdentity.WireGuardID); pool == nil || pool.session() != 41 {
		t.Fatal("authenticated priority did not establish its session")
	}
}

func TestAdmissionRejectsBeforeUpgrade(t *testing.T) {
	tests := []struct {
		name   string
		header func(*testing.T, *admissionFixture) string
	}{
		{name: "missing header", header: func(*testing.T, *admissionFixture) string { return "" }},
		{name: "invalid proof", header: func(t *testing.T, f *admissionFixture) string {
			header := f.header(t, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41)
			if header[len(header)-1] == 'A' {
				return header[:len(header)-1] + "B"
			}
			return header[:len(header)-1] + "A"
		}},
		{name: "unknown source", header: func(t *testing.T, f *admissionFixture) string {
			privateKey, err := wgtypes.GeneratePrivateKey()
			if err != nil {
				t.Fatal(err)
			}
			identity := TransportIdentity{NetworkID: 1, WireGuardID: 99, PrivateKey: privateKey}
			header, err := NewAuthenticator(identity, nil, nil, nil).BuildHeader(f.serverTarget, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41)
			if err != nil {
				t.Fatal(err)
			}
			return header
		}},
		{name: "wrong destination", header: func(t *testing.T, f *admissionFixture) string {
			target := f.serverTarget
			target.PeerID++
			header, err := f.clientAuth.BuildHeader(target, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41)
			if err != nil {
				t.Fatal(err)
			}
			return header
		}},
		{name: "oversize", header: func(*testing.T, *admissionFixture) string {
			return strings.Repeat("A", maxAuthEnvelopeBytes*2)
		}},
		{name: "data before priority", header: func(t *testing.T, f *admissionFixture) string {
			return f.header(t, pb.WSTransLane_WS_TRANS_LANE_DATA, 0, 41)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newAdmissionFixture(t)
			conn, response, err := dialAdmission(fixture.wsURL(), test.header(t, fixture))
			if conn != nil {
				conn.Close()
				t.Fatal("rejected request upgraded to websocket")
			}
			if err == nil || responseStatus(response) != http.StatusUnauthorized {
				t.Fatalf("dial err=%v status=%d, want 401", err, responseStatus(response))
			}
			if fixture.server.sessions.currentPool(fixture.clientIdentity.WireGuardID) != nil {
				t.Fatal("rejected request changed session state")
			}
		})
	}
}

func TestAdmissionRejectsNonceReplayBeforeUpgrade(t *testing.T) {
	fixture := newAdmissionFixture(t)
	header := fixture.header(t, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41)
	first, response, err := dialAdmission(fixture.wsURL(), header)
	if err != nil {
		t.Fatalf("first dial: %v status=%d", err, responseStatus(response))
	}
	first.Close()
	second, response, err := dialAdmission(fixture.wsURL(), header)
	if second != nil {
		second.Close()
		t.Fatal("replayed request upgraded to websocket")
	}
	if err == nil || responseStatus(response) != http.StatusUnauthorized {
		t.Fatalf("replay err=%v status=%d, want 401", err, responseStatus(response))
	}
}

func TestAdmissionUpgradeFailureRollsBackReservation(t *testing.T) {
	fixture := newAdmissionFixture(t)
	request, err := http.NewRequest(http.MethodGet, fixture.httpServer.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set(WSTransAuthHeader, fixture.header(t, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-upgrade status = %d, want 400", response.StatusCode)
	}

	conn, response, err := dialAdmission(fixture.wsURL(), fixture.header(t, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	if err != nil {
		t.Fatalf("retry after rollback: %v status=%d", err, responseStatus(response))
	}
	conn.Close()
}

func TestAdmissionCommitFailureAfterUpgradeClosesSocket(t *testing.T) {
	fixture := newAdmissionFixture(t)
	fixture.server.beforeAdmissionCommit = func() { _ = fixture.server.sessions.Close() }
	conn, response, err := dialAdmission(fixture.wsURL(), fixture.header(t, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	if err != nil {
		t.Fatalf("upgrade before commit failure: %v status=%d", err, responseStatus(response))
	}
	defer conn.Close()
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", response.StatusCode)
	}
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.NextReader(); err == nil {
		t.Fatal("commit failure left upgraded socket open")
	}
	if fixture.server.sessions.currentPool(fixture.clientIdentity.WireGuardID) != nil {
		t.Fatal("commit failure published a session")
	}
}

func TestAdmissionTargetCleanupAfterUpgradeClosesSocket(t *testing.T) {
	fixture := newAdmissionFixture(t)
	fixture.server.beforeAdmissionCommit = func() { cleanupTestTarget(t, fixture.server) }
	conn, response, err := dialAdmission(fixture.wsURL(), fixture.header(t, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	if err != nil {
		t.Fatalf("upgrade before target cleanup: %v status=%d", err, responseStatus(response))
	}
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.NextReader(); err == nil {
		t.Fatal("target cleanup left upgraded socket open")
	}
	fixture.server.clientEpsMu.Lock()
	endpointCount := len(fixture.server.clientEps)
	fixture.server.clientEpsMu.Unlock()
	if endpointCount != 0 || fixture.server.sessions.currentPool(fixture.clientIdentity.WireGuardID) != nil {
		t.Fatal("target cleanup published endpoint or session state")
	}
}

func newAdmissionFixture(t *testing.T) *admissionFixture {
	t.Helper()
	serverPrivate, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	clientPrivate, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	serverIdentity := TransportIdentity{NetworkID: 1, WireGuardID: 1, PrivateKey: serverPrivate}
	clientIdentity := TransportIdentity{NetworkID: 1, WireGuardID: 2, PrivateKey: clientPrivate}
	server, err := NewWSBind(nil, serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	clientTarget := PeerTarget{PeerID: 2, PublicKey: clientPrivate.PublicKey()}
	if _, err := server.ReplacePeerTargets([]PeerTarget{clientTarget}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := server.Open(0); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(httpHandler(server))
	t.Cleanup(func() {
		httpServer.Close()
		_ = server.Close()
	})
	serverTarget := PeerTarget{PeerID: 1, PublicKey: serverPrivate.PublicKey()}
	return &admissionFixture{
		server: server, httpServer: httpServer, serverIdentity: serverIdentity,
		clientIdentity: clientIdentity, clientAuth: NewAuthenticator(clientIdentity, nil, nil, nil),
		serverTarget: serverTarget,
	}
}

func (f *admissionFixture) header(t *testing.T, lane pb.WSTransLane, slot uint32, sessionID uint64) string {
	t.Helper()
	header, err := f.clientAuth.BuildHeader(f.serverTarget, lane, slot, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return header
}

func (f *admissionFixture) wsURL() string { return "ws" + strings.TrimPrefix(f.httpServer.URL, "http") }

func dialAdmission(rawURL, authHeader string) (*websocket.Conn, *http.Response, error) {
	header := make(http.Header)
	if authHeader != "" {
		header.Set(WSTransAuthHeader, authHeader)
	}
	return websocket.DefaultDialer.Dial(rawURL, header)
}

func responseStatus(response *http.Response) int {
	if response == nil {
		return 0
	}
	return response.StatusCode
}

func TestWSBindV2LifecycleDisconnectedSendQueuesWithoutBlocking(t *testing.T) {
	bind := newTestWSBind()
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bind.Close() })
	const rawURL = "ws://127.0.0.1:1/api/x"
	replaceTestTargets(t, bind, testPeerTarget(t, 2, rawURL))
	endpoint, err := bind.ParseEndpoint(rawURL)
	if err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	if err := bind.Send([][]byte{wgPacket(1, 148)}, endpoint); err != nil {
		t.Fatalf("queue while disconnected: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("send blocked on dialing for %s", elapsed)
	}
	deadline := time.Now().Add(time.Second)
	for bind.Stats().DialFailures == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if stats := bind.Stats(); stats.TxPackets != 1 || stats.TxBytes != 148 || stats.DialFailures == 0 {
		t.Fatalf("stats after queued dial failure: %+v", stats)
	}
}

func TestWSBindV2LifecycleStatsUseCurrentGeneration(t *testing.T) {
	bind := newTestWSBind()
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bind.Close() })

	endpoint := &PeerEndpoint{dstText: "ws://peer-2", peerID: 2}
	pool, err := newPassivePeerConnPool(nil, endpoint, make(chan incomingPacket, 1))
	if err != nil {
		t.Fatal(err)
	}
	endpoint.pool = pool
	pool.priority = fakeHealthyLane(11)
	pool.data[0] = fakeHealthyLane(22)
	pool.data[1] = fakeHealthyLane(33)
	bind.clientEpsMu.Lock()
	bind.clientEps[peerEndpointKey{peerID: 2}] = endpoint
	bind.clientEpsMu.Unlock()

	stats := bind.Stats()
	if stats.ActivePeerPools != 1 || stats.PriorityConns != 1 || stats.DataConns != 2 {
		t.Fatalf("unexpected current generation gauges: %+v", stats)
	}
	if stats.ActiveConns != 3 || stats.QueuedBytes != 55 {
		t.Fatalf("unexpected connection/queue gauges: %+v", stats)
	}

	bind.stats.AuthFailures = 9
	if err := bind.Close(); err != nil {
		t.Fatal(err)
	}
	closed := bind.Stats()
	if closed.ActivePeerPools != 0 || closed.PriorityConns != 0 || closed.DataConns != 0 || closed.ActiveConns != 0 || closed.QueuedBytes != 0 {
		t.Fatalf("close retained generation gauges: %+v", closed)
	}
	if closed.AuthFailures != 9 {
		t.Fatalf("close reset cumulative counters: %+v", closed)
	}
}

func TestWSBindV2LifecycleCountsAdmissionFailuresButNotUpgradeFailures(t *testing.T) {
	fixture := newAdmissionFixture(t)
	if conn, response, err := dialAdmission(fixture.wsURL(), ""); err == nil || responseStatus(response) != http.StatusUnauthorized {
		if conn != nil {
			_ = conn.Close()
		}
		t.Fatalf("missing auth was not rejected: status=%d err=%v", responseStatus(response), err)
	}
	if got := fixture.server.Stats().AuthFailures; got != 1 {
		t.Fatalf("auth failures = %d, want 1", got)
	}

	request, err := http.NewRequest(http.MethodGet, fixture.httpServer.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set(WSTransAuthHeader, fixture.header(t, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-upgrade status = %d, want 400", response.StatusCode)
	}
	if got := fixture.server.Stats().AuthFailures; got != 1 {
		t.Fatalf("network upgrade failure changed auth failures to %d", got)
	}
}

func TestWSBindV2LifecycleCountsSessionReplacement(t *testing.T) {
	bind, endpoint, _ := newCleanupReservationFixture(t)
	commitSessionLane(t, bind.sessions, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41))
	commitSessionLane(t, bind.sessions, endpoint, sessionClaims(2, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 42))
	if got := bind.Stats().SessionReplacements; got != 1 {
		t.Fatalf("session replacements = %d, want 1", got)
	}
}

func TestWSBindV2LifecycleOpenCreatesFreshGenerationObjects(t *testing.T) {
	bind := newTestWSBind()
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	oldAuth, oldSessions := bind.authenticator, bind.sessions
	var nonce [authNonceBytes]byte
	nonce[0] = 1
	if err := oldAuth.replay.CheckAndRemember(2, nonce); err != nil {
		t.Fatal(err)
	}

	if err := bind.Close(); err != nil {
		t.Fatal(err)
	}
	oldAuth.replay.mu.Lock()
	oldNoncePeers := len(oldAuth.replay.byPeer)
	oldAuth.replay.mu.Unlock()
	if oldNoncePeers != 0 {
		t.Fatalf("closed generation retained nonce peers: %d", oldNoncePeers)
	}
	if !oldSessions.closed || len(oldSessions.peers) != 0 {
		t.Fatal("closed generation retained session state")
	}

	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bind.Close() })
	if bind.authenticator == oldAuth || bind.sessions == oldSessions || bind.authenticator.replay == oldAuth.replay {
		t.Fatal("Open reused authentication or session generation objects")
	}
}

func TestWSBindV2LifecyclePreOpenParseInstallsPoolOnOpen(t *testing.T) {
	bind := newTestWSBind()
	target := testPeerTarget(t, 2, "ws://127.0.0.1:1/preopen")
	replaceTestTargets(t, bind, target)
	if err := bind.Close(); err != nil {
		t.Fatal(err)
	}
	endpointRaw, err := bind.ParseEndpoint(target.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	endpoint := endpointRaw.(*PeerEndpoint)
	if endpoint.currentPool() != nil || !endpoint.active() {
		t.Fatal("pre-open endpoint must be active without a generation pool")
	}
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bind.Close() })
	if !endpoint.active() || endpoint.currentPool() == nil {
		t.Fatal("Open did not install a pool on the stable pre-open endpoint")
	}
	again, err := bind.ParseEndpoint(target.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	if again != endpointRaw {
		t.Fatal("Open replaced the logical endpoint retained by wireguard-go")
	}
	if err := bind.Send([][]byte{wgPacket(1, 148)}, endpointRaw); err != nil {
		t.Fatalf("Send through first generation pool: %v", err)
	}
	if bind.Stats().TxPackets != 1 {
		t.Fatal("successful first-generation Send was not counted")
	}
}

func TestWSBindV2LifecycleReopenReplacesPoolOnStableEndpoint(t *testing.T) {
	bind := newTestWSBind()
	target := testPeerTarget(t, 2, "ws://127.0.0.1:1/reopen")
	replaceTestTargets(t, bind, target)
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	endpointRaw, err := bind.ParseEndpoint(target.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	endpoint := endpointRaw.(*PeerEndpoint)
	oldPool := endpoint.currentPool()
	if oldPool == nil {
		t.Fatal("first generation pool missing")
	}
	if err := bind.Close(); err != nil {
		t.Fatal(err)
	}
	if !endpoint.active() || endpoint.currentPool() != nil || !poolClosed(oldPool) {
		t.Fatal("Close did not detach and close the old generation pool")
	}
	if _, err := bind.ParseEndpoint(target.DialURL.String()); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("ParseEndpoint between Close and Open = %v, want net.ErrClosed", err)
	}
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bind.Close() })
	newPool := endpoint.currentPool()
	if newPool == nil || newPool == oldPool || !endpoint.active() {
		t.Fatal("Open did not replace the generation pool on the stable endpoint")
	}
	again, err := bind.ParseEndpoint(target.DialURL.String())
	if err != nil || again != endpointRaw {
		t.Fatalf("reopened endpoint changed: endpoint=%p err=%v", again, err)
	}
	if err := bind.Send([][]byte{wgPacket(1, 148)}, endpointRaw); err != nil {
		t.Fatalf("Send through reopened pool: %v", err)
	}
}

func TestWSBindV2LifecycleCloseWaitsForOpenToFinish(t *testing.T) {
	bind := newTestWSBind()
	openReady := make(chan struct{})
	releaseOpen := make(chan struct{})
	contended := make(chan struct{})
	var contendedOnce sync.Once
	bind.openGenerationReady = func() {
		close(openReady)
		<-releaseOpen
	}
	bind.lifecycleLockContended = func() {
		contendedOnce.Do(func() { close(contended) })
	}

	openDone := make(chan error, 1)
	go func() {
		_, _, err := bind.Open(0)
		openDone <- err
	}()
	<-openReady

	closeDone := make(chan error, 1)
	go func() {
		closeDone <- bind.Close()
	}()
	<-contended
	select {
	case err := <-closeDone:
		t.Fatalf("Close completed before the in-flight Open linearized: %v", err)
	default:
	}

	close(releaseOpen)
	if err := <-openDone; err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if err := <-closeDone; err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	bind.genMu.RLock()
	sessions, authenticator, incoming := bind.sessions, bind.authenticator, bind.incomingChan
	bind.genMu.RUnlock()
	if bind.opened.Load() || sessions != nil || authenticator != nil || incoming != nil {
		t.Fatal("final Close did not clear the generation after Open returned")
	}
}

func TestWSBindV2LifecycleRemovedTargetDoesNotReviveOnOpen(t *testing.T) {
	bind := newTestWSBind()
	target := testPeerTarget(t, 2, "ws://127.0.0.1:1/removed")
	replaceTestTargets(t, bind, target)
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	endpointRaw, err := bind.ParseEndpoint(target.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	endpoint := endpointRaw.(*PeerEndpoint)
	oldPool := endpoint.currentPool()
	previous, err := bind.ReplacePeerTargets(nil)
	if err != nil {
		t.Fatal(err)
	}
	bind.CommitPeerTargets(previous)
	if endpoint.active() || endpoint.currentPool() != nil || !poolClosed(oldPool) {
		t.Fatal("target deletion did not retire the endpoint and pool")
	}
	if err := bind.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bind.Close() })
	if endpoint.active() || endpoint.currentPool() != nil {
		t.Fatal("Open revived an endpoint whose target was deleted")
	}
	if _, err := bind.ParseEndpoint(target.DialURL.String()); err == nil {
		t.Fatal("deleted target became parseable after Open")
	}
}

func TestWSBindV2LifecycleOpenFailureRollsBackGenerationPools(t *testing.T) {
	bind := newTestWSBind()
	firstTarget := testPeerTarget(t, 2, "ws://127.0.0.1:1/first")
	secondTarget := testPeerTarget(t, 3, "ws://127.0.0.1:1/second")
	replaceTestTargets(t, bind, firstTarget, secondTarget)
	firstRaw, err := bind.ParseEndpoint(firstTarget.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	secondRaw, err := bind.ParseEndpoint(secondTarget.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	endpoints := []*PeerEndpoint{firstRaw.(*PeerEndpoint), secondRaw.(*PeerEndpoint)}
	var calls int
	var created *PeerConnPool
	for _, endpoint := range endpoints {
		original := endpoint.newPool
		endpoint.newPool = func() (*PeerConnPool, error) {
			calls++
			if calls == 2 {
				return nil, errors.New("injected generation pool failure")
			}
			pool, err := original()
			created = pool
			return pool, err
		}
	}

	if _, _, err := bind.Open(0); err == nil {
		t.Fatal("injected pool failure unexpectedly opened bind")
	}
	if created == nil || !poolClosed(created) {
		t.Fatal("Open rollback did not close the pool installed before failure")
	}
	for _, endpoint := range endpoints {
		if !endpoint.active() || endpoint.currentPool() != nil {
			t.Fatal("Open rollback retired a stable endpoint or retained its pool")
		}
	}
	bind.genMu.RLock()
	sessions, authenticator, incoming := bind.sessions, bind.authenticator, bind.incomingChan
	bind.genMu.RUnlock()
	if bind.opened.Load() || sessions != nil || authenticator != nil || incoming != nil {
		t.Fatal("Open rollback retained generation state")
	}
}

func TestWSBindV2LifecycleEndpointUpdateAndPeerRemovalRetirePools(t *testing.T) {
	bind := newTestWSBind()
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bind.Close() })
	oldTarget := testPeerTarget(t, 2, "ws://old.example")
	newTarget := oldTarget
	newTarget.DialURL = mustURL(t, "ws://new.example")
	replaceTestTargets(t, bind, oldTarget)
	oldEndpointRaw, err := bind.ParseEndpoint(oldTarget.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	oldEndpoint := oldEndpointRaw.(*PeerEndpoint)
	oldPool := oldEndpoint.currentPool()

	previous, err := bind.ReplacePeerTargets([]PeerTarget{newTarget})
	if err != nil {
		t.Fatal(err)
	}
	bind.CommitPeerTargets(previous)
	if oldEndpoint.active() || oldEndpoint.currentPool() != nil || !poolClosed(oldPool) {
		t.Fatal("endpoint update retained the old pool")
	}
	newEndpointRaw, err := bind.ParseEndpoint(newTarget.DialURL.String())
	if err != nil {
		t.Fatal(err)
	}
	newEndpoint := newEndpointRaw.(*PeerEndpoint)
	newPool := newEndpoint.currentPool()
	if newPool == nil || newPool == oldPool {
		t.Fatal("endpoint update did not create a fresh pool")
	}

	previous, err = bind.ReplacePeerTargets(nil)
	if err != nil {
		t.Fatal(err)
	}
	bind.CommitPeerTargets(previous)
	if newEndpoint.active() || newEndpoint.currentPool() != nil || !poolClosed(newPool) {
		t.Fatal("peer removal retained lanes or pool")
	}
	if stats := bind.Stats(); stats.ActivePeerPools != 0 || stats.ActiveConns != 0 || stats.QueuedBytes != 0 {
		t.Fatalf("peer removal retained gauges: %+v", stats)
	}
}

func TestWSBindV2LifecycleLaneFailuresStayLocal(t *testing.T) {
	pool, _ := newPoolFixture(t)
	defer pool.Close()
	pool.priority = fakeHealthyLane(0)
	pool.data[0] = fakeHealthyLane(0)
	pool.data[1] = fakeHealthyLane(0)

	pool.data[0].shutdown()
	if !pool.priority.Healthy() || !pool.data[1].Healthy() {
		t.Fatal("data lane failure affected priority or another data lane")
	}
	pool.priority.shutdown()
	if !pool.data[1].Healthy() {
		t.Fatal("priority lane failure affected a data lane")
	}
}

func TestWSBindV2LifecycleCloseCancellationIsNotDialFailure(t *testing.T) {
	pool, _ := newPoolFixture(t)
	dialer := &blockingLaneDialer{started: make(chan struct{}, 1), exited: make(chan struct{})}
	pool.dialer = dialer
	var failures int
	pool.observer.dialFailure = func() { failures++ }
	if err := pool.Send([][]byte{wgPacket(1, 148)}); err != nil {
		t.Fatal(err)
	}
	<-dialer.started
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if failures != 0 {
		t.Fatalf("Close cancellation counted %d dial failures", failures)
	}
}

func TestWSBindV2LifecycleConcurrentSendCloseAndReconnect(t *testing.T) {
	factory := newReconnectSocketFactory(t)
	pool, _ := newPoolFixture(t)
	dialer := &firstSocketThenBlockingDialer{
		factory: factory, peer: make(chan *websocket.Conn, 1),
		blocked: make(chan struct{}, dataLaneCount+1), exited: make(chan struct{}, dataLaneCount+1),
	}
	pool.target.DialURL = factory.url()
	pool.dialer = dialer
	pool.backoff = func(int) time.Duration { return 0 }
	pool.sessionID = 41
	pool.laneOpts = LaneOptions{PingInterval: time.Hour, PongWait: time.Hour}
	installed := make(chan *ConnLane, 1)
	pool.laneInstalled = func(_ int, lane *ConnLane) { installed <- lane }
	pool.mu.Lock()
	pool.ensureDialingLocked(1)
	pool.mu.Unlock()
	<-installed
	peer := <-dialer.peer

	stopSend := make(chan struct{})
	var sends atomic.Uint64
	var senders conc.WaitGroup
	for i := 0; i < 4; i++ {
		senders.Go(func() {
			for {
				select {
				case <-stopSend:
					return
				default:
					if err := pool.Send([][]byte{wgPacket(4, 128)}); err != nil {
						if !errors.Is(err, context.Canceled) && !poolClosed(pool) {
							t.Errorf("concurrent Send: %v", err)
						}
						return
					}
					sends.Add(1)
				}
			}
		})
	}
	if err := peer.Close(); err != nil {
		t.Fatal(err)
	}
	<-dialer.blocked
	closeDone := make(chan error, 1)
	var closer conc.WaitGroup
	closer.Go(func() { closeDone <- pool.Close() })
	close(stopSend)
	senders.Wait()
	if err := <-closeDone; err != nil {
		t.Fatal(err)
	}
	closer.Wait()
	if sends.Load() == 0 {
		t.Fatal("concurrent Send path was not exercised")
	}
	if dialer.inFlight.Load() != 0 || pool.controlQ.QueuedBytes() != 0 || pool.fallbackQ.QueuedBytes() != 0 {
		t.Fatalf("Close retained in-flight dial or fallback queues: inFlight=%d control=%d fallback=%d", dialer.inFlight.Load(), pool.controlQ.QueuedBytes(), pool.fallbackQ.QueuedBytes())
	}
}

type firstSocketThenBlockingDialer struct {
	factory  *reconnectSocketFactory
	peer     chan *websocket.Conn
	blocked  chan struct{}
	exited   chan struct{}
	calls    atomic.Uint64
	inFlight atomic.Int32
}

func (d *firstSocketThenBlockingDialer) DialLane(ctx context.Context, _ PeerTarget, _ http.Header) (*websocket.Conn, error) {
	d.inFlight.Add(1)
	defer d.inFlight.Add(-1)
	if d.calls.Add(1) == 1 {
		client, peer, err := d.factory.pair(ctx)
		if err == nil {
			d.peer <- peer
		}
		return client, err
	}
	d.blocked <- struct{}{}
	<-ctx.Done()
	d.exited <- struct{}{}
	return nil, ctx.Err()
}

var _ LaneDialer = (*firstSocketThenBlockingDialer)(nil)

// httpHandler 把 WSBind.HandleHTTP 包装成 http.Handler，供 httptest.Server 使用。
func httpHandler(wb *WSBind) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_ = wb.HandleHTTP(rw, r)
	})
}

// TestWSRoundTrip 起一个真实 ws server（HandleHTTP），客户端 ParseEndpoint 后 Send，
// 服务端 recvFunc 收包，校验 TLV 组包/解包与收发字节内容一致（间接验证 Task 5 的
// deliverPacket 与 Task 6 的异步拨号，以及本 task 的读缓冲复用不改变行为）。
func TestRoundTripV2(t *testing.T) {
	serverPrivate, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	clientPrivate, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewWSBind(nil, TransportIdentity{NetworkID: 1, WireGuardID: 1, PrivateKey: serverPrivate})
	if err != nil {
		t.Fatal(err)
	}
	replaceTestTargets(t, server, PeerTarget{PeerID: 2, PublicKey: clientPrivate.PublicKey()})
	fns, _, err := server.Open(0)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	httpSrv := httptest.NewServer(httpHandler(server))
	defer httpSrv.Close()

	client, err := NewWSBind(nil, TransportIdentity{NetworkID: 1, WireGuardID: 2, PrivateKey: clientPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Open(0); err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http")
	serverTarget := PeerTarget{PeerID: 1, PublicKey: serverPrivate.PublicKey(), DialURL: mustWSURL(t, wsURL)}
	replaceTestTargets(t, client, serverTarget)
	ep, err := client.ParseEndpoint(wsURL)
	if err != nil {
		t.Fatal(err)
	}

	payloads := [][]byte{wgPacket(1, 148), wgPacket(4, 1420), wgPacket(4, 32000)}
	for i := range payloads {
		for j := 4; j < len(payloads[i]); j++ {
			payloads[i][j] = byte(0xAA + i)
		}
	}

	if err := client.Send(payloads, ep); err != nil {
		t.Fatalf("queue payloads: %v", err)
	}

	got := make([][]byte, 0, len(payloads))
	packets := make([][]byte, 8)
	for i := range packets {
		packets[i] = make([]byte, 65536)
	}
	sizes := make([]int, 8)
	eps := make([]conn.Endpoint, 8)
	var gotEps []conn.Endpoint
	for len(got) < len(payloads) {
		n, err := fns[0](packets, sizes, eps)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < n; i++ {
			got = append(got, append([]byte(nil), packets[i][:sizes[i]]...))
			gotEps = append(gotEps, eps[i])
		}
	}

	for i, want := range payloads {
		if !bytes.Equal(got[i], want) {
			t.Fatalf("payload %d mismatch: len got=%d want=%d", i, len(got[i]), len(want))
		}
	}

	// server 侧认证 accept 的 endpoint.DstToString() 必须带 "ws://" 前缀，
	// 否则会被
	// multibind.TransportNameForEndpoint 误判为 "udp" 传输层。
	for i, ep := range gotEps {
		if ep == nil {
			t.Fatalf("packet %d: nil endpoint", i)
		}
		if got, want := ep.DstToString(), "ws://"; !strings.HasPrefix(got, want) {
			t.Fatalf("packet %d: passive-side endpoint DstToString()=%q must have prefix %q so multibind.TransportNameForEndpoint classifies it as ws, not udp", i, got, want)
		}
	}
	serverEndpoint := gotEps[0].(*PeerEndpoint)
	if serverEndpoint.currentPool().dialer != nil {
		t.Fatal("PASSIVE server created a reverse dialer")
	}

	reply := wgPacket(2, 92)
	if err := server.Send([][]byte{reply}, gotEps[0]); err != nil {
		t.Fatalf("passive reply: %v", err)
	}
	replyPackets := [][]byte{make([]byte, 256)}
	replySizes := make([]int, 1)
	replyEndpoints := make([]conn.Endpoint, 1)
	n, err := client.recvFunc(replyPackets, replySizes, replyEndpoints)
	if err != nil || n != 1 || !bytes.Equal(replyPackets[0][:replySizes[0]], reply) {
		t.Fatalf("client passive reply n=%d err=%v", n, err)
	}

	maxPacket := wgPacket(4, maxTLVPacketSize)
	if err := client.Send([][]byte{maxPacket}, ep); err != nil {
		t.Fatalf("65535-byte send: %v", err)
	}
	n, err = fns[0](packets, sizes, eps)
	if err != nil || n != 1 || sizes[0] != maxTLVPacketSize {
		t.Fatalf("65535-byte receive n=%d size=%d err=%v", n, sizes[0], err)
	}
}

func mustWSURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	_, parsed, err := canonicalWSTransURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
