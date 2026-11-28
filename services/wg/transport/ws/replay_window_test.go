package ws

import (
	"testing"
	"time"

	"github.com/sourcegraph/conc/pool"
)

func TestReplayWindowRejectsDuplicatePerPeer(t *testing.T) {
	now := time.Unix(100, 0)
	w := NewReplayWindow(authNonceTTL, authNonceLimit, func() time.Time { return now })
	nonce := [authNonceBytes]byte([]byte("0123456789abcdef"))
	if err := w.CheckAndRemember(1, nonce); err != nil {
		t.Fatal("first nonce rejected")
	}
	if err := w.CheckAndRemember(1, nonce); err == nil {
		t.Fatal("duplicate nonce accepted")
	}
	if err := w.CheckAndRemember(2, nonce); err != nil {
		t.Fatal("same nonce for a different peer rejected")
	}
}

func TestReplayWindowAllowsNonceAfterTTL(t *testing.T) {
	now := time.Unix(100, 0)
	w := NewReplayWindow(authNonceTTL, authNonceLimit, func() time.Time { return now })
	nonce := [authNonceBytes]byte([]byte("0123456789abcdef"))
	if err := w.CheckAndRemember(1, nonce); err != nil {
		t.Fatal("first nonce rejected")
	}
	now = now.Add(authNonceTTL)
	if err := w.CheckAndRemember(1, nonce); err != nil {
		t.Fatal("expired nonce was not reusable")
	}
}

func TestReplayWindowEvictsOldestAtPerPeerCapacity(t *testing.T) {
	now := time.Unix(100, 0)
	w := NewReplayWindow(authNonceTTL, authNonceLimit, func() time.Time { return now })
	for i := 0; i < authNonceLimit+1; i++ {
		nonce := [authNonceBytes]byte{}
		nonce[0], nonce[1] = byte(i>>8), byte(i)
		if err := w.CheckAndRemember(1, nonce); err != nil {
			t.Fatalf("nonce %d rejected", i)
		}
	}
	if err := w.CheckAndRemember(1, [authNonceBytes]byte{}); err != nil {
		t.Fatal("oldest nonce was not evicted after capacity overflow")
	}
}

func TestReplayWindowConcurrentDuplicateHasOneWinner(t *testing.T) {
	w := NewReplayWindow(authNonceTTL, authNonceLimit, time.Now)
	nonce := [authNonceBytes]byte([]byte("0123456789abcdef"))
	p := pool.NewWithResults[bool]().WithMaxGoroutines(32)
	for i := 0; i < 64; i++ {
		p.Go(func() bool {
			return w.CheckAndRemember(1, nonce) == nil
		})
	}
	winners := 0
	for _, accepted := range p.Wait() {
		if accepted {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("got %d winners, want 1", winners)
	}
	w.Reset()
	if err := w.CheckAndRemember(1, nonce); err != nil {
		t.Fatal("Reset did not clear remembered nonces")
	}
}
