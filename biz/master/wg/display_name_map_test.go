package wg

import (
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
)

func testWireGuardWithDisplayName(t *testing.T, id uint, agentID, displayName string) *models.WireGuard {
	t.Helper()
	privateKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	return &models.WireGuard{
		Model: gorm.Model{ID: id},
		WireGuardEntity: &models.WireGuardEntity{
			AgentID:     &agentID,
			DisplayName: displayName,
			PrivateKey:  privateKey.String(),
		},
	}
}

func TestBuildWireGuardDisplayNames_SameAgentMembersRemainDistinct(t *testing.T) {
	first := testWireGuardWithDisplayName(t, 11, "shared-agent", "office")
	second := testWireGuardWithDisplayName(t, 12, "shared-agent", "warehouse")

	names, err := buildWireGuardDisplayNames([]*models.WireGuard{first, second})
	if err != nil {
		t.Fatalf("build names: %v", err)
	}
	firstKey, _ := first.DerivePublicKey()
	secondKey, _ := second.DerivePublicKey()
	if names.ByID[11] != "office" || names.ByID[12] != "warehouse" {
		t.Fatalf("unexpected ID names: %+v", names.ByID)
	}
	if names.ByPublicKey[firstKey] != "office" || names.ByPublicKey[secondKey] != "warehouse" {
		t.Fatalf("unexpected public-key names: %+v", names.ByPublicKey)
	}
}

func TestBuildWireGuardDisplayNames_NilAndEmptyMembers(t *testing.T) {
	zeroID := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{DisplayName: "zero"}}
	for _, members := range [][]*models.WireGuard{nil, {}, {nil}, {zeroID}} {
		names, err := buildWireGuardDisplayNames(members)
		if err != nil {
			t.Fatalf("build empty names: %v", err)
		}
		if names.ByID == nil || names.ByPublicKey == nil || len(names.ByID) != 0 || len(names.ByPublicKey) != 0 {
			t.Fatalf("expected initialized empty maps, got %+v", names)
		}
	}
}

func TestBuildWireGuardDisplayNames_ZeroIDWithValidKeyIsSkipped(t *testing.T) {
	member := testWireGuardWithDisplayName(t, 0, "agent", "zero")
	names, err := buildWireGuardDisplayNames([]*models.WireGuard{member})
	if err != nil {
		t.Fatalf("zero-ID member must be skipped without deriving: %v", err)
	}
	if len(names.ByID) != 0 || len(names.ByPublicKey) != 0 {
		t.Fatalf("zero-ID member must not enter either map: %+v", names)
	}
}

func TestBuildWireGuardDisplayNames_PreservesEmptyDisplayName(t *testing.T) {
	member := testWireGuardWithDisplayName(t, 21, "agent", "")
	names, err := buildWireGuardDisplayNames([]*models.WireGuard{member})
	if err != nil {
		t.Fatalf("build names: %v", err)
	}
	if value, ok := names.ByID[21]; !ok || value != "" {
		t.Fatalf("expected explicit empty display name, got value=%q present=%v", value, ok)
	}
}

func TestBuildWireGuardDisplayNames_DeriveErrorIncludesWireGuardID(t *testing.T) {
	broken := &models.WireGuard{Model: gorm.Model{ID: 31}, WireGuardEntity: &models.WireGuardEntity{DisplayName: "broken"}}
	valid := testWireGuardWithDisplayName(t, 32, "valid-agent", "valid")
	validKey, _ := valid.DerivePublicKey()
	names, err := buildWireGuardDisplayNames([]*models.WireGuard{broken, valid})
	if err == nil || !strings.Contains(err.Error(), "31") {
		t.Fatalf("expected derive error containing WG ID 31, got %v", err)
	}
	if names.ByID[31] != "broken" || names.ByID[32] != "valid" {
		t.Fatalf("derive errors must preserve all ID labels: %+v", names.ByID)
	}
	if names.ByPublicKey[validKey] != "valid" {
		t.Fatalf("derive errors must preserve unrelated public-key labels: %+v", names.ByPublicKey)
	}
}

func TestBuildWireGuardDisplayNames_DuplicatePublicKeyReportsBothIDs(t *testing.T) {
	first := testWireGuardWithDisplayName(t, 41, "agent-a", "first")
	second := testWireGuardWithDisplayName(t, 42, "agent-b", "second")
	third := testWireGuardWithDisplayName(t, 43, "agent-c", "third")
	second.PrivateKey = first.PrivateKey
	third.PrivateKey = first.PrivateKey
	duplicateKey, _ := first.DerivePublicKey()

	names, err := buildWireGuardDisplayNames([]*models.WireGuard{third, first, second})
	if err == nil || !strings.Contains(err.Error(), "41") || !strings.Contains(err.Error(), "42") || !strings.Contains(err.Error(), "43") {
		t.Fatalf("expected duplicate-key error containing all IDs, got %v", err)
	}
	if _, ok := names.ByPublicKey[duplicateKey]; ok {
		t.Fatalf("ambiguous public key must not pick a random display name: %+v", names.ByPublicKey)
	}
	if len(names.ByID) != 3 {
		t.Fatalf("duplicate key must preserve ID labels: %+v", names.ByID)
	}
}

func TestBuildWireGuardDisplayNames_MultipleErrorsAreDeterministic(t *testing.T) {
	badHigh := &models.WireGuard{Model: gorm.Model{ID: 82}, WireGuardEntity: &models.WireGuardEntity{DisplayName: "bad-high"}}
	badLow := &models.WireGuard{Model: gorm.Model{ID: 71}, WireGuardEntity: &models.WireGuardEntity{DisplayName: "bad-low"}}
	duplicateA := testWireGuardWithDisplayName(t, 91, "duplicate-a", "duplicate-a")
	duplicateB := testWireGuardWithDisplayName(t, 92, "duplicate-b", "duplicate-b")
	duplicateB.PrivateKey = duplicateA.PrivateKey

	_, firstErr := buildWireGuardDisplayNames([]*models.WireGuard{duplicateB, badHigh, duplicateA, badLow})
	_, secondErr := buildWireGuardDisplayNames([]*models.WireGuard{badLow, duplicateA, badHigh, duplicateB})
	if firstErr == nil || secondErr == nil || firstErr.Error() != secondErr.Error() {
		t.Fatalf("expected stable aggregate error, first=%v second=%v", firstErr, secondErr)
	}
	wantOrder := []string{"71", "82", "91", "92"}
	last := -1
	for _, want := range wantOrder {
		index := strings.Index(firstErr.Error(), want)
		if index <= last {
			t.Fatalf("expected error IDs in deterministic order %v, got %q", wantOrder, firstErr.Error())
		}
		last = index
	}
}

func TestFillRuntimeDisplayNames_UsesSelfIDAndPeerPublicKey(t *testing.T) {
	info := &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{
		{PublicKey: "peer-key"},
		{PublicKey: "unknown-key", DisplayName: "stale"},
		nil,
	}}
	names := wireGuardDisplayNames{
		ByID:        map[uint32]string{51: "self"},
		ByPublicKey: map[string]string{"peer-key": "peer"},
	}

	fillRuntimeDisplayNames(info, 51, names)

	if info.GetDisplayName() != "self" || info.GetPeers()[0].GetDisplayName() != "peer" {
		t.Fatalf("unexpected runtime names: %+v", info)
	}
	if info.GetPeers()[1].GetDisplayName() != "" {
		t.Fatalf("unknown peer must remain empty, got %q", info.GetPeers()[1].GetDisplayName())
	}
}

func TestFillRuntimeDisplayNames_NilInfoIsSafe(t *testing.T) {
	fillRuntimeDisplayNames(nil, 0, wireGuardDisplayNames{})
}
