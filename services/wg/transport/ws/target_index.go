package ws

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/VaalaCat/frp-panel/defs"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

type TransportIdentity struct {
	NetworkID   uint32
	WireGuardID uint32
	PrivateKey  wgtypes.Key
}

type PeerTarget struct {
	PeerID    uint32
	PublicKey wgtypes.Key
	DialURL   *url.URL
}

type PeerTargetIndex struct {
	ByID  map[uint32]PeerTarget
	ByURL map[string]PeerTarget
}

func BuildPeerTargetIndex(targets []PeerTarget) (*PeerTargetIndex, error) {
	index := &PeerTargetIndex{
		ByID:  make(map[uint32]PeerTarget, len(targets)),
		ByURL: make(map[string]PeerTarget, len(targets)),
	}
	for _, rawTarget := range targets {
		target, canonicalURL, err := validatePeerTarget(rawTarget)
		if err != nil {
			return nil, err
		}
		if _, exists := index.ByID[target.PeerID]; exists {
			return nil, fmt.Errorf("duplicate websocket transport peer ID %d", target.PeerID)
		}
		if canonicalURL != "" {
			if existing, exists := index.ByURL[canonicalURL]; exists && existing.PeerID != target.PeerID {
				return nil, fmt.Errorf("websocket transport URL is assigned to peers %d and %d", existing.PeerID, target.PeerID)
			}
			index.ByURL[canonicalURL] = target
		}
		index.ByID[target.PeerID] = target
	}
	return index, nil
}

func canonicalWSTransURL(raw string) (string, *url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", nil, fmt.Errorf("parse websocket transport URL: %w", err)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return "", nil, fmt.Errorf("unsupported websocket transport scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return "", nil, errors.New("websocket transport URL requires a host")
	}
	if u.Path == "" {
		u.Path = defs.DefaultWSHandlerPath
		u.RawPath = ""
	}
	u.Fragment = ""
	u.RawFragment = ""
	canonical := u.String()
	return canonical, u, nil
}

func validatePeerTarget(raw PeerTarget) (PeerTarget, string, error) {
	if raw.PeerID == 0 {
		return PeerTarget{}, "", errors.New("websocket transport peer ID must be non-zero")
	}
	if raw.PublicKey == (wgtypes.Key{}) {
		return PeerTarget{}, "", fmt.Errorf("websocket transport peer %d has an empty public key", raw.PeerID)
	}
	target := PeerTarget{PeerID: raw.PeerID, PublicKey: raw.PublicKey}
	if raw.DialURL == nil {
		return target, "", nil
	}
	canonical, parsed, err := canonicalWSTransURL(raw.DialURL.String())
	if err != nil {
		return PeerTarget{}, "", fmt.Errorf("websocket transport peer %d: %w", raw.PeerID, err)
	}
	target.DialURL = parsed
	return target, canonical, nil
}

func clonePeerTargetIndex(index *PeerTargetIndex) *PeerTargetIndex {
	if index == nil {
		return &PeerTargetIndex{ByID: map[uint32]PeerTarget{}, ByURL: map[string]PeerTarget{}}
	}
	cloned := &PeerTargetIndex{
		ByID:  make(map[uint32]PeerTarget, len(index.ByID)),
		ByURL: make(map[string]PeerTarget, len(index.ByURL)),
	}
	for id, target := range index.ByID {
		cloned.ByID[id] = clonePeerTarget(target)
	}
	for canonical, target := range index.ByURL {
		cloned.ByURL[canonical] = clonePeerTarget(target)
	}
	return cloned
}

func clonePeerTarget(target PeerTarget) PeerTarget {
	cloned := target
	if target.DialURL != nil {
		u := *target.DialURL
		cloned.DialURL = &u
	}
	return cloned
}
