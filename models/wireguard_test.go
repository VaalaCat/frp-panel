package models

import (
	"fmt"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
)

func TestParseIPOrCIDRWithNetip(t *testing.T) {
	ip, cidr, _ := ParseIPOrCIDRWithNetip("192.168.1.1/24")
	t.Logf("ip: %v, cidr: %v", ip, cidr)
	assert.Equal(t, ip, netip.MustParseAddr("192.168.1.1"))
	assert.Equal(t, cidr, netip.MustParsePrefix("192.168.1.1/24"))
	newcidr := netip.PrefixFrom(ip, 32)
	assert.Equal(t, newcidr, netip.MustParsePrefix("192.168.1.1/32"))
	t.Logf("newcidr: %v", newcidr)
}

func TestParseRoutingPolicyOverride_EmptyStringReturnsZero(t *testing.T) {
	got := ParseRoutingPolicyOverride("")
	assert.Equal(t, RoutingPolicyParams{}, got.Data())
}

func TestParseRoutingPolicyOverride_ValidJSONSetsFields(t *testing.T) {
	got := ParseRoutingPolicyOverride(
		`{"pinned_edge_discount":0.9,"route_switch_cooldown_sec":60,"latency_bucket_ms":10,"inverse_bandwidth_weight":25}`)
	assert.Equal(t, RoutingPolicyParams{
		PinnedEdgeDiscount:     0.9,
		RouteSwitchCooldownSec: 60,
		LatencyBucketMs:        10,
		InverseBandwidthWeight: 25,
	}, got.Data())
}

func TestParseRoutingPolicyOverride_InvalidJSONReturnsZero(t *testing.T) {
	assert.NotPanics(t, func() {
		got := ParseRoutingPolicyOverride(`{not-json`)
		assert.Equal(t, RoutingPolicyParams{}, got.Data())
	})
}

// openFresh opens an empty database with FK enforcement on and runs the real
// AutoMigrate loop, i.e. exactly what a new deployment gets.
func openFresh(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fresh.db")
	db, err := gorm.Open(sqlite.Open(path+"?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, migrateCore(db))
	return db
}

func seedAgent(t *testing.T, db *gorm.DB, agentID string) {
	t.Helper()
	require.NoError(t, db.Exec(
		"INSERT INTO agents (agent_id, tenant_id, owner_user_id, secret, name) VALUES (?, 1, 1, 's', 'agent')",
		agentID).Error)
}

func seedNetwork(t *testing.T, db *gorm.DB, id uint, name string) {
	t.Helper()
	require.NoError(t, db.Exec(
		"INSERT INTO networks (id, name, c_id_r) VALUES (?, ?, '10.0.0.0/24')", id, name).Error)
}

// newMember takes an explicit port so that rows differ on idx_agent_id_listen_port /
// idx_agent_id_ws_listen_port. Leaving the ports at zero makes every row of one agent
// collide on those indexes instead, which silently masks whatever the name index does.
func newMember(agentID *string, networkID uint, name, addr string, port uint32) *WireGuard {
	return &WireGuard{WireGuardEntity: &WireGuardEntity{
		Name: name, AgentID: agentID, NetworkID: networkID, LocalAddress: addr,
		DisplayName: fmt.Sprintf("member-%d", port), ListenPort: port, WsListenPort: port + 10000,
	}}
}

// `name` is the host-local interface device name, so several machines in one network
// each naming their interface wg0 is the normal case and must be accepted. Scoping
// uniqueness to (network_id, name) rejected it outright.
func TestWireGuardName_SameNetworkDifferentAgentsMayShareName(t *testing.T) {
	db := openFresh(t)
	seedNetwork(t, db, 1, "net1")
	seedAgent(t, db, "c1")
	seedAgent(t, db, "c2")
	seedAgent(t, db, "c3")

	for i, c := range []string{"c1", "c2", "c3"} {
		err := db.Create(newMember(lo.ToPtr(c), 1, "wg0", fmt.Sprintf("10.0.0.%d/32", i+1), uint32(51820+i))).Error
		assert.NoError(t, err, "agent %s must be allowed to name its interface wg0 in network 1", c)
	}
}

// The natural key the code reads by must stay protected:
// AdminGetWireGuardByAgentIDAndInterfaceName fetches a single row by
// (agent_id, interface_name), so that pair has to be unique — including across
// networks, which is precisely what (network_id, name) failed to guarantee.
func TestWireGuardName_SameAgentSameNameRejected(t *testing.T) {
	db := openFresh(t)
	seedNetwork(t, db, 1, "net1")
	seedNetwork(t, db, 2, "net2")
	seedAgent(t, db, "c1")

	require.NoError(t, db.Create(newMember(lo.ToPtr("c1"), 1, "wg0", "10.0.0.1/32", 51820)).Error)

	err := db.Create(newMember(lo.ToPtr("c1"), 1, "wg0", "10.0.0.2/32", 51821)).Error
	assert.Error(t, err, "same agent reusing an interface name in the same network must be rejected")

	err = db.Create(newMember(lo.ToPtr("c1"), 2, "wg0", "10.0.0.3/32", 51822)).Error
	assert.Error(t, err, "same agent reusing an interface name across networks must also be rejected: "+
		"AdminGetWireGuardByAgentIDAndInterfaceName would otherwise be ambiguous")
}

// external members carry agent_id = NULL. SQL UNIQUE treats NULLs as distinct, so they
// are unconstrained here — the same way they already are under idx_agent_id_listen_port.
func TestWireGuardName_ExternalMembersUnconstrainedByNullAgentID(t *testing.T) {
	db := openFresh(t)
	seedNetwork(t, db, 1, "net1")

	require.NoError(t, db.Create(newMember(nil, 1, "ext0", "10.0.0.8/32", 51830)).Error)
	err := db.Create(newMember(nil, 1, "ext0", "10.0.0.9/32", 51831)).Error
	assert.NoError(t, err, "agent_id = NULL rows must not collide on the unique index")
}

func TestWireGuardPorts_UniqueWithinAgent(t *testing.T) {
	db := openFresh(t)
	seedNetwork(t, db, 1, "net1")
	seedAgent(t, db, "a")
	seedAgent(t, db, "b")
	require.NoError(t, db.Create(newMember(lo.ToPtr("a"), 1, "wg0", "10.0.0.1/32", 51820)).Error)
	for _, test := range []struct {
		name    string
		udp, ws uint32
	}{
		{name: "udp", udp: 51820, ws: 61821},
		{name: "ws", udp: 51821, ws: 61820},
	} {
		t.Run(test.name, func(t *testing.T) {
			member := newMember(lo.ToPtr("a"), 1, "wg1", "10.0.0.2/32", 51821)
			member.ListenPort, member.WsListenPort = test.udp, test.ws
			require.Error(t, db.Create(member).Error)
		})
	}
	other := newMember(lo.ToPtr("b"), 1, "wg0", "10.0.0.3/32", 51820)
	other.DisplayName = "other-agent"
	require.NoError(t, db.Create(other).Error)
}

func TestDerivePublicKey(t *testing.T) {
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	otherPriv, _ := wgtypes.GeneratePrivateKey()
	suppliedPub := otherPriv.PublicKey().String()

	tests := []struct {
		name    string
		entity  WireGuardEntity
		want    string
		wantErr string
	}{
		{
			name:   "public key field wins when set", // 用户提交公钥模式
			entity: WireGuardEntity{PublicKey: suppliedPub, PrivateKey: priv.String()},
			want:   suppliedPub,
		},
		{
			name:   "derive from private key when public key empty",
			entity: WireGuardEntity{PrivateKey: priv.String()},
			want:   priv.PublicKey().String(),
		},
		{
			name:    "error when both empty",
			entity:  WireGuardEntity{Name: "dev1"},
			wantErr: "neither",
		},
		{
			name:    "error on malformed public key",
			entity:  WireGuardEntity{PublicKey: "not-a-key"},
			wantErr: "parse public key",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.entity.DerivePublicKey()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %s want %s", got, tt.want)
			}
		})
	}
}

func TestToPBRoundtripNewFields(t *testing.T) {
	w := &WireGuard{WireGuardEntity: &WireGuardEntity{
		BackendType:                "kernel",
		MemberKind:                 "external",
		PublicKey:                  "pubkey-placeholder",
		AccessPointWGID:            lo.ToPtr(uint(7)),
		AdvertisedRoutes:           GormArray[string]{"192.168.1.0/24"},
		AdvertisedRoutesMasquerade: true,
		ListenPort:                 51820,
		WsListenPort:               8443,
	}}
	pbCfg := w.ToPB()
	if pbCfg.GetBackendType() != "kernel" || pbCfg.GetMemberKind() != "external" ||
		pbCfg.GetPublicKey() != "pubkey-placeholder" || pbCfg.GetAccessPointWgId() != 7 ||
		len(pbCfg.GetAdvertisedRoutes()) != 1 || !pbCfg.GetAdvertisedRoutesMasquerade() {
		t.Fatalf("ToPB lost new fields: %+v", pbCfg)
	}
	// 存量 bug 回归:ToPB 曾把 WsListenPort 错填为 ListenPort(models/wireguard.go:153)
	if pbCfg.GetWsListenPort() != 8443 {
		t.Fatalf("ToPB WsListenPort = %d, want 8443", pbCfg.GetWsListenPort())
	}

	var back WireGuard
	back.FromPB(pbCfg)
	if back.BackendType != "kernel" || back.MemberKind != "external" ||
		back.AccessPointWGIDOrZero() != 7 || len(back.AdvertisedRoutes) != 1 || !back.AdvertisedRoutesMasquerade {
		t.Fatalf("FromPB lost new fields: %+v", back.WireGuardEntity)
	}
}
