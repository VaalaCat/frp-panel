package master

import (
	"context"
	"net"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

type server struct {
	pb.UnimplementedMasterServer
	appInstance app.Application
}

func newRpcServer(appInstance app.Application, creds credentials.TransportCredentials) *grpc.Server {
	s := grpc.NewServer(grpc.Creds(creds))
	pb.RegisterMasterServer(s, &server{
		appInstance: appInstance,
	})
	return s
}

func runRpcServer(appInstance app.Application, s *grpc.Server) {
	ctx := context.Background()

	lis, err := net.Listen("tcp", conf.RPCListenAddr(appInstance.GetConfig()))
	if err != nil {
		logger.Logger(ctx).Fatalf("rpc server failed to listen: %v", err)
	}

	logger.Logger(ctx).Infof("start server")
	if err := s.Serve(lis); err != nil {
		logger.Logger(ctx).Fatalf("failed to serve: %v", err)
	}
}
