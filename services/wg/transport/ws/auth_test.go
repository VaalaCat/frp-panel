package ws

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/hkdf"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"google.golang.org/protobuf/proto"
)

const testAuthInfo = "frp-panel/ws-trans-auth/v2"

type authFixture struct {
	now       time.Time
	initiator TransportIdentity
	acceptor  TransportIdentity
	target    PeerTarget
	build     *Authenticator
	verify    *Authenticator
	finder    PeerPublicKeyFinder
}

func newAuthFixture(t *testing.T) authFixture {
	t.Helper()
	initiatorPrivate, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	acceptorPrivate, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_750_000_000, 0)
	initiator := TransportIdentity{NetworkID: 7, WireGuardID: 11, PrivateKey: initiatorPrivate}
	acceptor := TransportIdentity{NetworkID: 7, WireGuardID: 22, PrivateKey: acceptorPrivate}
	return authFixture{
		now:       now,
		initiator: initiator,
		acceptor:  acceptor,
		target:    PeerTarget{PeerID: acceptor.WireGuardID, PublicKey: acceptorPrivate.PublicKey()},
		build:     NewAuthenticator(initiator, func() time.Time { return now }, bytes.NewReader(bytes.Repeat([]byte{0xa5}, 256)), nil),
		verify:    NewAuthenticator(acceptor, func() time.Time { return now }, nil, nil),
		finder: func(peerID uint32) (wgtypes.Key, bool) {
			return initiatorPrivate.PublicKey(), peerID == initiator.WireGuardID
		},
	}
}

func TestAuthValidPriorityAndData(t *testing.T) {
	tests := []struct {
		name string
		lane pb.WSTransLane
		slot uint32
	}{
		{name: "priority", lane: pb.WSTransLane_WS_TRANS_LANE_PRIORITY, slot: 0},
		{name: "last data slot", lane: pb.WSTransLane_WS_TRANS_LANE_DATA, slot: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAuthFixture(t)
			header, err := f.build.BuildHeader(f.target, tt.lane, tt.slot, 91)
			if err != nil {
				t.Fatalf("BuildHeader: %v", err)
			}
			claims, err := f.verify.VerifyHeader(header, f.finder)
			if err != nil {
				t.Fatalf("VerifyHeader: %v", err)
			}
			if claims.GetSourceWireguardId() != 11 || claims.GetDestinationWireguardId() != 22 || claims.GetLane() != tt.lane || claims.GetSlot() != tt.slot {
				t.Fatalf("unexpected claims: %+v", claims)
			}
		})
	}
}

func TestAuthRejectsMissingAndOversizedHeader(t *testing.T) {
	f := newAuthFixture(t)
	for _, encoded := range []string{"", base64.RawURLEncoding.EncodeToString(make([]byte, maxAuthEnvelopeBytes+1))} {
		if _, err := f.verify.VerifyHeader(encoded, f.finder); err == nil {
			t.Fatalf("VerifyHeader(%d bytes) unexpectedly succeeded", len(encoded))
		}
	}
}

func TestAuthRejectsBadProofWithoutRememberingNonce(t *testing.T) {
	f := newAuthFixture(t)
	header, err := f.build.BuildHeader(f.target, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	envelope := decodeEnvelope(t, header)
	envelope.Proof[0] ^= 0xff
	badHeader := encodeEnvelope(t, envelope)
	if _, err := f.verify.VerifyHeader(badHeader, f.finder); err == nil {
		t.Fatal("bad proof unexpectedly succeeded")
	}
	if _, err := f.verify.VerifyHeader(header, f.finder); err != nil {
		t.Fatalf("valid header was polluted by failed proof: %v", err)
	}
	if _, err := f.verify.VerifyHeader(header, f.finder); err == nil {
		t.Fatal("replayed header unexpectedly succeeded")
	}
}

func TestAuthRejectsIdentityAndVersionMismatch(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*pb.WSTransAuthClaims)
		find   func(authFixture) PeerPublicKeyFinder
	}{
		{name: "wrong version", mutate: func(c *pb.WSTransAuthClaims) { c.Version = 1 }},
		{name: "wrong network", mutate: func(c *pb.WSTransAuthClaims) { c.NetworkId++ }},
		{name: "zero source", mutate: func(c *pb.WSTransAuthClaims) { c.SourceWireguardId = 0 }},
		{name: "wrong destination", mutate: func(c *pb.WSTransAuthClaims) { c.DestinationWireguardId++ }},
		{name: "unknown source", mutate: func(*pb.WSTransAuthClaims) {}, find: func(authFixture) PeerPublicKeyFinder {
			return func(uint32) (wgtypes.Key, bool) { return wgtypes.Key{}, false }
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAuthFixture(t)
			claims := validClaims(f)
			tt.mutate(claims)
			header := signClaims(t, f.initiator.PrivateKey, f.acceptor.PrivateKey.PublicKey(), claims)
			finder := f.finder
			if tt.find != nil {
				finder = tt.find(f)
			}
			if _, err := f.verify.VerifyHeader(header, finder); err == nil {
				t.Fatal("mismatched identity unexpectedly succeeded")
			}
		})
	}
}

func TestAuthChecksUnknownSourceBeforeLaterClaims(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*pb.WSTransAuthClaims)
	}{
		{name: "expired timestamp", mutate: func(c *pb.WSTransAuthClaims) { c.TimestampUnix -= 61 }},
		{name: "invalid lane", mutate: func(c *pb.WSTransAuthClaims) { c.Lane = pb.WSTransLane_WS_TRANS_LANE_UNSPECIFIED }},
		{name: "zero session", mutate: func(c *pb.WSTransAuthClaims) { c.SessionId = 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAuthFixture(t)
			claims := validClaims(f)
			tt.mutate(claims)
			header := signClaims(t, f.initiator.PrivateKey, f.acceptor.PrivateKey.PublicKey(), claims)
			finderCalls := 0
			finder := func(uint32) (wgtypes.Key, bool) {
				finderCalls++
				return wgtypes.Key{}, false
			}
			_, err := f.verify.VerifyHeader(header, finder)
			if !errors.Is(err, errUnknownWSTransAuthSource) {
				t.Fatalf("VerifyHeader error = %v, want unknown source", err)
			}
			if finderCalls != 1 {
				t.Fatalf("finder calls = %d, want 1", finderCalls)
			}
		})
	}
}

func TestAuthTimestampBoundary(t *testing.T) {
	for _, delta := range []time.Duration{-60 * time.Second, 60 * time.Second} {
		f := newAuthFixture(t)
		claims := validClaims(f)
		claims.TimestampUnix = f.now.Add(delta).Unix()
		header := signClaims(t, f.initiator.PrivateKey, f.acceptor.PrivateKey.PublicKey(), claims)
		if _, err := f.verify.VerifyHeader(header, f.finder); err != nil {
			t.Fatalf("inclusive boundary %s rejected: %v", delta, err)
		}
	}
	for _, delta := range []time.Duration{-61 * time.Second, 61 * time.Second} {
		f := newAuthFixture(t)
		claims := validClaims(f)
		claims.TimestampUnix = f.now.Add(delta).Unix()
		header := signClaims(t, f.initiator.PrivateKey, f.acceptor.PrivateKey.PublicKey(), claims)
		if _, err := f.verify.VerifyHeader(header, f.finder); err == nil {
			t.Fatalf("outside boundary %s unexpectedly succeeded", delta)
		}
	}
}

func TestAuthRejectsInvalidLaneSlotSessionAndLengths(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*pb.WSTransAuthClaims, *pb.WSTransAuthEnvelope)
	}{
		{name: "unspecified lane", mutate: func(c *pb.WSTransAuthClaims, _ *pb.WSTransAuthEnvelope) {
			c.Lane = pb.WSTransLane_WS_TRANS_LANE_UNSPECIFIED
		}},
		{name: "priority slot one", mutate: func(c *pb.WSTransAuthClaims, _ *pb.WSTransAuthEnvelope) {
			c.Lane, c.Slot = pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 1
		}},
		{name: "data slot four", mutate: func(c *pb.WSTransAuthClaims, _ *pb.WSTransAuthEnvelope) {
			c.Lane, c.Slot = pb.WSTransLane_WS_TRANS_LANE_DATA, 4
		}},
		{name: "zero session", mutate: func(c *pb.WSTransAuthClaims, _ *pb.WSTransAuthEnvelope) { c.SessionId = 0 }},
		{name: "short nonce", mutate: func(c *pb.WSTransAuthClaims, _ *pb.WSTransAuthEnvelope) { c.Nonce = c.Nonce[:15] }},
		{name: "short proof", mutate: func(_ *pb.WSTransAuthClaims, e *pb.WSTransAuthEnvelope) { e.Proof = e.Proof[:31] }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAuthFixture(t)
			claims := validClaims(f)
			envelope := signedEnvelope(t, f.initiator.PrivateKey, f.acceptor.PrivateKey.PublicKey(), claims)
			tt.mutate(claims, envelope)
			if len(envelope.Proof) == sha256.Size {
				envelope = signedEnvelope(t, f.initiator.PrivateKey, f.acceptor.PrivateKey.PublicKey(), claims)
			}
			if _, err := f.verify.VerifyHeader(encodeEnvelope(t, envelope), f.finder); err == nil {
				t.Fatal("invalid claims unexpectedly succeeded")
			}
		})
	}
}

func TestAuthUsesDeterministicRawClaimsProof(t *testing.T) {
	f := newAuthFixture(t)
	header, err := f.build.BuildHeader(f.target, pb.WSTransLane_WS_TRANS_LANE_DATA, 2, 123)
	if err != nil {
		t.Fatal(err)
	}
	envelope := decodeEnvelope(t, header)
	var claims pb.WSTransAuthClaims
	if err := proto.Unmarshal(envelope.GetClaims(), &claims); err != nil {
		t.Fatal(err)
	}
	deterministic, err := proto.MarshalOptions{Deterministic: true}.Marshal(&claims)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(deterministic, envelope.GetClaims()) {
		t.Fatal("claims are not deterministically marshaled")
	}
	want := testProof(t, f.initiator.PrivateKey, f.acceptor.PrivateKey.PublicKey(), envelope.GetClaims())
	if !hmac.Equal(want, envelope.GetProof()) {
		t.Fatal("proof is not HMAC over the raw claims bytes")
	}
}

func TestAuthRejectsLowOrderPeerKey(t *testing.T) {
	f := newAuthFixture(t)
	f.target.PublicKey = wgtypes.Key{}
	if _, err := f.build.BuildHeader(f.target, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 1); err == nil {
		t.Fatal("low-order peer key unexpectedly succeeded")
	}
	f = newAuthFixture(t)
	f.initiator.PrivateKey = wgtypes.Key{}
	f.build = NewAuthenticator(f.initiator, func() time.Time { return f.now }, bytes.NewReader(bytes.Repeat([]byte{0xa5}, authNonceBytes)), nil)
	if _, err := f.build.BuildHeader(f.target, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 1); err == nil {
		t.Fatal("all-zero private key unexpectedly succeeded")
	}
}

func validClaims(f authFixture) *pb.WSTransAuthClaims {
	return &pb.WSTransAuthClaims{
		Version:                wsTransVersion,
		NetworkId:              f.initiator.NetworkID,
		SourceWireguardId:      f.initiator.WireGuardID,
		DestinationWireguardId: f.acceptor.WireGuardID,
		Lane:                   pb.WSTransLane_WS_TRANS_LANE_PRIORITY,
		Slot:                   0,
		SessionId:              9,
		TimestampUnix:          f.now.Unix(),
		Nonce:                  bytes.Repeat([]byte{0x7c}, authNonceBytes),
	}
}

func signClaims(t *testing.T, private, public wgtypes.Key, claims *pb.WSTransAuthClaims) string {
	t.Helper()
	return encodeEnvelope(t, signedEnvelope(t, private, public, claims))
}

func signedEnvelope(t *testing.T, private, public wgtypes.Key, claims *pb.WSTransAuthClaims) *pb.WSTransAuthEnvelope {
	t.Helper()
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	return &pb.WSTransAuthEnvelope{Claims: raw, Proof: testProof(t, private, public, raw)}
}

func testProof(t *testing.T, private, public wgtypes.Key, claims []byte) []byte {
	t.Helper()
	shared, err := curve25519.X25519(private[:], public[:])
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, sha256.Size)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, nil, []byte(testAuthInfo)), key); err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(claims)
	return mac.Sum(nil)
}

func decodeEnvelope(t *testing.T, encoded string) *pb.WSTransAuthEnvelope {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	var envelope pb.WSTransAuthEnvelope
	if err := proto.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	return &envelope
}

func encodeEnvelope(t *testing.T, envelope *pb.WSTransAuthEnvelope) string {
	t.Helper()
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}
