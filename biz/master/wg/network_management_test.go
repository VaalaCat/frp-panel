package wg

import (
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestNetworkManagement_UpdateReturnsPersistedACL(t *testing.T) {
	ctx, user := newLinkQueryTestCtx(t)
	require.NoError(t, dao.NewMutation(ctx).CreateNetwork(user, &models.NetworkEntity{Name: "network-acl", CIDR: "192.0.2.0/24"}))
	networks, err := dao.NewQuery(ctx).ListNetworks(user, 1, 10, nil)
	require.NoError(t, err)
	network := networks[0].ToPB()
	network.Acl = &pb.AclConfig{Acls: []*pb.AclRuleConfig{{Action: "accept", Src: []string{"office"}, Dst: []string{"server"}}}}
	resp, err := UpdateNetwork(ctx, &pb.UpdateNetworkRequest{Network: network})
	require.NoError(t, err)
	require.Equal(t, network.Id, resp.GetNetwork().GetId())
	saved, err := dao.NewQuery(ctx).GetNetworkByID(user, uint(network.Id))
	require.NoError(t, err)
	require.Equal(t, []string{"office"}, saved.ToPB().GetAcl().GetAcls()[0].GetSrc())
}

func TestNetworkManagement_SearchNameAndAddressPreservesOwnerScope(t *testing.T) {
	ctx, user := newLinkQueryTestCtx(t)
	require.NoError(t, dao.NewMutation(ctx).CreateNetwork(user, &models.NetworkEntity{
		Name: "network-search", CIDR: "192.0.2.0/24",
	}))
	foreign := &models.Network{NetworkEntity: &models.NetworkEntity{
		Name: "network-search-foreign", CIDR: "192.0.2.0/24", UserId: 2, TenantId: 1,
	}}
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Create(foreign).Error)
	for _, keyword := range []string{"network-search", "192.0.2", "no-match"} {
		t.Run(keyword, func(t *testing.T) {
			resp, err := ListNetworks(ctx, &pb.ListNetworksRequest{
				Page: lo32(int32(1)), PageSize: lo32(int32(10)), Keyword: &keyword,
			})
			require.NoError(t, err)
			if keyword == "no-match" {
				require.Empty(t, resp.GetNetworks())
				require.Zero(t, resp.GetTotal())
				return
			}
			require.Len(t, resp.GetNetworks(), 1)
			require.EqualValues(t, 1, resp.GetTotal())
			require.Equal(t, "network-search", resp.GetNetworks()[0].GetName())
		})
	}
}
func TestNetworkManagement_UpdateRejectsOtherOwner(t *testing.T) {
	ctx, _ := newLinkQueryTestCtx(t)
	foreign := &models.Network{Model: gorm.Model{ID: 22}, NetworkEntity: &models.NetworkEntity{Name: "foreign", CIDR: "198.51.100.0/24", UserId: 2, TenantId: 1}}
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Create(foreign).Error)
	_, err := UpdateNetwork(ctx, &pb.UpdateNetworkRequest{Network: &pb.Network{Id: 22, Name: "changed", Cidr: "198.51.100.0/24"}})
	require.Error(t, err)
}
