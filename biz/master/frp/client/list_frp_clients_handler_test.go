package client_test

import (
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestFRPClientListCountsOnlyReturnedRows(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)})
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(user, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	for _, id := range []string{"a", "b"} {
		require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(user, &models.FRPClient{FRPClientID: id, Name: id, AgentID: lo.ToPtr("a1"), FRPServerID: lo.ToPtr("entry"), ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	}
	for _, id := range []string{"one", "two"} {
		require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Create(&models.FRPClientProxy{FRPClientProxyID: id, FRPClientID: "a", TenantID: user.TenantID, Name: id, ProxyType: "tcp"}).Error)
	}
	first, err := frpclient.ListFRPClients(ctx, &pb.ListFRPClientsRequest{Page: 1, PageSize: 1})
	require.NoError(t, err)
	require.EqualValues(t, 2, first.Total)
	require.Len(t, first.Clients, 1)
	require.Equal(t, map[string]int64{"a": 2}, first.ServiceCounts)
	second, err := frpclient.ListFRPClients(ctx, &pb.ListFRPClientsRequest{Page: 2, PageSize: 1})
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"b": 0}, second.ServiceCounts)
}

// 名称、节点、网关顺序两两不同：名称升序 c1 c2 c3；节点升序 c3 c1 c2；网关升序 c2 c1 c3（c3 没有网关，排最后）。
func TestFRPClientListSortsByGatewayName(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)})
	for id, name := range map[string]string{"n1": "m-node", "n2": "z-node", "n3": "a-node"} {
		require.NoError(t, dao.NewMutation(ctx).CreateAgent(user, &models.Agent{AgentID: id, Name: name, Secret: id}))
	}
	for id, name := range map[string]string{"gw-b": "b-gw", "gw-a": "A-gw"} {
		require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(user, &models.FRPServer{FRPServerID: id, Name: name, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	}
	for _, row := range []struct {
		id, agent string
		gateway   *string
	}{
		{"c1", "n1", lo.ToPtr("gw-b")},
		{"c2", "n2", lo.ToPtr("gw-a")},
		{"c3", "n3", nil},
	} {
		require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(user, &models.FRPClient{FRPClientID: row.id, Name: row.id, AgentID: lo.ToPtr(row.agent), FRPServerID: row.gateway, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	}
	names := func(sort *pb.ListSort) []string {
		resp, err := frpclient.ListFRPClients(ctx, &pb.ListFRPClientsRequest{Sort: sort})
		require.NoError(t, err)
		out := make([]string, 0, len(resp.Clients))
		for _, client := range resp.Clients {
			out = append(out, client.Name)
		}
		return out
	}
	require.Equal(t, []string{"c1", "c2", "c3"}, names(nil))
	require.Equal(t, []string{"c2", "c1", "c3"}, names(&pb.ListSort{Field: "gateway"}))
	require.Equal(t, []string{"c1", "c2", "c3"}, names(&pb.ListSort{Field: "gateway", Desc: true}))
	require.Equal(t, []string{"c3", "c1", "c2"}, names(&pb.ListSort{Field: "node"}))
	require.Equal(t, []string{"c2", "c1", "c3"}, names(&pb.ListSort{Field: "node", Desc: true}))
}
