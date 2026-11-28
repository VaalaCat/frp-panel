package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// 用户名不存在时，登录页看到的要和密码错误完全一样。
func TestLoginUnknownUserMatchesWrongPassword(t *testing.T) {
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
	hashed, err := bcrypt.GenerateFromPassword([]byte("right-pass"), bcrypt.MinCost)
	require.NoError(t, err)
	require.NoError(t, dao.NewMutation(app.NewContext(context.Background(), instance)).CreateUser(&models.UserEntity{
		UserID: 1, TenantID: 1, UserName: "alice", Email: "alice@example.com", Password: string(hashed),
	}))
	router := gin.New()
	router.POST("/login", app.Wrapper(instance, LoginHandler))
	login := func(username, password string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/login",
			strings.NewReader(`{"username":"`+username+`","password":"`+password+`"}`))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}

	wrongPassword := login("alice", "bad-pass")
	unknownUser := login("nobody", "bad-pass")
	require.Contains(t, wrongPassword.Body.String(), "invalid username or password")
	require.Equal(t, wrongPassword.Code, unknownUser.Code)
	require.JSONEq(t, wrongPassword.Body.String(), unknownUser.Body.String())
}
