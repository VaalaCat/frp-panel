package client_test

import (
	"net/http/httptest"
	"testing"
	"time"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestFRPClientNotificationCapturesValuesBeforeGinReuse(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)}
	ctx, _ := frptest.NewContext(t, stream)
	httpCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	httpCtx.Request = httptest.NewRequest("POST", "/", nil)
	frpclient.NotifyFRPClientChanged(app.NewContext(httpCtx, ctx.GetApp()), "a1", "original", 7)
	httpCtx.Request = httptest.NewRequest("GET", "/reused", nil)
	select {
	case message := <-stream.Sent:
		change := &pb.FRPClientChanged{}
		require.NoError(t, proto.Unmarshal(message.Data, change))
		require.Equal(t, "a1", message.AgentId)
		require.Equal(t, "original", change.FrpClientId)
		require.EqualValues(t, 7, change.Version)
	case <-time.After(time.Second):
		t.Fatal("notification not sent")
	}
}
