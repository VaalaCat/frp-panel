// Package frptest 为 FRP 业务测试提供共享数据库和 Agent 通知环境。
package frptest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

func RequireNoNotification(t *testing.T, stream *NotificationStream) {
	t.Helper()
	select {
	case message := <-stream.Sent:
		t.Fatalf("unexpected conversion notification: %v", message)
	case <-time.After(30 * time.Millisecond):
	}
}

type NotificationStream struct {
	pb.Master_ConnectServer
	Sent chan *pb.MasterMessage
	Err  error
}

func (s *NotificationStream) Send(message *pb.MasterMessage) error {
	s.Sent <- message
	return s.Err
}

// AddTrafficDB 给测试夹具登记独立的 SQLite 流量库。
func AddTrafficDB(t *testing.T, manager app.DBManager) {
	t.Helper()
	// 1. 打开单连接内存库，迁移流量表并登记日志库角色。
	logDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	logPool, err := logDB.DB()
	require.NoError(t, err)
	logPool.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = logPool.Close() })
	require.NoError(t, logDB.AutoMigrate(&models.FRPTraffic{}))
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleLogDB, logDB)
}

func NewContext(t *testing.T, stream *NotificationStream) (*app.Context, *models.UserEntity) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&models.Agent{}, &models.Worker{}, &models.FRPClient{}, &models.FRPClientProxy{}, &models.FRPClientVisitor{}, &models.FRPServer{}))
	manager := models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	AddTrafficDB(t, manager)
	instance := app.NewApp()
	instance.SetDBManager(manager)
	instance.SetControlConnections(rpc.NewControlConnections())
	instance.SetAgentRecvMap(&sync.Map{})
	connector := defs.NewConnector("a1", "session", stream)
	instance.GetControlConnections().Publish(connector)
	t.Cleanup(func() { connector.Terminate(nil) })
	user := &models.UserEntity{UserID: 1, TenantID: 1}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, user), instance)
	require.NoError(t, dao.NewMutation(ctx).CreateAgent(user, &models.Agent{AgentID: "a1", Name: "agent", Secret: "secret"}))
	return ctx, user
}

func AddAgent(t *testing.T, ctx *app.Context, user models.UserInfo, id string, stream *NotificationStream) {
	t.Helper()
	require.NoError(t, dao.NewMutation(ctx).CreateAgent(user, &models.Agent{AgentID: id, Name: id, Secret: "secret"}))
	connector := defs.NewConnector(id, "session-"+id, stream)
	ctx.GetApp().GetControlConnections().Publish(connector)
	t.Cleanup(func() { connector.Terminate(nil) })
}

func RequireClientNotification(t *testing.T, stream *NotificationStream, agentID, clientID string, version int64) {
	t.Helper()
	select {
	case message := <-stream.Sent:
		change := &pb.FRPClientChanged{}
		require.NoError(t, proto.Unmarshal(message.Data, change))
		require.Equal(t, agentID, message.AgentId)
		require.Equal(t, clientID, change.FrpClientId)
		require.Equal(t, version, change.Version)
	case <-time.After(time.Second):
		t.Fatal("notification not sent")
	}
}

func RequireServerNotification(t *testing.T, stream *NotificationStream, agentID, serverID string, version int64) {
	t.Helper()
	select {
	case message := <-stream.Sent:
		require.Equal(t, pb.Event_EVENT_FRPSERVER_CHANGED, message.GetEvent())
		change := &pb.FRPServerChanged{}
		require.NoError(t, proto.Unmarshal(message.Data, change))
		require.Equal(t, agentID, message.AgentId)
		require.Equal(t, serverID, change.FrpServerId)
		require.Equal(t, version, change.Version)
	case <-time.After(time.Second):
		t.Fatal("notification not sent")
	}
}
