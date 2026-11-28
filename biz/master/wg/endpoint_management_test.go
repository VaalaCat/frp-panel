package wg

import (
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestEndpointManagement_BindsOwnedInterfaceAndClearsWSURI(t *testing.T) {
	ctx, user := newLinkQueryTestCtx(t)
	member := createTestWireGuardForLink(t, ctx, user, defs.WGBackendEmbedded, 1, "endpoint")
	_, err := CreateEndpoint(ctx, &pb.CreateEndpointRequest{Endpoint: &pb.Endpoint{
		AgentId: member.AgentIDOrEmpty(), WireguardId: uint32(member.ID), Host: "example.com", Port: 443, Type: "ws", Uri: "wss://example.com/ws",
	}})
	require.NoError(t, err)
	endpoints, err := dao.NewQuery(ctx).ListEndpointsWithFilters(user, 1, 20, "", member.ID, "")
	require.NoError(t, err)
	require.Len(t, endpoints, 1)
	endpoint := endpoints[0].ToPB()
	endpoint.Type, endpoint.Uri, endpoint.Port = "udp", "", 51820
	_, err = UpdateEndpoint(ctx, &pb.UpdateEndpointRequest{Endpoint: endpoint})
	require.NoError(t, err)
	saved, err := dao.NewQuery(ctx).GetEndpointByID(user, uint(endpoint.Id))
	require.NoError(t, err)
	require.Empty(t, saved.Uri)
	_, err = DeleteEndpoint(ctx, &pb.DeleteEndpointRequest{Id: &endpoint.Id})
	require.NoError(t, err)
	endpoints, err = dao.NewQuery(ctx).ListEndpointsWithFilters(user, 1, 20, "", member.ID, "")
	require.NoError(t, err)
	require.Empty(t, endpoints)
}

func TestEndpointManagement_RejectsMismatchedAgentBeforeWrite(t *testing.T) {
	ctx, user := newLinkQueryTestCtx(t)
	first := createTestWireGuardForLink(t, ctx, user, defs.WGBackendEmbedded, 1, "first-endpoint")
	second := createTestWireGuardForLink(t, ctx, user, defs.WGBackendEmbedded, 1, "second-endpoint")
	_, err := CreateEndpoint(ctx, &pb.CreateEndpointRequest{Endpoint: &pb.Endpoint{AgentId: first.AgentIDOrEmpty(), WireguardId: uint32(second.ID), Host: "example.com", Port: 51820}})
	require.Error(t, err)
	count, err := dao.NewQuery(ctx).CountEndpoints(user)
	require.NoError(t, err)
	require.Zero(t, count)
}
