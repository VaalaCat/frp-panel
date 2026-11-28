package ws

import (
	"errors"
	"sync"
	"time"
)

type replayNonce struct {
	value     string
	expiresAt time.Time
}

type peerReplayNonces struct {
	known map[string]time.Time
	order []replayNonce
}

type ReplayWindow struct {
	mu           sync.Mutex
	ttl          time.Duration
	perPeerLimit int
	now          func() time.Time
	byPeer       map[uint32]*peerReplayNonces
}

func NewReplayWindow(ttl time.Duration, perPeerLimit int, now func() time.Time) *ReplayWindow {
	if now == nil {
		now = time.Now
	}
	return &ReplayWindow{ttl: ttl, perPeerLimit: perPeerLimit, now: now, byPeer: make(map[uint32]*peerReplayNonces)}
}

func (w *ReplayWindow) CheckAndRemember(peerID uint32, nonce [authNonceBytes]byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	now := w.now()
	peer := w.byPeer[peerID]
	if peer == nil {
		peer = &peerReplayNonces{known: make(map[string]time.Time)}
		w.byPeer[peerID] = peer
	}
	w.removeExpired(peer, now)
	key := string(nonce[:])
	if _, exists := peer.known[key]; exists {
		return errors.New("replayed websocket transport auth nonce")
	}
	if len(peer.order) == w.perPeerLimit {
		w.removeOldest(peer)
	}
	expiresAt := now.Add(w.ttl)
	peer.known[key] = expiresAt
	peer.order = append(peer.order, replayNonce{value: key, expiresAt: expiresAt})
	return nil
}

func (w *ReplayWindow) Reset() {
	w.mu.Lock()
	w.byPeer = make(map[uint32]*peerReplayNonces)
	w.mu.Unlock()
}

func (w *ReplayWindow) removeExpired(peer *peerReplayNonces, now time.Time) {
	firstLive := 0
	for firstLive < len(peer.order) && !peer.order[firstLive].expiresAt.After(now) {
		delete(peer.known, peer.order[firstLive].value)
		firstLive++
	}
	peer.order = peer.order[firstLive:]
}

func (w *ReplayWindow) removeOldest(peer *peerReplayNonces) {
	oldest := peer.order[0]
	delete(peer.known, oldest.value)
	peer.order = peer.order[1:]
}
