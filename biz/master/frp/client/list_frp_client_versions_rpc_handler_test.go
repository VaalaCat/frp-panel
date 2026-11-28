package client_test

import (
	"context"
	"testing"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestFRPClientVersionHandlersNilAndCanceledRequests(t *testing.T) {
	ctx, _ := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)})
	_, err := frpclient.ListFRPClientVersions(ctx, nil)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	_, err = frpclient.PullFRPClientConfig(ctx, nil)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	_, err = frpserver.ListFRPServerVersions(ctx, nil)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	_, err = frpserver.PullFRPServerConfig(ctx, nil)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	canceledCtx := app.NewContext(canceled, ctx.GetApp())
	base := &pb.AgentBase{AgentId: "a1", Secret: "secret"}
	_, err = frpclient.ListFRPClientVersions(canceledCtx, &pb.ListFRPClientVersionsRequest{Base: base})
	require.Equal(t, codes.Canceled, status.Code(err))
	_, err = frpclient.PullFRPClientConfig(canceledCtx, &pb.PullFRPClientConfigRequest{Base: base, FrpClientId: "one"})
	require.Equal(t, codes.Canceled, status.Code(err))
	_, err = frpserver.ListFRPServerVersions(canceledCtx, &pb.ListFRPServerVersionsRequest{Base: base})
	require.Equal(t, codes.Canceled, status.Code(err))
	_, err = frpserver.PullFRPServerConfig(canceledCtx, &pb.PullFRPServerConfigRequest{Base: base, FrpServerId: "one"})
	require.Equal(t, codes.Canceled, status.Code(err))
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Migrator().DropTable(&models.Agent{}))
	_, err = frpclient.ListFRPClientVersions(ctx, &pb.ListFRPClientVersionsRequest{Base: base})
	require.Equal(t, codes.Internal, status.Code(err))
}
