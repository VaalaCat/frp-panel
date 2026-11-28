package agent

import (
	"context"
	"errors"
	"testing"

	bizcommon "github.com/VaalaCat/frp-panel/biz/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type failedLogMasterClient struct{ pb.MasterClient }

func (failedLogMasterClient) PushAgentStreamLog(context.Context, ...grpc.CallOption) (pb.Master_PushAgentStreamLogClient, error) {
	return nil, errors.New("upload unavailable")
}

type logMasterClient struct{ client pb.MasterClient }

func (c logMasterClient) Call() pb.MasterClient { return c.client }

func TestStartStreamLogOpenFailureLeavesHookAvailable(t *testing.T) {
	instance := app.NewApp()
	hook := bizcommon.NewHookMgr(logrus.New())
	defer hook.Close()
	instance.SetStreamLogHookMgr(hook)
	instance.SetMasterCli(logMasterClient{client: failedLogMasterClient{}})
	response, err := StartStreamLog(app.NewContext(context.Background(), instance), &pb.StartSteamLogRequest{SessionId: "logs-1"})
	require.ErrorContains(t, err, "upload unavailable")
	require.Nil(t, response)
	require.NoError(t, hook.Start(context.Background(), "logs-2", nil, func(string) error { return nil }, func() {}))
}
