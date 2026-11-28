package agent

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestAgentHandlersRejectInvalidUser(t *testing.T) {
	for _, tc := range []struct {
		name string
		user *models.UserEntity
	}{
		{"missing", nil},
		{"banned", &models.UserEntity{UserID: 1, Status: models.STATUS_BANED}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, tc.user), app.NewApp())
			created, err := CreateAgent(ctx, &pb.CreateAgentRequest{Name: "home"})
			require.Error(t, err)
			require.Nil(t, created)
			_, err = GetAgent(ctx, &pb.GetAgentRequest{AgentId: "a"})
			require.Error(t, err)
			_, err = ListAgents(ctx, &pb.ListAgentsRequest{})
			require.Error(t, err)
		})
	}
}

func TestAgentHandlersReturnDatabaseFailures(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	dbm := models.NewDBManager(defs.DBTypeSQLite3)
	dbm.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	instance := app.NewApp()
	instance.SetDBManager(dbm)
	user := &models.UserEntity{UserID: 1, Status: models.STATUS_NORMAL}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, user), instance)
	created, err := CreateAgent(ctx, &pb.CreateAgentRequest{Name: "home"})
	require.Error(t, err)
	require.Nil(t, created, "failed storage must not return a usable identity or credential")
	_, err = GetAgent(ctx, &pb.GetAgentRequest{AgentId: "a"})
	require.Error(t, err)
	_, err = ListAgents(ctx, &pb.ListAgentsRequest{})
	require.Error(t, err)
}
