package wg

import (
	"encoding/hex"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

type listRuntimeConnections struct {
	app.ControlConnections
	agentID     string
	online      bool
	connectedAt time.Time
}

func (c *listRuntimeConnections) Get(agentID string) *defs.Connector {
	if agentID == c.agentID && c.online {
		return &defs.Connector{AgentID: agentID}
	}
	return nil
}

func (c *listRuntimeConnections) ConnectTime(agentID string) (time.Time, bool) {
	return c.connectedAt, agentID == c.agentID && c.online
}

func TestListWireGuards_CurrentRuntimeSummary(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		online        bool
		reportAge     time.Duration
		connectionAge time.Duration
		noReport      bool
		wantSummary   bool
	}{
		{name: "fresh online report", online: true, connectionAge: time.Minute, wantSummary: true},
		{name: "offline node", connectionAge: time.Minute},
		{name: "previous session report", online: true, reportAge: time.Minute, connectionAge: time.Second},
		{name: "stale report", online: true, reportAge: 3 * time.Minute, connectionAge: 4 * time.Minute},
		{name: "no report yet", online: true, connectionAge: time.Minute, noReport: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx, user := newLinkQueryTestCtx(t)
			config := createTestWireGuardForLink(t, ctx, user, defs.WGBackendKernel, 1, "runtime")
			now := time.Now()
			ctx.GetApp().SetControlConnections(&listRuntimeConnections{
				agentID:     config.AgentIDOrEmpty(),
				online:      scenario.online,
				connectedAt: now.Add(-scenario.connectionAge),
			})
			cache := wgsvc.NewNetworkTopologyCache()
			ctx.GetApp().SetNetworkTopologyCache(cache)
			if !scenario.noReport {
				cache.SetRuntimeInfoAt(uint(config.ID), &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{
					{PublicKey: "connected", LastHandshakeTimeSec: uint64(now.Add(-time.Minute).Unix())},
					{PublicKey: "expired", LastHandshakeTimeSec: uint64(now.Add(-10 * time.Minute).Unix())},
					{PublicKey: "never-connected"},
				}}, now.Add(-scenario.reportAge))
			}
			response, err := ListWireGuards(ctx, &pb.ListWireGuardsRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(20))})
			if err != nil {
				t.Fatal(err)
			}
			if len(response.GetWireguardConfigs()) != 1 {
				t.Fatalf("unexpected rows: %d", len(response.GetWireguardConfigs()))
			}
			summary := response.GetWireguardConfigs()[0].GetRuntimeSummary()
			if (summary != nil) != scenario.wantSummary {
				t.Fatalf("unexpected runtime summary: %v", summary)
			}
			if summary != nil && (!summary.GetRunning() || summary.GetConnectedPeers() != 1 || summary.GetPeerCount() != 3 || summary.GetReportedAtMs() != now.UnixMilli()) {
				t.Fatalf("unexpected counts or report timestamp: %v", summary)
			}
		})
	}
}

type listRuntimeGeoIP struct{}

func (listRuntimeGeoIP) Lookup(ip string) *pb.GeoLocation {
	return &pb.GeoLocation{
		Source: pb.GeoSource_GEO_SOURCE_GEOIP,
		City:   ip,
	}
}

func TestListWireGuardsExternalLocation(t *testing.T) {
	fx := setupExternalRuntimeFixture(t, "location")
	instance := fx.ctx.GetApp()
	instance.SetGeoIPResolver(listRuntimeGeoIP{})
	key, err := wgtypes.ParseKey(fx.pub)
	require.NoError(t, err)
	for _, scenario := range []struct {
		name     string
		key      string
		endpoint string
		wantIP   string
	}{
		{
			name:     "base64",
			key:      fx.pub,
			endpoint: "1.1.1.1:51820",
			wantIP:   "1.1.1.1",
		},
		{
			name:     "hex",
			key:      hex.EncodeToString(key[:]),
			endpoint: "[2606:4700::1111]:51820",
			wantIP:   "2606:4700::1111",
		},
		{
			name: "missing endpoint",
			key:  fx.pub,
		},
		{
			name:     "invalid endpoint",
			key:      fx.pub,
			endpoint: "example.com:51820",
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			instance.GetNetworkTopologyCache().SetRuntimeInfo(fx.apID, &pb.WGDeviceRuntimeInfo{
				Peers: []*pb.WGPeerRuntimeInfo{{
					PublicKey: scenario.key,
					Endpoint:  scenario.endpoint,
				}},
			})
			resp, err := ListWireGuards(fx.ctx, &pb.ListWireGuardsRequest{
				Page:     lo.ToPtr(int32(1)),
				PageSize: lo.ToPtr(int32(20)),
			})
			require.NoError(t, err)
			require.Len(t, resp.GetWireguardConfigs(), 2)
			for _, config := range resp.GetWireguardConfigs() {
				if config.GetId() == fx.extID && scenario.wantIP != "" {
					require.Equal(t, scenario.wantIP, config.GetLocation().GetCity())
				} else {
					require.Nil(t, config.GetLocation())
				}
			}
		})
	}
}
