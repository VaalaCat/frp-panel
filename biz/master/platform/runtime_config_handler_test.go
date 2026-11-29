package platform_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/biz/master"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/geoip"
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
		var envelope struct {
			Code int             `json:"code"`
			Body json.RawMessage `json:"body"`
		}
		require.NoError(t, json.Unmarshal(result.Body.Bytes(), &envelope))
		if result.Code != http.StatusOK {
			require.Equal(t, envelope.Code, result.Code)
		}
		var cfg models.RuntimeConfig
		if envelope.Code == 200 {
			require.NoError(t, json.Unmarshal(envelope.Body, &cfg))
		}
		return envelope.Code, cfg
	}

	baseinfoTag := func() string {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/platform/baseinfo", nil)
		req.Header.Set("Content-Type", "application/x-protobuf")
		req.Header.Set(defs.AuthorizationKey, member)
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		require.Equal(t, http.StatusOK, result.Code)
		var response pb.GetPlatformInfoResponse
		require.NoError(t, proto.Unmarshal(result.Body.Bytes(), &response))
		require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
		return response.GetAgentReleaseTag()
	}
	require.Equal(t, conf.GetReleaseTag(), baseinfoTag())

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
	code, saved := request(http.MethodPut, admin, `{"client_ip_headers":["  EO-Connecting-IP ","","eo-connecting-ip","X-Real-IP"],"agent_release_tag":"  v0.2.0  "}`)
	require.Equal(t, 200, code)
	want := models.RuntimeConfig{ClientIPHeaders: []string{"EO-Connecting-IP", "X-Real-IP"}, AgentReleaseTag: "v0.2.0"}
	require.Equal(t, "v0.2.0", baseinfoTag())
	require.Equal(t, want, saved)
	code, read := request(http.MethodGet, admin, "")
	require.Equal(t, 200, code)
	require.Equal(t, want, read)
	persisted, err := dao.NewQuery(ctx).GetRuntimeConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, want, persisted)

	// 4. 浏览器使用的 protobuf 接口也能清空配置并重新保存。
	for _, tag := range []string{"", want.AgentReleaseTag} {
		headers := []string{}
		if tag != "" {
			headers = want.ClientIPHeaders
		}
		body, err := proto.Marshal(&pb.UpdateRuntimeConfigRequest{ClientIpHeaders: headers, AgentReleaseTag: tag})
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
		require.Equal(t, tag, response.GetAgentReleaseTag())
		require.Equal(t, conf.GetReleaseTag(), response.GetDefaultAgentReleaseTag())
		if tag == "" {
			require.Equal(t, conf.GetReleaseTag(), baseinfoTag())
		}
	}

	// 5. 无效名称和写库失败都保留已经发布的配置。
	code, _ = request(http.MethodPut, admin, `{"client_ip_headers":["Bad: Header"]}`)
	require.NotEqual(t, 200, code)
	require.Equal(t, want, instance.GetRuntimeConfig())
	for _, tag := range []string{"v1 2", "release/v1", "release\\v1", "v1..2", ".", "v1\x00", "v1\u00a02", "v1:rc", "-v1", ".v1", "版本"} {
		body, err := json.Marshal(map[string]string{"agent_release_tag": tag})
		require.NoError(t, err)
		code, _ = request(http.MethodPut, admin, string(body))
		require.Equal(t, http.StatusBadRequest, code, "unexpected response for %q", tag)
		require.Equal(t, want, instance.GetRuntimeConfig())
	}
	// 6. 面板地址持久化，未提交新地址时保留现有地址。
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		t.Error("panel download reached a local server")
	}))
	defer server.Close()
	resolver := geoip.NewResolver("", "", "")
	defer resolver.Close()
	instance.SetGeoIPResolver(resolver)
	localURL := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	urlJSON, err := json.Marshal(map[string]string{"geoip_db_url": " " + localURL + " "})
	require.NoError(t, err)
	code, saved = request(http.MethodPut, admin, string(urlJSON))
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, localURL, saved.GeoIPDBURL)
	code, saved = request(http.MethodPut, admin, `{"agent_release_tag":"v0.2.0"}`)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, localURL, saved.GeoIPDBURL)
	persisted, err = dao.NewQuery(ctx).GetRuntimeConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, localURL, persisted.GeoIPDBURL)

	// 7. 下载失败通过状态枚举返回，显式空地址恢复回退状态。
	geoIPRequest := func(method string, reqBody *pb.UpdateRuntimeConfigRequest) *pb.RuntimeConfigResponse {
		var body []byte
		if reqBody != nil {
			var err error
			body, err = proto.Marshal(reqBody)
			require.NoError(t, err)
		}
		req := httptest.NewRequest(method, "/api/v2/platform/runtime-config", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/x-protobuf")
		req.Header.Set(defs.AuthorizationKey, admin)
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		require.Equal(t, http.StatusOK, result.Code)
		response := &pb.RuntimeConfigResponse{}
		require.NoError(t, proto.Unmarshal(result.Body.Bytes(), response))
		return response
	}
	require.Eventually(t, func() bool {
		result := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v2/platform/runtime-config", nil)
		req.Header.Set("Content-Type", "application/x-protobuf")
		req.Header.Set(defs.AuthorizationKey, admin)
		router.ServeHTTP(result, req)
		var response pb.RuntimeConfigResponse
		return result.Code == http.StatusOK && proto.Unmarshal(result.Body.Bytes(), &response) == nil &&
			response.GetGeoipDbUrl() == localURL && response.GetGeoipDbStatus() == pb.GeoIPDBStatus_GEO_IP_DB_STATUS_FAILED
	}, 5*time.Second, 10*time.Millisecond)
	code, _ = request(http.MethodPut, admin, `{"geoip_db_url":"file:///geoip.mmdb"}`)
	require.Equal(t, http.StatusBadRequest, code)
	require.Equal(t, localURL, instance.GetRuntimeConfig().GeoIPDBURL)
	response := geoIPRequest(http.MethodPut, &pb.UpdateRuntimeConfigRequest{
		ClientIpHeaders: want.ClientIPHeaders,
		AgentReleaseTag: want.AgentReleaseTag,
		GeoipDbUrl:      proto.String(""),
	})
	require.Empty(t, response.GetGeoipDbUrl())
	require.Equal(t, pb.GeoIPDBStatus_GEO_IP_DB_STATUS_UNSPECIFIED, response.GetGeoipDbStatus())
	persisted, err = dao.NewQuery(ctx).GetRuntimeConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, want, persisted)

	// 8. 写库失败保留上次已发布的配置。
	require.NoError(t, db.Migrator().DropTable(&models.SystemSetting{}))
	code, _ = request(http.MethodPut, admin, `{"client_ip_headers":["CF-Connecting-IP"]}`)
	require.NotEqual(t, 200, code)
	require.Equal(t, want, instance.GetRuntimeConfig())
}
