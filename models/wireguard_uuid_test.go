package models

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestWireGuardUUIDs_CreateGeneratesUniqueIDsAndPreservesReferences(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Agent{}, &Network{}, &WireGuard{}, &Endpoint{}, &WireGuardLink{}))
	network := &Network{NetworkEntity: &NetworkEntity{Name: "uuid-network", CIDR: "192.0.2.0/24"}}
	require.NoError(t, db.Create(network).Error)
	member := &WireGuard{WireGuardEntity: &WireGuardEntity{NetworkID: network.ID, Name: "wg0", DisplayName: "uuid-member"}}
	require.NoError(t, db.Create(member).Error)
	endpoint := &Endpoint{EndpointEntity: &EndpointEntity{WireGuardID: &member.ID, Host: "192.0.2.1", Port: 51820}}
	require.NoError(t, db.Create(endpoint).Error)
	link := &WireGuardLink{WireGuardLinkEntity: &WireGuardLinkEntity{NetworkID: network.ID, FromWireGuardID: member.ID, ToWireGuardID: member.ID, ToEndpointID: &endpoint.ID}}
	require.NoError(t, db.Create(link).Error)
	seen := map[string]bool{}
	for _, table := range []string{"networks", "wireguards", "endpoints", "wireguard_links"} {
		var rows []struct {
			ID   uint
			UUID string
		}
		require.NoError(t, db.Table(table).Find(&rows).Error)
		require.Len(t, rows, 1)
		_, err := uuid.Parse(rows[0].UUID)
		require.NoError(t, err)
		require.False(t, seen[rows[0].UUID])
		seen[rows[0].UUID] = true
	}
	var saved WireGuardLink
	require.NoError(t, db.First(&saved, link.ID).Error)
	require.Equal(t, network.ID, saved.NetworkID)
	require.Equal(t, member.ID, saved.FromWireGuardID)
	require.Equal(t, endpoint.ID, *saved.ToEndpointID)
}
