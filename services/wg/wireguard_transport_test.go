//go:build !windows

package wg

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/wg/transport/ws"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/tuntest"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"google.golang.org/protobuf/proto"
)

func TestBuildWSTransPeerTargetsIncludesActiveAndPassive(t *testing.T) {
	active := newWSTargetPeer(t, 2, "ws://active.example", "10.0.0.2/32")
	passive := newWSTargetPeer(t, 3, "", "10.0.0.3/32")
	udp := newWSTargetPeer(t, 4, "", "10.0.0.4/32")
	udp.Endpoint = &pb.Endpoint{Type: defs.TransportUDP, Host: "192.0.2.4", Port: 51820}

	targets, err := buildWSTransPeerTargets([]*defs.WireGuardPeerConfig{active, passive, udp})
	if err != nil {
		t.Fatalf("buildWSTransPeerTargets: %v", err)
	}
	if len(targets) != 3 {
		t.Fatalf("targets = %d, want 3", len(targets))
	}
	if targets[0].DialURL == nil || targets[0].DialURL.String() != "ws://active.example" {
		t.Fatalf("active target missing raw UAPI URL: %+v", targets[0])
	}
	if targets[1].DialURL != nil || targets[2].DialURL != nil {
		t.Fatal("passive or UDP peer unexpectedly received a WS DialURL")
	}
}

func TestBuildWSTransPeerTargetsRejectsInvalidConfig(t *testing.T) {
	valid := newWSTargetPeer(t, 2, "ws://peer.example", "10.0.0.2/32")
	duplicateID := newWSTargetPeer(t, 2, "ws://other.example", "10.0.0.3/32")
	duplicateURL := newWSTargetPeer(t, 3, "ws://peer.example"+defs.DefaultWSHandlerPath+"#other", "10.0.0.3/32")
	missingKey := newWSTargetPeer(t, 4, "", "10.0.0.4/32")
	missingKey.PublicKey = ""
	badKey := newWSTargetPeer(t, 5, "", "10.0.0.5/32")
	badKey.PublicKey = "invalid"
	badURL := newWSTargetPeer(t, 6, "https://peer.example", "10.0.0.6/32")
	tests := []struct {
		name  string
		peers []*defs.WireGuardPeerConfig
	}{
		{name: "duplicate ID", peers: []*defs.WireGuardPeerConfig{valid, duplicateID}},
		{name: "canonical URL collision", peers: []*defs.WireGuardPeerConfig{valid, duplicateURL}},
		{name: "missing key", peers: []*defs.WireGuardPeerConfig{missingKey}},
		{name: "malformed key", peers: []*defs.WireGuardPeerConfig{badKey}},
		{name: "non websocket URL", peers: []*defs.WireGuardPeerConfig{badURL}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := buildWSTransPeerTargets(tt.peers); err == nil {
				t.Fatal("invalid peer config unexpectedly succeeded")
			}
		})
	}
}

func TestApplyPeersWithWSTargetsPublishesRollsBackAndReusesEndpoints(t *testing.T) {
	bind := newWGTargetTestBind(t)
	w := &wireGuard{wsBind: bind}
	oldPeer := newWSTargetPeer(t, 2, "ws://old.example", "10.0.0.2/32")
	if err := w.applyPeersWithWSTargets([]*defs.WireGuardPeerConfig{oldPeer}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	oldEndpoint, err := bind.ParseEndpoint("ws://old.example")
	if err != nil {
		t.Fatal(err)
	}

	allowedOnly := cloneWSTargetPeer(oldPeer)
	allowedOnly.AllowedIps = []string{"10.1.0.0/16"}
	if err := w.applyPeersWithWSTargets([]*defs.WireGuardPeerConfig{allowedOnly}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	reusedEndpoint, err := bind.ParseEndpoint("ws://old.example")
	if err != nil || reusedEndpoint != oldEndpoint {
		t.Fatalf("AllowedIPs-only update did not preserve endpoint: endpoint=%p err=%v", reusedEndpoint, err)
	}

	changed := cloneWSTargetPeer(oldPeer)
	changed.Endpoint.Uri = "ws://new.example"
	applyErr := errors.New("IpcSet failed")
	if err := w.applyPeersWithWSTargets([]*defs.WireGuardPeerConfig{changed}, func() error {
		if _, err := bind.ParseEndpoint("ws://new.example"); err != nil {
			t.Fatalf("ParseEndpoint during staged apply: %v", err)
		}
		return applyErr
	}); !errors.Is(err, applyErr) {
		t.Fatalf("apply error = %v, want %v", err, applyErr)
	}
	rolledBack, err := bind.ParseEndpoint("ws://old.example")
	if err != nil || rolledBack != oldEndpoint {
		t.Fatalf("failed apply did not preserve old endpoint: endpoint=%p err=%v", rolledBack, err)
	}
	if _, err := bind.ParseEndpoint("ws://new.example"); err == nil {
		t.Fatal("failed apply left new endpoint published")
	}

	if err := w.applyPeersWithWSTargets([]*defs.WireGuardPeerConfig{changed}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := bind.ParseEndpoint("ws://old.example"); err == nil {
		t.Fatal("successful endpoint change left old URL active")
	}
	newEndpoint, err := bind.ParseEndpoint("ws://new.example")
	if err != nil || newEndpoint == oldEndpoint {
		t.Fatalf("endpoint change did not replace stable endpoint: endpoint=%p err=%v", newEndpoint, err)
	}

	if err := w.applyPeersWithWSTargets(nil, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := bind.ParseEndpoint("ws://new.example"); err == nil {
		t.Fatal("empty peer apply did not clear active targets")
	}
}

func TestUpdatePeerActiveToPassiveRecreatesDevicePeer(t *testing.T) {
	oldPeer := newWSTargetPeer(t, 2, "ws://old.example", "10.0.0.2/32")
	passive := cloneWSTargetPeer(oldPeer)
	passive.Endpoint = nil
	builder := NewUAPIBuilder()
	appendPeerUpdate(builder, oldPeer, passive)
	assertPeerRecreatedWithFullConfig(t, builder.Build(), passive)
}

func TestPeerUpdateUDPToPassiveClearsDeviceEndpoint(t *testing.T) {
	for _, operation := range []string{"UpdatePeer", "PatchPeers"} {
		t.Run(operation, func(t *testing.T) {
			peer := newWSTargetPeer(t, 2, "", "10.0.0.2/32")
			peer.Endpoint = &pb.Endpoint{Type: defs.TransportUDP, Host: "127.0.0.1", Port: 51820}
			dev := device.NewDevice(tuntest.NewChannelTUN().TUN(), conn.NewDefaultBind(), device.NewLogger(device.LogLevelError, ""))
			t.Cleanup(dev.Close)
			require.NoError(t, dev.IpcSet(NewUAPIBuilder().AddPeerConfig(peer).Build()))
			w := &wireGuard{
				ifce: &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
					Peers: []*pb.WireGuardPeerConfig{peer.WireGuardPeerConfig},
				}},
				wgDevice:      dev,
				peerDirectory: make(map[uint32]*pb.WireGuardPeerConfig),
				svcLogger:     logrus.NewEntry(logrus.New()),
			}
			update := func(next *defs.WireGuardPeerConfig) {
				t.Helper()
				if operation == "UpdatePeer" {
					require.NoError(t, w.UpdatePeer(next))
				} else {
					_, err := w.PatchPeers([]*defs.WireGuardPeerConfig{next})
					require.NoError(t, err)
				}
			}
			passive := cloneWSTargetPeer(peer)
			passive.Endpoint = nil
			update(passive)
			uapi, err := dev.IpcGet()
			require.NoError(t, err)
			require.NotContains(t, uapi, "endpoint=", "PASSIVE must retire the configured UDP destination")
			require.Contains(t, uapi, "allowed_ip=10.0.0.2/32")

			// 模拟被动 peer 已学到远端地址；后续仅改路由必须保留该地址。
			require.NoError(t, dev.IpcSet(NewUAPIBuilder().UpdatePeerConfig(peer).Build()))
			passive = cloneWSTargetPeer(passive)
			passive.AllowedIps = []string{"10.0.0.3/32"}
			update(passive)
			uapi, err = dev.IpcGet()
			require.NoError(t, err)
			require.Contains(t, uapi, "endpoint=127.0.0.1:51820")
			require.Contains(t, uapi, "allowed_ip=10.0.0.3/32")
			require.NotContains(t, uapi, "allowed_ip=10.0.0.2/32")
		})
	}
}

func TestUpdateAdjs_TransportChangeClearsPassiveLearnedEndpoint(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		oldTransport string
		newTransport string
		wantClear    bool
	}{
		{name: "UDP to WS", oldTransport: defs.TransportUDP, newTransport: defs.TransportWS, wantClear: true},
		{name: "WS to UDP", oldTransport: defs.TransportWS, newTransport: defs.TransportUDP, wantClear: true},
		{name: "unchanged transport keeps learned address", oldTransport: defs.TransportUDP, newTransport: defs.TransportUDP},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			passive := newWSTargetPeer(t, 2, "", "10.0.0.2/32")
			dev := device.NewDevice(tuntest.NewChannelTUN().TUN(), conn.NewDefaultBind(), device.NewLogger(device.LogLevelError, ""))
			t.Cleanup(dev.Close)
			learned := cloneWSTargetPeer(passive)
			learned.Endpoint = &pb.Endpoint{Type: defs.TransportUDP, Host: "127.0.0.1", Port: 51820}
			require.NoError(t, dev.IpcSet(NewUAPIBuilder().AddPeerConfig(learned).Build()))
			adjs := func(transport string) map[uint32]*pb.WireGuardLinks {
				return map[uint32]*pb.WireGuardLinks{
					1: {Links: []*pb.WireGuardLink{{ToWireguardId: 2, DialMode: pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE}}},
					2: {Links: []*pb.WireGuardLink{{ToWireguardId: 1, ToEndpoint: &pb.Endpoint{Type: transport}}}},
				}
			}
			w := &wireGuard{
				ifce: &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
					Id: 1, Peers: []*pb.WireGuardPeerConfig{passive.WireGuardPeerConfig}, Adjs: adjs(scenario.oldTransport),
				}},
				wgDevice: dev, peerDirectory: make(map[uint32]*pb.WireGuardPeerConfig),
				preconnectPeers: make(map[uint32]struct{}), svcLogger: logrus.NewEntry(logrus.New()),
			}
			require.NoError(t, w.UpdateAdjs(adjs(scenario.newTransport)))
			uapi, err := dev.IpcGet()
			require.NoError(t, err)
			require.Contains(t, uapi, "allowed_ip=10.0.0.2/32")
			if scenario.wantClear {
				require.NotContains(t, uapi, "endpoint=", "passive peer must stop sending to its old learned address when transport changes")
			} else {
				require.Contains(t, uapi, "endpoint=127.0.0.1:51820")
			}
		})
	}
}

func TestPatchPeersActiveToNonWSRecreatesDevicePeer(t *testing.T) {
	oldPeer := newWSTargetPeer(t, 2, "ws://old.example", "10.0.0.2/32")
	udp := cloneWSTargetPeer(oldPeer)
	udp.Endpoint = &pb.Endpoint{Type: defs.TransportUDP, Host: "127.0.0.1", Port: 51820}
	builder := NewUAPIBuilder()
	appendPeerUpdate(builder, oldPeer, udp)
	assertPeerRecreatedWithFullConfig(t, builder.Build(), udp)
}

func TestPeerUpdateUDPToWSStartsFreshHandshake(t *testing.T) {
	oldPeer := newWSTargetPeer(t, 2, "", "10.0.0.2/32")
	oldPeer.Endpoint = &pb.Endpoint{Type: defs.TransportUDP, Host: "127.0.0.1", Port: 51820}
	websocket := cloneWSTargetPeer(oldPeer)
	websocket.Endpoint = &pb.Endpoint{Type: defs.TransportWS, Uri: "ws://peer.example"}
	builder := NewUAPIBuilder()
	appendPeerUpdate(builder, oldPeer, websocket)
	assertPeerRecreatedWithFullConfig(t, builder.Build(), websocket)
}

func TestPeerUpdateWithinWSTransportUsesUpdateOnly(t *testing.T) {
	oldPeer := newWSTargetPeer(t, 2, "ws://old.example", "10.0.0.2/32")
	newPeer := cloneWSTargetPeer(oldPeer)
	newPeer.Endpoint.Uri = "ws://new.example"
	builder := NewUAPIBuilder()
	appendPeerUpdate(builder, oldPeer, newPeer)
	uapi := builder.Build()
	if strings.Count(uapi, "public_key=") != 1 || !strings.Contains(uapi, "update_only=true") {
		t.Fatalf("WS-to-WS update must remain update-only:\n%s", uapi)
	}
	if strings.Contains(uapi, "remove=true") {
		t.Fatalf("WS-to-WS update unexpectedly recreated peer:\n%s", uapi)
	}
}

func TestPeerUpdateLegacyWSFormsToPassiveRecreatesDevicePeer(t *testing.T) {
	tests := []struct {
		name     string
		typeName string
		uri      string
	}{
		{name: "empty type ws URI", uri: "ws://old.example"},
		{name: "empty type wss URI", uri: "wss://old.example"},
		{name: "wss type", typeName: "wss", uri: "wss://old.example"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldPeer := newWSTargetPeer(t, 2, tt.uri, "10.0.0.2/32")
			oldPeer.Endpoint.Type = tt.typeName
			passive := cloneWSTargetPeer(oldPeer)
			passive.Endpoint = nil
			builder := NewUAPIBuilder()
			appendPeerUpdate(builder, oldPeer, passive)
			assertPeerRecreatedWithFullConfig(t, builder.Build(), passive)
		})
	}
}

func TestPeerUpdateLegacyWSFormsWithinWSTransportUsesUpdateOnly(t *testing.T) {
	oldPeer := newWSTargetPeer(t, 2, "ws://old.example", "10.0.0.2/32")
	oldPeer.Endpoint.Type = ""
	newPeer := cloneWSTargetPeer(oldPeer)
	newPeer.Endpoint.Type = "wss"
	newPeer.Endpoint.Uri = "wss://new.example"
	builder := NewUAPIBuilder()
	appendPeerUpdate(builder, oldPeer, newPeer)
	uapi := builder.Build()
	if strings.Count(uapi, "public_key=") != 1 || !strings.Contains(uapi, "update_only=true") {
		t.Fatalf("compatible WS-to-WS update must remain update-only:\n%s", uapi)
	}
	if strings.Contains(uapi, "remove=true") {
		t.Fatalf("compatible WS-to-WS update unexpectedly recreated peer:\n%s", uapi)
	}
}

func TestPreconnectWSTargetPublishedBeforeDeviceApply(t *testing.T) {
	bind := newWGTargetTestBind(t)
	peer := newWSTargetPeer(t, 2, "ws://preconnect.example", "10.0.0.2/32")
	w := newPreconnectTargetTestWireGuard(bind, nil, map[uint32]*pb.WireGuardPeerConfig{
		2: proto.Clone(peer.WireGuardPeerConfig).(*pb.WireGuardPeerConfig),
	}, map[uint32]struct{}{}, 2)

	called := false
	err := w.ensureConnectablePeersWithApplyLocked(func(uapi string) error {
		called = true
		if _, err := bind.ParseEndpoint("ws://preconnect.example"); err != nil {
			t.Fatalf("staged WS target not published before device apply: %v", err)
		}
		if len(w.ifce.GetPeers()) != 0 || len(w.preconnectPeers) != 0 {
			t.Fatal("preconnect live state changed before device apply committed")
		}
		if !strings.Contains(uapi, "public_key=") {
			t.Fatalf("device apply missing peer add:\n%s", uapi)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !called || len(w.ifce.GetPeers()) != 1 {
		t.Fatalf("successful apply not committed: called=%v peers=%d", called, len(w.ifce.GetPeers()))
	}
	if _, ok := w.preconnectPeers[2]; !ok {
		t.Fatal("successful apply did not commit preconnect peer id")
	}
}

func TestPreconnectWSTargetRemovalCommitsAfterApply(t *testing.T) {
	bind := newWGTargetTestBind(t)
	peer := newWSTargetPeer(t, 2, "ws://removed.example", "10.0.0.2/32")
	peer.AllowedIps = nil
	if err := (&wireGuard{wsBind: bind}).applyPeersWithWSTargets([]*defs.WireGuardPeerConfig{peer}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	w := newPreconnectTargetTestWireGuard(bind, []*pb.WireGuardPeerConfig{peer.WireGuardPeerConfig}, nil, map[uint32]struct{}{2: {}}, 99)

	err := w.ensureConnectablePeersWithApplyLocked(func(uapi string) error {
		if len(w.ifce.GetPeers()) != 1 {
			t.Fatal("peer removed from live state before device apply committed")
		}
		if _, ok := w.preconnectPeers[2]; !ok {
			t.Fatal("preconnect id removed before device apply committed")
		}
		if !strings.Contains(uapi, "remove=true") {
			t.Fatalf("device apply missing peer removal:\n%s", uapi)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(w.ifce.GetPeers()) != 0 || len(w.preconnectPeers) != 0 {
		t.Fatal("successful removal did not commit live state")
	}
	if _, err := bind.ParseEndpoint("ws://removed.example"); err == nil {
		t.Fatal("successful removal left old WS target active")
	}
}

func TestPreconnectWSTargetFailureRollsBackAllState(t *testing.T) {
	bind := newWGTargetTestBind(t)
	oldPeer := newWSTargetPeer(t, 3, "ws://existing.example", "10.0.0.3/32")
	oldPeer.AllowedIps = nil
	newPeer := newWSTargetPeer(t, 2, "ws://staged.example", "10.0.0.2/32")
	if err := (&wireGuard{wsBind: bind}).applyPeersWithWSTargets([]*defs.WireGuardPeerConfig{oldPeer}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	w := newPreconnectTargetTestWireGuard(bind, []*pb.WireGuardPeerConfig{oldPeer.WireGuardPeerConfig}, map[uint32]*pb.WireGuardPeerConfig{
		2: proto.Clone(newPeer.WireGuardPeerConfig).(*pb.WireGuardPeerConfig),
		3: proto.Clone(oldPeer.WireGuardPeerConfig).(*pb.WireGuardPeerConfig),
	}, map[uint32]struct{}{3: {}}, 2, 3)
	applyErr := errors.New("device apply failed")

	err := w.ensureConnectablePeersWithApplyLocked(func(string) error {
		if _, err := bind.ParseEndpoint("ws://staged.example"); err != nil {
			t.Fatalf("staged target unavailable during device apply: %v", err)
		}
		return applyErr
	})
	if !errors.Is(err, applyErr) {
		t.Fatalf("apply error = %v, want %v", err, applyErr)
	}
	if len(w.ifce.GetPeers()) != 1 || w.ifce.GetPeers()[0].GetId() != 3 {
		t.Fatalf("failed apply changed peers: %+v", w.ifce.GetPeers())
	}
	if len(w.preconnectPeers) != 1 {
		t.Fatalf("failed apply changed preconnect ids: %+v", w.preconnectPeers)
	}
	if _, ok := w.preconnectPeers[3]; !ok {
		t.Fatal("failed apply removed existing preconnect id")
	}
	if _, err := bind.ParseEndpoint("ws://existing.example"); err != nil {
		t.Fatalf("failed apply lost existing target: %v", err)
	}
	if _, err := bind.ParseEndpoint("ws://staged.example"); err == nil {
		t.Fatal("failed apply left staged target active")
	}
}

func newPreconnectTargetTestWireGuard(
	bind *ws.WSBind,
	peers []*pb.WireGuardPeerConfig,
	directory map[uint32]*pb.WireGuardPeerConfig,
	preconnect map[uint32]struct{},
	connectableIDs ...uint32,
) *wireGuard {
	links := make([]*pb.WireGuardLink, 0, len(connectableIDs))
	for _, id := range connectableIDs {
		endpoint := &pb.Endpoint{Type: defs.TransportUDP, Host: "127.0.0.1", Port: 51820}
		if peer := directory[id]; peer != nil && peer.GetEndpoint() != nil {
			endpoint = proto.Clone(peer.GetEndpoint()).(*pb.Endpoint)
		}
		links = append(links, &pb.WireGuardLink{ToWireguardId: id, ToEndpoint: endpoint})
	}
	if directory == nil {
		directory = make(map[uint32]*pb.WireGuardPeerConfig)
	}
	return &wireGuard{
		ifce: &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			Id:    1,
			Peers: peers,
			Adjs:  map[uint32]*pb.WireGuardLinks{1: {Links: links}},
		}},
		peerDirectory:   directory,
		preconnectPeers: preconnect,
		wsBind:          bind,
		svcLogger:       logrus.NewEntry(logrus.New()),
	}
}

func assertPeerRecreatedWithFullConfig(t *testing.T, uapi string, peer *defs.WireGuardPeerConfig) {
	t.Helper()
	if strings.Count(uapi, "public_key=") != 2 {
		t.Fatalf("recreate UAPI must contain two peer sections:\n%s", uapi)
	}
	removeAt := strings.Index(uapi, "remove=true")
	secondPeerAt := strings.LastIndex(uapi, "public_key=")
	if removeAt < 0 || removeAt > secondPeerAt {
		t.Fatalf("remove section must precede full add section:\n%s", uapi)
	}
	if strings.Contains(uapi, "update_only=true") {
		t.Fatalf("recreated peer must not use update_only:\n%s", uapi)
	}
	for _, want := range []string{"replace_allowed_ips=true", "allowed_ip=" + peer.GetAllowedIps()[0]} {
		if !strings.Contains(uapi, want) {
			t.Fatalf("recreated peer missing %q:\n%s", want, uapi)
		}
	}
}

func TestWireGuardStartPartialCleanupClosesWSTargetBind(t *testing.T) {
	bind := newWGTargetTestBind(t)
	receivers, _, err := bind.Open(0)
	if err != nil {
		t.Fatal(err)
	}
	peerPrivate, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	dialURL, err := url.Parse("ws://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bind.ReplacePeerTargets([]ws.PeerTarget{{PeerID: 2, PublicKey: peerPrivate.PublicKey(), DialURL: dialURL}}); err != nil {
		t.Fatal(err)
	}
	if _, err := bind.ParseEndpoint(dialURL.String()); err != nil {
		t.Fatal(err)
	}
	w := &wireGuard{
		ifce:         &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{}},
		wsBind:       bind,
		useGvisorNet: true,
		svcLogger:    logrus.NewEntry(logrus.New()),
		cancel:       func() {},
	}
	w.cleanupPartialStartLocked()
	if stats := bind.Stats(); stats.ActivePeerPools != 0 || stats.ActiveConns != 0 || stats.QueuedBytes != 0 {
		t.Fatalf("partial cleanup retained websocket pool resources: %+v", stats)
	}

	packets := [][]byte{make([]byte, 1)}
	sizes := make([]int, 1)
	endpoints := make([]conn.Endpoint, 1)
	if _, err := receivers[0](packets, sizes, endpoints); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("receive after partial cleanup error = %v, want net.ErrClosed", err)
	}
}

func TestWireGuardStartFailureClosesWSServerAndClearsTransports(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	keys := GenerateKeys()
	parent := app.NewContext(context.Background(), nil)
	child, cancel := parent.CopyWithCancel()
	w := &wireGuard{
		ifce: &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			Id: 1, NetworkId: 1, PrivateKey: keys.PrivateKeyBase64,
			LocalAddress: "not-a-prefix", ListenPort: uint32(port), WsListenPort: uint32(port),
		}},
		parentCtx: parent, ctx: child, cancel: cancel, useGvisorNet: true,
		svcLogger: logrus.NewEntry(logrus.New()),
	}
	if err := w.Start(); err == nil {
		t.Fatal("invalid netstack prefix unexpectedly started")
	}
	if w.wsBind != nil || w.multiBind != nil || w.wsHTTPServer != nil || w.running {
		t.Fatalf("failed Start retained transports: bind=%p multi=%p server=%p running=%v", w.wsBind, w.multiBind, w.wsHTTPServer, w.running)
	}
	rebound, err := net.Listen("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("failed Start retained websocket listener: %v", err)
	}
	_ = rebound.Close()
}

func newWSTargetPeer(t *testing.T, id uint32, rawURL string, allowedIP string) *defs.WireGuardPeerConfig {
	t.Helper()
	privateKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	peer := &pb.WireGuardPeerConfig{Id: id, PublicKey: privateKey.PublicKey().String(), AllowedIps: []string{allowedIP}}
	if rawURL != "" {
		peer.Endpoint = &pb.Endpoint{Type: defs.TransportWS, Uri: rawURL}
	}
	return &defs.WireGuardPeerConfig{WireGuardPeerConfig: peer}
}

func cloneWSTargetPeer(peer *defs.WireGuardPeerConfig) *defs.WireGuardPeerConfig {
	cloned := proto.Clone(peer.WireGuardPeerConfig).(*pb.WireGuardPeerConfig)
	cloned.AllowedIps = append([]string(nil), peer.GetAllowedIps()...)
	return &defs.WireGuardPeerConfig{WireGuardPeerConfig: cloned}
}

func newWGTargetTestBind(t *testing.T) *ws.WSBind {
	t.Helper()
	privateKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	bind, err := ws.NewWSBind(nil, ws.TransportIdentity{NetworkID: 1, WireGuardID: 1, PrivateKey: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	return bind
}

// 问题 1：监听失败必须被 startWSHTTPServer 返回（旧实现吞在后台 goroutine → Start 恒成功）。
func TestStartWSHTTPServer_SurfacesListenError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	addr := fmt.Sprintf("127.0.0.1:%d", port)

	srv1, err1 := startWSHTTPServer(addr, http.NewServeMux())
	if err1 != nil {
		t.Fatalf("first server should bind, got %v", err1)
	}
	defer srv1.Close()

	srv2, err2 := startWSHTTPServer(addr, http.NewServeMux())
	if err2 == nil {
		srv2.Close()
		t.Fatal("second bind on same port must surface listen error, got nil")
	}
	if srv2 != nil {
		t.Fatal("failed startWSHTTPServer must return nil server")
	}
}

// 问题 1b/T3/N1：重启（Stop 已 cancel 旧 ctx）时 resetRunCtxLocked 必须先 cancel 旧 ctx
// （T3：首次 Start 时释放 NewWireGuard 派生出的 child ctx，重启时对已取消的旧 ctx 是
// 幂等 no-op）、再重建出未取消的新 ctx，否则重启后 serverLoop 立刻退出。pingProber 不再
// 持有 done 字段（N1：done 改成 run() 的参数，由 Start 在 go w.pingProber.run(w.ctx.Done(), ...)
// 时传入这里重建出的新 w.ctx.Done()），因此本测试只需验证 w.ctx/w.cancel 本身被正确重建；
// pingProber 级别的重启-不泄漏回归见 ping_prober_test.go。
func TestResetRunCtxLocked_RebuildsAfterCancel(t *testing.T) {
	parent := app.NewContext(context.Background(), nil)
	child, cancel := parent.CopyWithCancel()
	w := &wireGuard{parentCtx: parent, ctx: child, cancel: cancel}

	w.cancel() // 模拟一次 Stop
	if w.ctx.Err() == nil {
		t.Fatal("old ctx should be cancelled after cancel()")
	}
	oldDone := w.ctx.Done()

	w.resetRunCtxLocked() // 重启前重建

	if w.ctx.Err() != nil {
		t.Fatal("rebuilt ctx must not be already cancelled")
	}
	select {
	case <-w.ctx.Done():
		t.Fatal("rebuilt ctx.Done() must be open")
	default:
	}
	if w.ctx.Done() == oldDone {
		t.Fatal("ctx.Done() must be refreshed to a new channel on restart")
	}
}
