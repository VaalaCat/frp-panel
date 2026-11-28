package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/cache"
	"github.com/VaalaCat/frp-panel/services/dao"
	plugin "github.com/fatedier/frp/pkg/plugin/server"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestFRPAuthenticationCacheAndCredentialUpdate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&models.User{}))
	manager := models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	instance := app.NewApp()
	instance.SetDBManager(manager)
	cache.InitCache(conf.Config{})
	ctx := app.NewContext(context.Background(), instance)
	user := &models.UserEntity{UserID: 1, TenantID: 1, UserName: "alice", Token: "old-token"}
	require.NoError(t, dao.NewMutation(ctx).CreateUser(user))
	router := gin.New()
	router.POST("/auth", MakeGinHandlerFunc(instance, HandleLogin))
	login := func(name, token string) plugin.Response {
		t.Helper()
		body, err := json.Marshal(map[string]any{"op": "Login", "content": map[string]any{"user": name, "metas": map[string]string{"token": token}}})
		require.NoError(t, err)
		r := httptest.NewRecorder()
		router.ServeHTTP(r, httptest.NewRequest("POST", "/auth", bytes.NewReader(body)))
		require.Equal(t, 200, r.Code)
		var result plugin.Response
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &result))
		return result
	}
	require.True(t, login("alice", "wrong").Reject)
	require.True(t, login("alice", "old-token").Unchange)
	queries := 0
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("auth-query-count", func(tx *gorm.DB) { queries++ }))
	require.True(t, login("alice", "old-token").Unchange)
	require.Zero(t, queries, "repeat authentication must hit the cache")
	user.Token = "new-token"
	require.NoError(t, dao.NewMutation(ctx).UpdateUser(user, user))
	require.True(t, login("alice", "old-token").Reject, "rotating the token must invalidate a populated cache")
	require.True(t, login("alice", "new-token").Unchange)
	user.UserName = "renamed"
	require.NoError(t, dao.NewMutation(ctx).UpdateUser(user, user))
	require.True(t, login("alice", "new-token").Reject)
	require.True(t, login("renamed", "new-token").Unchange)
	user.Status = models.STATUS_BANED
	require.NoError(t, dao.NewMutation(ctx).AdminUpdateUser(user, user))
	require.True(t, login("renamed", "new-token").Reject)
}
