package wg

import (
	"encoding/base64"
	"encoding/hex"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAnnotateTopologyEdges_UsesIndependentRuntimeObservations(t *testing.T) {
	ctx, _ := newLinkQueryTestCtx(t)
	first := testWireGuardWithDisplayName(t, 1, "shared-agent", "first")
	second := testWireGuardWithDisplayName(t, 2, "shared-agent", "second")
	third := testWireGuardWithDisplayName(t, 3, "shared-agent", "third")
	secondKey, err := second.DerivePublicKey()
	require.NoError(t, err)
	raw, err := base64.StdEncoding.DecodeString(secondKey)
	require.NoError(t, err)
	ctx.GetApp().GetNetworkTopologyCache().SetRuntimeInfo(1, &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{
		{PublicKey: hex.EncodeToString(raw), Endpoint: "198.51.100.2:51820", ActiveTransport: "udp"},
	}})
	links := []*pb.WireGuardLink{
		{ToWireguardId: 2, ToEndpoint: &pb.Endpoint{Type: "ws", Uri: "wss://configured.example/ws"}},
		{ToWireguardId: 3, ToEndpoint: &pb.Endpoint{Type: "udp"}},
	}
	adjs := map[uint32]*pb.WireGuardLinks{1: {Links: links}, 2: {Links: []*pb.WireGuardLink{{ToWireguardId: 1}}}}
	annotateTopologyEdges(ctx, adjs, &wgsvc.RouteState{UsedEdges: map[wgsvc.EdgeKey]struct{}{}}, []*models.WireGuard{first, second, third})
	require.Equal(t, "udp", links[0].GetActiveTransport())
	require.Empty(t, links[1].GetActiveTransport(), "same Agent does not identify a Peer")
	require.Empty(t, adjs[2].Links[0].GetActiveTransport(), "the reverse side has no report")
	field := links[0].ProtoReflect().Descriptor().Fields().ByName("runtime_endpoint")
	require.NotNil(t, field)
	require.True(t, links[0].ProtoReflect().Has(field))
	require.Equal(t, "198.51.100.2:51820", links[0].ProtoReflect().Get(field).String())
	require.False(t, links[1].ProtoReflect().Has(field))
}
