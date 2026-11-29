package platform_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/biz/master"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestRuntimeConfigAPI(t *testing.T) {
	// 1. 建立包含管理员和普通用户的真实 API 路由。
	ctx, _ := frptest.NewContext(t, &frptest.NotificationStream{})
	instance := ctx.GetApp()
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.User{}, &models.SystemSetting{}))
	config := conf.Config{}
	config.App.GlobalSecret = "runtime-config-test-secret"
	config.App.CookieAge = 3600
	instance.SetConfig(config)
	for id, role := range []string{defs.UserRole_Admin, defs.UserRole_Normal} {
		require.NoError(t, db.Create(&models.User{UserEntity: &models.UserEntity{
			UserID: id + 1, TenantID: 1, UserName: role, Role: role, Status: 1, Email: role + "@example.com",
		}}).Error)
	}
	admin := conf.GetJWTWithAllPermission(config, 1)
	member := conf.GetJWTWithAllPermission(config, 2)
	router := gin.New()
	master.ConfigureRouter(instance, router)
	request := func(method, token, body string) (int, models.RuntimeConfig) {
		req := httptest.NewRequest(method, "/api/v2/platform/runtime-config", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(defs.AuthorizationKey, token)
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		require.Equal(t, http.StatusOK, result.Code)
		var envelope struct {
			Code int             `json:"code"`
			Body json.RawMessage `json:"body"`
		}
		require.NoError(t, json.Unmarshal(result.Body.Bytes(), &envelope))
		var cfg models.RuntimeConfig
		if envelope.Code == 200 {
			require.NoError(t, json.Unmarshal(envelope.Body, &cfg))
		}
		return envelope.Code, cfg
	}

	// 2. GET 和 PUT 都要求管理员身份。
	for _, token := range []string{"", member} {
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			code, _ := request(method, token, `{"client_ip_headers":["X-Real-IP"]}`)
			require.NotEqual(t, 200, code)
		}
	}
	code, _ := request(http.MethodGet, admin, "")
	require.Equal(t, 200, code)

	// 3. 请求头去空白、去空项并按大小写无关的名称去重。
	code, saved := request(http.MethodPut, admin, `{"client_ip_headers":["  EO-Connecting-IP ","","eo-connecting-ip","X-Real-IP"]}`)
	require.Equal(t, 200, code)
	want := models.RuntimeConfig{ClientIPHeaders: []string{"EO-Connecting-IP", "X-Real-IP"}}
	require.Equal(t, want, saved)
	code, read := request(http.MethodGet, admin, "")
	require.Equal(t, 200, code)
	require.Equal(t, want, read)
	persisted, err := dao.NewQuery(ctx).GetRuntimeConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, want, persisted)

	// 4. 浏览器使用的 protobuf 接口也能清空配置并重新保存。
	for _, headers := range [][]string{{}, want.ClientIPHeaders} {
		body, err := proto.Marshal(&pb.UpdateRuntimeConfigRequest{ClientIpHeaders: headers})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPut, "/api/v2/platform/runtime-config", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/x-protobuf")
		req.Header.Set(defs.AuthorizationKey, admin)
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		require.Equal(t, http.StatusOK, result.Code)
		var response pb.RuntimeConfigResponse
		require.NoError(t, proto.Unmarshal(result.Body.Bytes(), &response))
		require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
		require.ElementsMatch(t, headers, response.GetClientIpHeaders())
		require.Equal(t, headers, instance.GetRuntimeConfig().ClientIPHeaders)
	}

	// 5. 无效名称和写库失败都保留已经发布的配置。
	code, _ = request(http.MethodPut, admin, `{"client_ip_headers":["Bad: Header"]}`)
	require.NotEqual(t, 200, code)
	require.Equal(t, want, instance.GetRuntimeConfig())
	require.NoError(t, db.Migrator().DropTable(&models.SystemSetting{}))
	code, _ = request(http.MethodPut, admin, `{"client_ip_headers":["CF-Connecting-IP"]}`)
	require.NotEqual(t, 200, code)
	require.Equal(t, want, instance.GetRuntimeConfig())
}
