package server_test

import (
	"errors"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestFRPServerListCountsOnlyReturnedRows(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)})
	for _, id := range []string{"a", "b"} {
		require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(user, &models.FRPServer{FRPServerID: id, Name: id, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(user, &models.FRPClient{FRPClientID: "client", Name: "client", AgentID: lo.ToPtr("a1"), FRPServerID: lo.ToPtr("a"), ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	for _, id := range []string{"one", "two"} {
		require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Create(&models.FRPClientProxy{FRPClientProxyID: id, FRPClientID: "client", TenantID: user.TenantID, Name: id, ProxyType: "https"}).Error)
	}
	first, err := frpserver.ListFRPServers(ctx, &pb.ListFRPServersRequest{Page: 1, PageSize: 1, External: lo.ToPtr(true)})
	require.NoError(t, err)
	require.EqualValues(t, 2, first.Total)
	require.Len(t, first.Servers, 1)
	require.Equal(t, map[string]int64{"a": 2}, first.ServiceCounts)
	second, err := frpserver.ListFRPServers(ctx, &pb.ListFRPServersRequest{Page: 2, PageSize: 1})
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"b": 0}, second.ServiceCounts)
}

func TestFRPServerListSortsByNodeWithExternalLast(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)})
	for id, name := range map[string]string{"z": "zeta-node", "y": "Alpha-node"} {
		require.NoError(t, dao.NewMutation(ctx).CreateAgent(user, &models.Agent{AgentID: id, Name: name, Secret: id}))
	}
	for id, agent := range map[string]*string{"gw-1": lo.ToPtr("z"), "gw-2": lo.ToPtr("y"), "gw-3": nil} {
		require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(user, &models.FRPServer{FRPServerID: id, Name: id, AgentID: agent, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	}
	names := func(req *pb.ListFRPServersRequest) []string {
		resp, err := frpserver.ListFRPServers(ctx, req)
		require.NoError(t, err)
		out := make([]string, 0, len(resp.Servers))
		for _, server := range resp.Servers {
			out = append(out, server.Name)
		}
		return out
	}
	require.Equal(t, []string{"gw-2", "gw-1", "gw-3"}, names(&pb.ListFRPServersRequest{Sort: &pb.ListSort{Field: "node"}}))
	require.Equal(t, []string{"gw-1", "gw-2", "gw-3"}, names(&pb.ListFRPServersRequest{Sort: &pb.ListSort{Field: "node", Desc: true}}))

	desc := &pb.ListSort{Field: "node", Desc: true}
	paged := append(names(&pb.ListFRPServersRequest{Page: 1, PageSize: 2, Sort: desc}), names(&pb.ListFRPServersRequest{Page: 2, PageSize: 2, Sort: desc})...)
	require.Equal(t, []string{"gw-1", "gw-2", "gw-3"}, paged)

	_, err := frpserver.ListFRPServers(ctx, &pb.ListFRPServersRequest{Sort: &pb.ListSort{Field: "secret"}})
	require.True(t, errors.Is(err, dao.ErrUnsupportedSort))
}
