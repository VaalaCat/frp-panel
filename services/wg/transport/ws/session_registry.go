package ws

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/gorilla/websocket"
	"google.golang.org/protobuf/proto"
)

const (
	defaultRetiredSessionTTL  = 2 * time.Minute
	defaultMaxRetiredSessions = 16
)

var errReservationConsumed = errors.New("websocket lane reservation is no longer pending")

type LaneReservation interface {
	Commit(*websocket.Conn) (*ConnLane, error)
	Rollback()
}

type SessionRegistry struct {
	mu              sync.Mutex
	parent          context.Context
	incoming        chan<- incomingPacket
	laneOpts        LaneOptions
	peers           map[uint32]*peerSessionState
	now             func() time.Time
	retiredTTL      time.Duration
	maxRetired      int
	closed          bool
	sessionReplaced func()
}

type peerSessionState struct {
	current             *PeerConnPool
	retired             map[uint64]time.Time
	reservations        map[laneReservationKey]*laneReservation
	priorityReservation uint64
}

type laneReservationKey struct {
	sessionID uint64
	lane      pb.WSTransLane
	slot      uint32
}

type laneReservation struct {
	registry *SessionRegistry
	claims   *pb.WSTransAuthClaims
	endpoint *PeerEndpoint
	key      laneReservationKey
	epoch    uint64
	state    atomic.Uint32
}

func NewSessionRegistry(parent context.Context, incoming chan<- incomingPacket, laneOpts LaneOptions) *SessionRegistry {
	if parent == nil {
		parent = context.Background()
	}
	return &SessionRegistry{
		parent: parent, incoming: incoming, laneOpts: laneOpts,
		peers: make(map[uint32]*peerSessionState), now: time.Now,
		retiredTTL: defaultRetiredSessionTTL, maxRetired: defaultMaxRetiredSessions,
	}
}

func (r *SessionRegistry) Reserve(claims *pb.WSTransAuthClaims, endpoint *PeerEndpoint) (LaneReservation, error) {
	if claims == nil || endpoint == nil || claims.GetSourceWireguardId() == 0 || claims.GetSourceWireguardId() != endpoint.peerID || claims.GetSessionId() == 0 {
		return nil, errors.New("invalid websocket lane reservation identity")
	}
	if err := validateLaneSlot(claims.GetLane(), claims.GetSlot()); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, errors.New("websocket session registry is closed")
	}
	peer := r.peerStateLocked(claims.GetSourceWireguardId())
	r.expireRetiredLocked(peer)
	if _, retired := peer.retired[claims.GetSessionId()]; retired {
		return nil, errors.New("websocket transport session is retired")
	}
	if claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_DATA && (peer.current == nil || peer.current.endpoint != endpoint || peer.current.session() != claims.GetSessionId()) {
		return nil, errors.New("websocket data lane requires the current priority session")
	}
	key := laneReservationKey{sessionID: claims.GetSessionId(), lane: claims.GetLane(), slot: claims.GetSlot()}
	if _, exists := peer.reservations[key]; exists {
		return nil, errors.New("websocket lane already reserved")
	}
	reservation := &laneReservation{registry: r, claims: proto.Clone(claims).(*pb.WSTransAuthClaims), endpoint: endpoint, key: key}
	if claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_PRIORITY && (peer.current == nil || peer.current.endpoint != endpoint || peer.current.session() != claims.GetSessionId()) {
		peer.priorityReservation++
		reservation.epoch = peer.priorityReservation
	}
	peer.reservations[key] = reservation
	return reservation, nil
}

func (r *SessionRegistry) peerStateLocked(peerID uint32) *peerSessionState {
	peer := r.peers[peerID]
	if peer == nil {
		peer = &peerSessionState{retired: make(map[uint64]time.Time), reservations: make(map[laneReservationKey]*laneReservation)}
		r.peers[peerID] = peer
	}
	return peer
}

func (r *SessionRegistry) expireRetiredLocked(peer *peerSessionState) {
	cutoff := r.now().Add(-r.retiredTTL)
	for sessionID, retiredAt := range peer.retired {
		if !retiredAt.After(cutoff) {
			delete(peer.retired, sessionID)
		}
	}
}

func (r *SessionRegistry) currentPool(peerID uint32) *PeerConnPool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if peer := r.peers[peerID]; peer != nil {
		return peer.current
	}
	return nil
}

func (reservation *laneReservation) Commit(conn *websocket.Conn) (*ConnLane, error) {
	if conn == nil || !reservation.state.CompareAndSwap(0, 1) {
		return nil, errReservationConsumed
	}
	r := reservation.registry
	var oldLane *ConnLane
	var oldPools []*PeerConnPool
	var failedPool *PeerConnPool
	r.mu.Lock()
	peer := r.peers[reservation.claims.GetSourceWireguardId()]
	if r.closed || peer == nil || peer.reservations[reservation.key] != reservation {
		r.mu.Unlock()
		return nil, errors.New("websocket lane reservation is no longer valid")
	}
	delete(peer.reservations, reservation.key)
	reservation.endpoint.lifecycle.Lock()
	if reservation.endpoint.retired {
		reservation.endpoint.lifecycle.Unlock()
		r.mu.Unlock()
		return nil, errors.New("websocket transport endpoint is retired")
	}
	pool := peer.current
	newSession := reservation.claims.GetLane() == pb.WSTransLane_WS_TRANS_LANE_PRIORITY && (pool == nil || pool.endpoint != reservation.endpoint || pool.session() != reservation.claims.GetSessionId())
	if newSession {
		if reservation.epoch != peer.priorityReservation {
			reservation.endpoint.lifecycle.Unlock()
			r.mu.Unlock()
			return nil, errors.New("websocket priority reservation was superseded")
		}
		var err error
		pool, err = reservation.endpoint.makeSessionPool(r.parent, r.incoming)
		if err != nil {
			reservation.endpoint.lifecycle.Unlock()
			r.mu.Unlock()
			return nil, err
		}
		lane, replaced, err := pool.swapIncomingLane(reservation.claims, conn, r.laneOpts)
		if err != nil {
			failedPool = pool
			reservation.endpoint.lifecycle.Unlock()
			r.mu.Unlock()
			_ = failedPool.Close()
			return nil, err
		}
		oldLane = replaced
		previousCurrent := peer.current
		displaced := reservation.endpoint.pool
		reservation.endpoint.pool = pool
		peer.current = pool
		replacedSession := false
		for _, oldPool := range []*PeerConnPool{previousCurrent, displaced} {
			if oldPool == nil || oldPool == pool || containsPool(oldPools, oldPool) {
				continue
			}
			oldPools = append(oldPools, oldPool)
			if oldPool.session() != reservation.claims.GetSessionId() {
				replacedSession = true
				r.retireLocked(peer, oldPool.session())
			}
		}
		reservation.endpoint.lifecycle.Unlock()
		r.mu.Unlock()
		if replacedSession && r.sessionReplaced != nil {
			r.sessionReplaced()
		}
		lane.Start()
		closeReplacedSessionObjects(oldLane, oldPools)
		return lane, nil
	}
	if pool == nil || pool.endpoint != reservation.endpoint || reservation.endpoint.pool != pool || pool.session() != reservation.claims.GetSessionId() {
		reservation.endpoint.lifecycle.Unlock()
		r.mu.Unlock()
		return nil, errors.New("websocket transport session changed")
	}
	lane, oldLane, err := pool.swapIncomingLane(reservation.claims, conn, r.laneOpts)
	reservation.endpoint.lifecycle.Unlock()
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	lane.Start()
	closeReplacedSessionObjects(oldLane, nil)
	return lane, nil
}

func closeReplacedSessionObjects(oldLane *ConnLane, oldPools []*PeerConnPool) {
	if oldLane != nil {
		_ = oldLane.Close()
	}
	for _, oldPool := range oldPools {
		_ = oldPool.Close()
	}
}

func (r *SessionRegistry) RemoveEndpoint(endpoint *PeerEndpoint) *PeerConnPool {
	if endpoint == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	peer := r.peers[endpoint.peerID]
	if peer == nil {
		return nil
	}
	for key, reservation := range peer.reservations {
		if reservation.endpoint == endpoint {
			delete(peer.reservations, key)
		}
	}
	var removed *PeerConnPool
	if peer.current != nil && peer.current.endpoint == endpoint {
		removed = peer.current
		peer.current = nil
	}
	if peer.current == nil && len(peer.reservations) == 0 {
		delete(r.peers, endpoint.peerID)
	}
	return removed
}

func containsPool(pools []*PeerConnPool, candidate *PeerConnPool) bool {
	for _, pool := range pools {
		if pool == candidate {
			return true
		}
	}
	return false
}

func (r *SessionRegistry) retireLocked(peer *peerSessionState, sessionID uint64) {
	if sessionID == 0 {
		return
	}
	peer.retired[sessionID] = r.now()
	for len(peer.retired) > r.maxRetired {
		var oldestID uint64
		var oldest time.Time
		for id, retiredAt := range peer.retired {
			if oldestID == 0 || retiredAt.Before(oldest) {
				oldestID, oldest = id, retiredAt
			}
		}
		delete(peer.retired, oldestID)
	}
}

func (reservation *laneReservation) Rollback() {
	if !reservation.state.CompareAndSwap(0, 2) {
		return
	}
	r := reservation.registry
	r.mu.Lock()
	if peer := r.peers[reservation.claims.GetSourceWireguardId()]; peer != nil && peer.reservations[reservation.key] == reservation {
		delete(peer.reservations, reservation.key)
	}
	r.mu.Unlock()
}

func (r *SessionRegistry) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	pools := make([]*PeerConnPool, 0, len(r.peers))
	for _, peer := range r.peers {
		if peer.current != nil {
			pools = append(pools, peer.current)
		}
	}
	r.peers = make(map[uint32]*peerSessionState)
	r.mu.Unlock()
	for _, pool := range pools {
		_ = pool.Close()
	}
	return nil
}
