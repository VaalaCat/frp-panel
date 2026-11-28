package ws

import (
	"net/url"
	"testing"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func TestPeerTargetIndexBuildsActiveAndPassiveTargets(t *testing.T) {
	activeKey, _ := wgtypes.GeneratePrivateKey()
	passiveKey, _ := wgtypes.GeneratePrivateKey()
	dialURL, _ := url.Parse("ws://peer.example?mode=fast#ignored")
	targets := []PeerTarget{
		{PeerID: 2, PublicKey: activeKey.PublicKey(), DialURL: dialURL},
		{PeerID: 3, PublicKey: passiveKey.PublicKey()},
	}

	index, err := BuildPeerTargetIndex(targets)
	if err != nil {
		t.Fatalf("BuildPeerTargetIndex: %v", err)
	}
	if len(index.ByID) != 2 || len(index.ByURL) != 1 {
		t.Fatalf("unexpected index sizes: ByID=%d ByURL=%d", len(index.ByID), len(index.ByURL))
	}
	canonical := "ws://peer.example" + defaultWSPath() + "?mode=fast"
	if got := index.ByURL[canonical]; got.PeerID != 2 || got.DialURL.String() != canonical {
		t.Fatalf("active target not canonicalized: %+v", got)
	}
	if index.ByID[3].DialURL != nil {
		t.Fatal("passive target unexpectedly entered the dial index")
	}

	dialURL.Host = "mutated.example"
	targets[0].PeerID = 99
	if got := index.ByID[2]; got.PeerID != 2 || got.DialURL.Host != "peer.example" {
		t.Fatalf("caller mutation changed built index: %+v", got)
	}
}

func TestPeerTargetIndexRejectsInvalidTargets(t *testing.T) {
	keyA, _ := wgtypes.GeneratePrivateKey()
	keyB, _ := wgtypes.GeneratePrivateKey()
	wsURL, _ := url.Parse("ws://peer.example")
	wssURL, _ := url.Parse("wss://peer.example")
	httpURL, _ := url.Parse("https://peer.example")
	tests := []struct {
		name    string
		targets []PeerTarget
	}{
		{name: "zero peer ID", targets: []PeerTarget{{PublicKey: keyA.PublicKey()}}},
		{name: "zero public key", targets: []PeerTarget{{PeerID: 1}}},
		{name: "non websocket URL", targets: []PeerTarget{{PeerID: 1, PublicKey: keyA.PublicKey(), DialURL: httpURL}}},
		{name: "duplicate peer ID", targets: []PeerTarget{{PeerID: 1, PublicKey: keyA.PublicKey(), DialURL: wsURL}, {PeerID: 1, PublicKey: keyB.PublicKey(), DialURL: wssURL}}},
		{name: "canonical URL collision", targets: []PeerTarget{{PeerID: 1, PublicKey: keyA.PublicKey(), DialURL: wsURL}, {PeerID: 2, PublicKey: keyB.PublicKey(), DialURL: mustURL(t, "ws://peer.example"+defaultWSPath()+"#other")}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := BuildPeerTargetIndex(tt.targets); err == nil {
				t.Fatal("invalid targets unexpectedly succeeded")
			}
		})
	}
}

func TestReplacePeerTargetsFailureKeepsPreviousIndex(t *testing.T) {
	bind := newIdentityTestBind(t)
	oldTarget := testPeerTarget(t, 2, "ws://old.example")
	if _, err := bind.ReplacePeerTargets([]PeerTarget{oldTarget}); err != nil {
		t.Fatal(err)
	}
	if _, err := bind.ReplacePeerTargets([]PeerTarget{{PeerID: 0, PublicKey: oldTarget.PublicKey}}); err == nil {
		t.Fatal("invalid replacement unexpectedly succeeded")
	}
	if _, err := bind.ParseEndpoint("ws://old.example"); err != nil {
		t.Fatalf("failed replacement changed live index: %v", err)
	}
}

func TestReplaceAndRestorePeerTargetsCopyPublishedMaps(t *testing.T) {
	bind := newIdentityTestBind(t)
	oldTarget := testPeerTarget(t, 2, "ws://old.example")
	newTarget := testPeerTarget(t, 3, "ws://new.example")
	if _, err := bind.ReplacePeerTargets([]PeerTarget{oldTarget}); err != nil {
		t.Fatal(err)
	}
	previous, err := bind.ReplacePeerTargets([]PeerTarget{newTarget})
	if err != nil {
		t.Fatal(err)
	}
	bind.RestorePeerTargets(previous)
	delete(previous.ByURL, "ws://old.example"+defaultWSPath())
	previous.ByID[2] = newTarget
	if _, err := bind.ParseEndpoint("ws://old.example"); err != nil {
		t.Fatalf("mutating returned map changed restored live index: %v", err)
	}
}

func testPeerTarget(t *testing.T, peerID uint32, rawURL string) PeerTarget {
	t.Helper()
	privateKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	return PeerTarget{PeerID: peerID, PublicKey: privateKey.PublicKey(), DialURL: mustURL(t, rawURL)}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
