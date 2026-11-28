package server_test

import (
	"errors"
	"testing"
	"time"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestFRPServerNotificationFailureKeepsCommittedChanges(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1), Err: errors.New("send failed")}
	ctx, user := frptest.NewContext(t, stream)
	response, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "one", AgentId: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	select {
	case <-stream.Sent:
	case <-time.After(time.Second):
		t.Fatal("notification was not attempted")
	}
	record, err := dao.NewQuery(ctx).GetFRPServer(user, response.Server.FrpServerId)
	require.NoError(t, err)
	require.EqualValues(t, 1, record.Version)
}
