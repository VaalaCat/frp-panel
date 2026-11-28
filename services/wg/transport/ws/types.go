package ws

import (
	"context"
	"net/netip"
	"sync"

	"golang.zx2c4.com/wireguard/conn"
)

type incomingPacket struct {
	payload  []byte
	endpoint conn.Endpoint
}

// PeerEndpoint is the stable logical endpoint delivered to wireguard-go by a
// physical lane. Task 6 adds pool ownership and scheduling around this shell.
type PeerEndpoint struct {
	dstText   string
	peerID    uint32
	lifecycle sync.RWMutex
	retired   bool
	pool      *PeerConnPool
	newPool   func() (*PeerConnPool, error)
}

func (e *PeerEndpoint) makeSessionPool(parent context.Context, incoming chan<- incomingPacket) (*PeerConnPool, error) {
	if e.newPool != nil {
		return e.newPool()
	}
	return newPassivePeerConnPool(parent, e, incoming)
}

func (e *PeerEndpoint) currentPool() *PeerConnPool {
	e.lifecycle.RLock()
	defer e.lifecycle.RUnlock()
	if e.retired {
		return nil
	}
	return e.pool
}

func (e *PeerEndpoint) installPool(pool *PeerConnPool) bool {
	e.lifecycle.Lock()
	defer e.lifecycle.Unlock()
	if e.retired || e.pool != nil || pool == nil {
		return false
	}
	e.pool = pool
	return true
}

func (e *PeerEndpoint) detachPool() *PeerConnPool {
	e.lifecycle.Lock()
	defer e.lifecycle.Unlock()
	pool := e.pool
	e.pool = nil
	return pool
}

func (e *PeerEndpoint) active() bool {
	e.lifecycle.RLock()
	defer e.lifecycle.RUnlock()
	return !e.retired
}

func (e *PeerEndpoint) retire() *PeerConnPool {
	e.lifecycle.Lock()
	defer e.lifecycle.Unlock()
	e.retired = true
	pool := e.pool
	e.pool = nil
	return pool
}

var _ conn.Endpoint = (*PeerEndpoint)(nil)

func (e *PeerEndpoint) ClearSrc()           {}
func (e *PeerEndpoint) SrcToString() string { return "" }
func (e *PeerEndpoint) DstToString() string { return e.dstText }
func (e *PeerEndpoint) DstToBytes() []byte  { return nil }
func (e *PeerEndpoint) DstIP() netip.Addr   { return netip.Addr{} }
func (e *PeerEndpoint) SrcIP() netip.Addr   { return netip.Addr{} }
