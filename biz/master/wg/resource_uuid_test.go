package wg

import (
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestResourceUUID_GetUpdateDeletePreservesIdentityAndOwner(t *testing.T) {
	ctx, user := newLinkQueryTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	network := &models.Network{NetworkEntity: &models.NetworkEntity{Name: "uuid-owner", CIDR: "192.0.2.0/24", UserId: uint32(user.GetUserID()), TenantId: uint32(user.GetTenantID())}}
	require.NoError(t, db.Create(network).Error)
	_, err := uuid.Parse(network.UUID)
	require.NoError(t, err)
	read, err := WithResourceUUIDs(GetNetwork)(ctx, &pb.GetNetworkRequest{Uuid: &network.UUID})
	require.NoError(t, err)
	require.Equal(t, network.UUID, read.GetNetwork().GetUuid())
	draft := read.GetNetwork()
	draft.Id = 0
	draft.Name = "uuid-renamed"
	updated, err := WithResourceUUIDs(UpdateNetwork)(ctx, &pb.UpdateNetworkRequest{Network: draft})
	require.NoError(t, err)
	require.Equal(t, network.UUID, updated.GetNetwork().GetUuid())
	foreign := &models.Network{NetworkEntity: &models.NetworkEntity{Name: "uuid-foreign", CIDR: "198.51.100.0/24", UserId: 99, TenantId: network.TenantId}}
	require.NoError(t, db.Create(foreign).Error)
	_, err = WithResourceUUIDs(GetNetwork)(ctx, &pb.GetNetworkRequest{Uuid: &foreign.UUID})
	require.Error(t, err)
	foreign.UserId, foreign.TenantId = network.UserId, 99
	require.NoError(t, db.Save(foreign).Error)
	_, err = WithResourceUUIDs(GetNetwork)(ctx, &pb.GetNetworkRequest{Uuid: &foreign.UUID})
	require.Error(t, err)
	bad := "not-a-uuid"
	_, err = WithResourceUUIDs(GetNetwork)(ctx, &pb.GetNetworkRequest{Uuid: &bad})
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = WithResourceUUIDs(DeleteNetwork)(ctx, &pb.DeleteNetworkRequest{Uuid: &network.UUID})
	require.NoError(t, err)
	_, err = WithResourceUUIDs(GetNetwork)(ctx, &pb.GetNetworkRequest{Uuid: &network.UUID})
	require.Error(t, err)
}

func TestResourceUUID_InterfaceEndpointsAndLinkUseUUIDReferences(t *testing.T) {
	ctx, user := newLinkQueryTestCtx(t)
	network, err := WithResourceUUIDs(CreateNetwork)(ctx, &pb.CreateNetworkRequest{Network: &pb.Network{Name: "uuid-connections", Cidr: "10.0.0.0/24"}})
	require.NoError(t, err)
	networkUUID := network.GetNetwork().GetUuid()
	require.NotEmpty(t, networkUUID)
	readNetwork, err := WithResourceUUIDs(GetNetwork)(ctx, &pb.GetNetworkRequest{Uuid: &networkUUID})
	require.NoError(t, err)
	from := createTestWireGuardForLink(t, ctx, user, "embedded", uint(readNetwork.GetNetwork().GetId()), "uuid-from")
	to := createTestWireGuardForLink(t, ctx, user, "embedded", from.NetworkID, "uuid-to")
	endpoint, err := WithResourceUUIDs(CreateEndpoint)(ctx, &pb.CreateEndpointRequest{Endpoint: &pb.Endpoint{
		WireguardUuid: to.UUID, AgentId: to.AgentIDOrEmpty(), Host: "example.com", Port: 51820, Type: "udp",
	}})
	require.NoError(t, err)
	endpointUUID := endpoint.GetEndpoint().GetUuid()
	require.NotEmpty(t, endpointUUID)
	read, err := WithResourceUUIDs(GetWireGuard)(ctx, &pb.GetWireGuardRequest{Uuid: &to.UUID})
	require.NoError(t, err)
	config := read.GetWireguardConfig()
	require.Equal(t, networkUUID, config.GetNetworkUuid())
	require.Len(t, config.AdvertisedEndpoints, 1)
	config.Id, config.NetworkId = 0, 0
	config.AdvertisedEndpoints[0].Id, config.AdvertisedEndpoints[0].WireguardId = 0, 0
	config.AdvertisedEndpoints[0].WireguardUuid = to.UUID
	config.Tags = []string{"office"}
	updated, err := WithResourceUUIDs(UpdateWireGuard)(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: config})
	require.NoError(t, err)
	require.Equal(t, to.UUID, updated.GetWireguardConfig().GetUuid())
	require.Equal(t, endpointUUID, updated.GetWireguardConfig().AdvertisedEndpoints[0].GetUuid())
	created, err := WithResourceUUIDs(CreateWireGuardLink)(ctx, &pb.CreateWireGuardLinkRequest{WireguardLink: &pb.WireGuardLink{
		FromWireguardUuid: from.UUID, ToWireguardUuid: to.UUID,
		DialMode:   pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
		ToEndpoint: &pb.Endpoint{Uuid: endpointUUID}, UpBandwidthMbps: 100, DownBandwidthMbps: 50,
	}})
	require.NoError(t, err)
	link := created.GetWireguardLink()
	require.NotEmpty(t, link.GetUuid())
	require.Equal(t, from.UUID, link.GetFromWireguardUuid())
	require.Equal(t, to.UUID, link.GetToWireguardUuid())
	link.Id, link.FromWireguardId, link.ToWireguardId, link.ToEndpoint.Id = 0, 0, 0, 0
	link.UpBandwidthMbps = 80
	updatedLink, err := WithResourceUUIDs(UpdateWireGuardLink)(ctx, &pb.UpdateWireGuardLinkRequest{WireguardLink: link})
	require.NoError(t, err)
	require.Equal(t, link.GetUuid(), updatedLink.GetWireguardLink().GetUuid())
	require.Equal(t, uint32(80), updatedLink.GetWireguardLink().GetUpBandwidthMbps())
	_, err = WithResourceUUIDs(DeleteWireGuardLink)(ctx, &pb.DeleteWireGuardLinkRequest{Uuid: &link.Uuid})
	require.NoError(t, err)
	_, err = WithResourceUUIDs(GetWireGuardLink)(ctx, &pb.GetWireGuardLinkRequest{Uuid: &link.Uuid})
	require.Error(t, err)
	_, err = WithResourceUUIDs(DeleteEndpoint)(ctx, &pb.DeleteEndpointRequest{Uuid: &endpointUUID})
	require.NoError(t, err)
}
