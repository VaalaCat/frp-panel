package ws

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/hkdf"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"google.golang.org/protobuf/proto"
)

const (
	WSTransAuthHeader    = "X-Frpp-WS-Trans-Auth"
	wsTransVersion       = uint32(2)
	authNonceBytes       = 16
	maxAuthEnvelopeBytes = 1024
	authClockSkew        = 60 * time.Second
	authNonceTTL         = 2 * time.Minute
	authNonceLimit       = 256
	authHKDFInfo         = "frp-panel/ws-trans-auth/v2"
)

var errUnknownWSTransAuthSource = errors.New("unknown websocket transport auth source")

type PeerPublicKeyFinder func(peerID uint32) (wgtypes.Key, bool)

type Authenticator struct {
	identity    TransportIdentity
	now         func() time.Time
	nonceReader io.Reader
	replay      *ReplayWindow
}

func NewAuthenticator(identity TransportIdentity, now func() time.Time, nonceReader io.Reader, replay *ReplayWindow) *Authenticator {
	if now == nil {
		now = time.Now
	}
	if nonceReader == nil {
		nonceReader = rand.Reader
	}
	if replay == nil {
		replay = NewReplayWindow(authNonceTTL, authNonceLimit, now)
	}
	return &Authenticator{identity: identity, now: now, nonceReader: nonceReader, replay: replay}
}

func (a *Authenticator) BuildHeader(target PeerTarget, lane pb.WSTransLane, slot uint32, sessionID uint64) (string, error) {
	if err := validateBuildInput(a.identity, target, lane, slot, sessionID); err != nil {
		return "", err
	}
	nonce := make([]byte, authNonceBytes)
	if _, err := io.ReadFull(a.nonceReader, nonce); err != nil {
		return "", fmt.Errorf("generate websocket transport auth nonce: %w", err)
	}
	claims := &pb.WSTransAuthClaims{
		Version:                wsTransVersion,
		NetworkId:              a.identity.NetworkID,
		SourceWireguardId:      a.identity.WireGuardID,
		DestinationWireguardId: target.PeerID,
		Lane:                   lane,
		Slot:                   slot,
		SessionId:              sessionID,
		TimestampUnix:          a.now().Unix(),
		Nonce:                  nonce,
	}
	return a.signClaims(a.identity.PrivateKey, target.PublicKey, claims)
}

func (a *Authenticator) VerifyHeader(encoded string, findPeerPublicKey PeerPublicKeyFinder) (*pb.WSTransAuthClaims, error) {
	envelope, err := decodeAuthEnvelope(encoded)
	if err != nil {
		return nil, err
	}
	claims, err := decodeAuthClaims(envelope)
	if err != nil {
		return nil, err
	}
	peerPublicKey, err := a.validateClaims(claims, findPeerPublicKey)
	if err != nil {
		return nil, err
	}
	wantProof, err := calculateAuthProof(a.identity.PrivateKey, peerPublicKey, envelope.GetClaims())
	if err != nil {
		return nil, err
	}
	if !hmac.Equal(wantProof, envelope.GetProof()) {
		return nil, errors.New("invalid websocket transport auth proof")
	}
	var nonce [authNonceBytes]byte
	copy(nonce[:], claims.GetNonce())
	if err := a.replay.CheckAndRemember(claims.GetSourceWireguardId(), nonce); err != nil {
		return nil, err
	}
	return claims, nil
}

func (a *Authenticator) signClaims(privateKey, peerPublicKey wgtypes.Key, claims *pb.WSTransAuthClaims) (string, error) {
	rawClaims, err := proto.MarshalOptions{Deterministic: true}.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal websocket transport auth claims: %w", err)
	}
	proof, err := calculateAuthProof(privateKey, peerPublicKey, rawClaims)
	if err != nil {
		return "", err
	}
	rawEnvelope, err := proto.MarshalOptions{Deterministic: true}.Marshal(&pb.WSTransAuthEnvelope{Claims: rawClaims, Proof: proof})
	if err != nil {
		return "", fmt.Errorf("marshal websocket transport auth envelope: %w", err)
	}
	if len(rawEnvelope) > maxAuthEnvelopeBytes {
		return "", errors.New("websocket transport auth envelope exceeds size limit")
	}
	return base64.RawURLEncoding.EncodeToString(rawEnvelope), nil
}

func decodeAuthEnvelope(encoded string) (*pb.WSTransAuthEnvelope, error) {
	if encoded == "" {
		return nil, errors.New("missing websocket transport auth header")
	}
	if len(encoded) > base64.RawURLEncoding.EncodedLen(maxAuthEnvelopeBytes+1) {
		return nil, errors.New("websocket transport auth header exceeds size limit")
	}
	decoder := base64.NewDecoder(base64.RawURLEncoding, strings.NewReader(encoded))
	raw, err := io.ReadAll(io.LimitReader(decoder, maxAuthEnvelopeBytes+1))
	if err != nil {
		return nil, errors.New("invalid websocket transport auth encoding")
	}
	if len(raw) > maxAuthEnvelopeBytes {
		return nil, errors.New("websocket transport auth envelope exceeds size limit")
	}
	var envelope pb.WSTransAuthEnvelope
	if err := proto.Unmarshal(raw, &envelope); err != nil {
		return nil, errors.New("invalid websocket transport auth envelope")
	}
	return &envelope, nil
}

func decodeAuthClaims(envelope *pb.WSTransAuthEnvelope) (*pb.WSTransAuthClaims, error) {
	var claims pb.WSTransAuthClaims
	if err := proto.Unmarshal(envelope.GetClaims(), &claims); err != nil {
		return nil, errors.New("invalid websocket transport auth claims")
	}
	if len(envelope.GetProof()) != sha256.Size {
		return nil, errors.New("invalid websocket transport auth proof length")
	}
	if len(claims.GetNonce()) != authNonceBytes {
		return nil, errors.New("invalid websocket transport auth nonce length")
	}
	return &claims, nil
}

func (a *Authenticator) validateClaims(claims *pb.WSTransAuthClaims, findPeerPublicKey PeerPublicKeyFinder) (wgtypes.Key, error) {
	if claims.GetVersion() != wsTransVersion {
		return wgtypes.Key{}, errors.New("unsupported websocket transport auth version")
	}
	if claims.GetNetworkId() != a.identity.NetworkID {
		return wgtypes.Key{}, errors.New("websocket transport auth network mismatch")
	}
	if claims.GetDestinationWireguardId() != a.identity.WireGuardID {
		return wgtypes.Key{}, errors.New("websocket transport auth destination mismatch")
	}
	if claims.GetSourceWireguardId() == 0 || findPeerPublicKey == nil {
		return wgtypes.Key{}, errors.New("invalid websocket transport auth source")
	}
	peerPublicKey, ok := findPeerPublicKey(claims.GetSourceWireguardId())
	if !ok {
		return wgtypes.Key{}, errUnknownWSTransAuthSource
	}
	if err := validateAuthTimestamp(a.now(), claims.GetTimestampUnix()); err != nil {
		return wgtypes.Key{}, err
	}
	if err := validateLaneSlot(claims.GetLane(), claims.GetSlot()); err != nil {
		return wgtypes.Key{}, err
	}
	if claims.GetSessionId() == 0 {
		return wgtypes.Key{}, errors.New("invalid websocket transport auth session")
	}
	return peerPublicKey, nil
}

func validateBuildInput(identity TransportIdentity, target PeerTarget, lane pb.WSTransLane, slot uint32, sessionID uint64) error {
	if identity.WireGuardID == 0 || target.PeerID == 0 {
		return errors.New("websocket transport auth requires non-zero peer IDs")
	}
	if sessionID == 0 {
		return errors.New("invalid websocket transport auth session")
	}
	return validateLaneSlot(lane, slot)
}

var validLaneSlot = map[pb.WSTransLane]func(uint32) bool{
	pb.WSTransLane_WS_TRANS_LANE_PRIORITY: func(slot uint32) bool { return slot == 0 },
	pb.WSTransLane_WS_TRANS_LANE_DATA:     func(slot uint32) bool { return slot < 4 },
}

func validateLaneSlot(lane pb.WSTransLane, slot uint32) error {
	valid, ok := validLaneSlot[lane]
	if !ok || !valid(slot) {
		return errors.New("invalid websocket transport auth lane or slot")
	}
	return nil
}

func validateAuthTimestamp(now time.Time, timestampUnix int64) error {
	minTimestamp := now.Add(-authClockSkew).Unix()
	maxTimestamp := now.Add(authClockSkew).Unix()
	if timestampUnix < minTimestamp || timestampUnix > maxTimestamp {
		return errors.New("websocket transport auth timestamp outside allowed window")
	}
	return nil
}

func calculateAuthProof(privateKey, peerPublicKey wgtypes.Key, claims []byte) ([]byte, error) {
	authKey, err := deriveWSTransAuthKey(privateKey, peerPublicKey)
	if err != nil {
		return nil, err
	}
	defer clearBytes(authKey[:])
	mac := hmac.New(sha256.New, authKey[:])
	_, _ = mac.Write(claims)
	return mac.Sum(nil), nil
}

func deriveWSTransAuthKey(privateKey, peerPublicKey wgtypes.Key) ([sha256.Size]byte, error) {
	var authKey [sha256.Size]byte
	if subtle.ConstantTimeCompare(privateKey[:], make([]byte, len(privateKey))) == 1 {
		return authKey, errors.New("derive websocket transport shared secret")
	}
	sharedSecret, err := curve25519.X25519(privateKey[:], peerPublicKey[:])
	if err != nil || subtle.ConstantTimeCompare(sharedSecret, make([]byte, sha256.Size)) == 1 {
		return authKey, errors.New("derive websocket transport shared secret")
	}
	defer clearBytes(sharedSecret)
	if _, err := io.ReadFull(hkdf.New(sha256.New, sharedSecret, nil, []byte(authHKDFInfo)), authKey[:]); err != nil {
		return [sha256.Size]byte{}, errors.New("derive websocket transport auth key")
	}
	return authKey, nil
}

func clearBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
