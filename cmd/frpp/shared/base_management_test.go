package shared

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	gormlogger "gorm.io/gorm/logger"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestBaseManagementV2AccountAndToken(t *testing.T) {
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "master.db"))
	cfg := master.instance.GetConfig()
	cfg.App.CookieName, cfg.App.CookiePath = "frpp-test", "/"
	master.instance.SetConfig(cfg)
	registered := &pb.RegisterResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{
		Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("admin@example.com"),
	}, registered))
	login := &pb.LoginResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/login", &pb.LoginRequest{Username: proto.String("admin"), Password: proto.String("password")}, login))
	token := login.GetToken()
	require.NotEmpty(t, token)
	user := &pb.GetUserInfoResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/user/get", &pb.GetUserInfoRequest{}, user))
	require.Equal(t, defs.UserRole_Admin, user.GetUserInfo().GetRole())
	// v2 用户资料更新不再依赖旧 Client/Server 表或发送旧 Client 配置。
	db := master.dbManager.GetDefaultDB()
	require.NoError(t, db.Migrator().DropTable("clients", "servers"))
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/user/update", &pb.UpdateUserInfoRequest{UserInfo: &pb.User{
		Email: proto.String("updated@example.com"), RawPassword: proto.String("new-password"), Role: proto.String("forged"), TenantID: proto.Int64(99),
	}, CurrentPassword: proto.String("password")}, &pb.UpdateUserInfoResponse{}))
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/user/get", &pb.GetUserInfoRequest{}, user))
	require.Equal(t, "updated@example.com", user.GetUserInfo().GetEmail())
	require.Equal(t, defs.UserRole_Admin, user.GetUserInfo().GetRole())
	require.NotEqualValues(t, 99, user.GetUserInfo().GetTenantID())
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/login", &pb.LoginRequest{Username: proto.String("admin"), Password: proto.String("new-password")}, login))
	signed := &pb.SignTokenResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, login.GetToken(), "/api/v2/user/sign-token", &pb.SignTokenRequest{
		ExpiresIn: proto.Int64(3600), Permissions: []*pb.APIPermission{{Method: proto.String("POST"), Path: proto.String("/api/v2/agent/create")}},
	}, signed))
	created := &pb.CreateAgentResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, signed.GetToken(), "/api/v2/agent/create", &pb.CreateAgentRequest{Name: "joined"}, created))
	require.Equal(t, user.GetUserInfo().GetUserID(), created.GetAgent().GetOwnerUserId())
	denied := &pb.GetUserInfoResponse{}
	code, err := sendFreshRequest(master.router, signed.GetToken(), "/api/v2/user/get", &pb.GetUserInfoRequest{}, denied)
	require.NoError(t, err)
	require.NotEqual(t, 200, code)
	require.Nil(t, denied.GetUserInfo())
	out := httptest.NewRecorder()
	master.router.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/api/v2/auth/logout", nil))
	require.Equal(t, http.StatusOK, out.Code)
	require.NotEmpty(t, out.Result().Cookies())
	require.Equal(t, -1, out.Result().Cookies()[0].MaxAge)
	for _, path := range []string{"/api/v1/auth/login", "/api/v1/auth/register", "/api/v1/user/get", "/api/v1/user/sign-token"} {
		out := httptest.NewRecorder()
		master.router.ServeHTTP(out, httptest.NewRequest(http.MethodPost, path, nil))
		require.Equal(t, http.StatusNotFound, out.Code, path)
	}
}

func TestBaseManagementV2PlatformUsesOwnedResources(t *testing.T) {
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "master.db"))
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{
		Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("admin@example.com"),
	}, &pb.RegisterResponse{}))
	login := &pb.LoginResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/login", &pb.LoginRequest{Username: proto.String("admin"), Password: proto.String("password")}, login))
	db := master.dbManager.GetDefaultDB()
	owner := &models.UserEntity{}
	require.NoError(t, db.Model(&models.User{}).Where("user_name = ?", "admin").First(owner).Error)
	for i, scope := range [][2]int{{owner.TenantID, owner.UserID}, {owner.TenantID, 99}, {99, owner.UserID}} {
		id := []string{"owned", "other-user", "other-tenant"}[i]
		require.NoError(t, db.Create(&models.Agent{AgentID: id, Name: id, Secret: "secret", TenantID: scope[0], OwnerUserID: scope[1]}).Error)
		require.NoError(t, db.Create(&models.FRPClient{FRPClientID: id, Name: id, TenantID: scope[0], OwnerUserID: scope[1], AgentID: proto.String(id)}).Error)
		require.NoError(t, db.Create(&models.FRPServer{FRPServerID: id, Name: id, TenantID: scope[0], OwnerUserID: scope[1]}).Error)
	}
	require.NoError(t, db.Migrator().DropTable("clients", "servers"))
	cfg := master.instance.GetConfig()
	cfg.Agent.APIURL, cfg.Agent.RPCURL = "https://agent-master", "wss://agent-master"
	master.instance.SetConfig(cfg)
	request := httptest.NewRequest(http.MethodGet, "/api/v2/platform/baseinfo", nil)
	request.Header.Set(defs.AuthorizationKey, login.GetToken())
	out := httptest.NewRecorder()
	master.router.ServeHTTP(out, request)
	require.Equal(t, http.StatusOK, out.Code)
	var response struct {
		Code int            `json:"code"`
		Body map[string]any `json:"body"`
	}
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &response))
	require.Equal(t, 200, response.Code)
	for _, field := range []string{"total_agent_count", "total_frp_client_count", "total_frp_server_count", "bound_frp_client_count"} {
		require.EqualValues(t, 1, response.Body[field], field)
	}
	var counts pb.GetPlatformInfoResponse
	raw, err := json.Marshal(response.Body)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &counts))
	require.Zero(t, counts.GetBoundFrpServerCount())
	require.Equal(t, cfg.Agent.APIURL, response.Body["agent_api_url"])
	require.Equal(t, cfg.Agent.RPCURL, response.Body["agent_rpc_url"])
	require.NotContains(t, response.Body, "total_client_count")
	require.NotContains(t, response.Body, "client_api_url")
}

func TestDatabaseLogsOmitCredentials(t *testing.T) {
	output, err := os.CreateTemp(t.TempDir(), "db-log")
	require.NoError(t, err)
	previous := os.Stdout
	os.Stdout = output
	defer func() { os.Stdout = previous; output.Close() }()
	previousLogger := gormlogger.Default
	gormlogger.Default = gormlogger.New(log.New(output, "", 0), gormlogger.Config{LogLevel: gormlogger.Warn})
	defer func() { gormlogger.Default = previousLogger }()
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "master.db"))
	const secret = "database-test-credential-must-not-appear"
	db := master.dbManager.GetDefaultDB().Debug()
	require.NoError(t, db.Create(&models.Agent{AgentID: "log-check", Secret: secret}).Error)
	_, err = output.Seek(0, 0)
	require.NoError(t, err)
	data, err := io.ReadAll(output)
	require.NoError(t, err)
	require.Contains(t, string(data), "INSERT INTO")
	require.NotContains(t, string(data), secret)
}

func TestPlatformOverviewTrafficHTTP(t *testing.T) {
	// 1. 注册并登录，写入自己和其他账户的统计数据。
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "master.db"))
	token, owner := loginOverviewTestUser(t, master)
	db := master.dbManager.GetLogDB()
	for _, row := range []models.FRPTraffic{
		{FRPServerID: "owned", ProcessID: "process", TenantID: owner.TenantID, OwnerUserID: owner.UserID, ProxyName: "web", ProxyType: "http", Day: "2026-11-24", TrafficIn: 12},
		{FRPServerID: "foreign", ProcessID: "process", TenantID: owner.TenantID, OwnerUserID: owner.UserID + 1, ProxyName: "web", ProxyType: "http", Day: "2026-11-24", TrafficIn: 99},
	} {
		require.NoError(t, db.Create(&row).Error)
	}

	// 2. 验证日期参数、标准状态和账户隔离。
	const route = "/api/v2/platform/overview/traffic"
	const path = route + "?startDay=2026-11-18&endDay=2026-11-24"
	require.Equal(t, http.StatusUnauthorized, overviewGET(master.router, "", path).Code)
	require.NotEqual(t, http.StatusOK, overviewGET(master.router, token, route).Code)
	out := overviewGET(master.router, token, path)
	require.Equal(t, http.StatusOK, out.Code)
	var result pb.GetOverviewTrafficResponse
	require.NoError(t, proto.Unmarshal(out.Body.Bytes(), &result))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, result.GetStatus().GetCode())
	require.Equal(t, "2026-11-18", result.StartDay)
	require.Equal(t, "2026-11-24", result.EndDay)
	require.Len(t, result.Buckets, 1)
	require.EqualValues(t, 12, result.Buckets[0].TrafficIn)
}

func TestPlatformOverviewHTTP(t *testing.T) {
	// 1. 准备当前管理员和其他账户的资源，签发受限令牌。
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "master.db"))
	token, owner := loginOverviewTestUser(t, master)
	db := master.dbManager.GetDefaultDB()
	for _, row := range []models.Agent{
		{AgentID: "owned", OwnerUserID: owner.UserID, TenantID: owner.TenantID, Secret: "private-agent-secret"},
		{AgentID: "foreign", OwnerUserID: owner.UserID + 1, TenantID: owner.TenantID},
	} {
		require.NoError(t, db.Omit("LastSeenAt").Create(&row).Error)
	}
	signed := &pb.SignTokenResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/user/sign-token", &pb.SignTokenRequest{
		ExpiresIn: proto.Int64(3600), Permissions: []*pb.APIPermission{{Method: proto.String("GET"), Path: proto.String("^/api/v2/platform/baseinfo$")}},
	}, signed))
	require.NotEmpty(t, signed.GetToken())

	// 2. 验证未登录、权限不足、管理员归属和最小投影。
	const path = "/api/v2/platform/overview"
	require.Equal(t, http.StatusUnauthorized, overviewGET(master.router, "", path).Code)
	require.NotEqual(t, http.StatusOK, overviewGET(master.router, signed.GetToken(), path).Code)
	out := overviewGET(master.router, token, path)
	require.Equal(t, http.StatusOK, out.Code)
	var result pb.GetPlatformOverviewResponse
	require.NoError(t, proto.Unmarshal(out.Body.Bytes(), &result))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, result.GetStatus().GetCode())
	require.Greater(t, result.CapturedAtMs, time.Now().Add(-time.Minute).UnixMilli())
	require.Len(t, result.Agents, 1)
	require.Equal(t, "owned", result.Agents[0].AgentId)
	require.NotContains(t, out.Body.String(), "private-agent-secret")
}

func loginOverviewTestUser(t *testing.T, master *freshInstallMaster) (string, *models.UserEntity) {
	t.Helper()
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{
		Username: proto.String("overview"), Password: proto.String("password"), Email: proto.String("overview@example.com"),
	}, &pb.RegisterResponse{}))
	login := &pb.LoginResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/login", &pb.LoginRequest{
		Username: proto.String("overview"), Password: proto.String("password"),
	}, login))
	require.NotEmpty(t, login.GetToken())
	owner := &models.UserEntity{}
	require.NoError(t, master.dbManager.GetDefaultDB().Model(&models.User{}).Where("user_name = ?", "overview").First(owner).Error)
	return login.GetToken(), owner
}

func overviewGET(router http.Handler, token, path string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Header.Set("Content-Type", "application/x-protobuf")
	if token != "" {
		request.Header.Set(defs.AuthorizationKey, "Bearer "+token)
	}
	out := httptest.NewRecorder()
	router.ServeHTTP(out, request)
	return out
}
