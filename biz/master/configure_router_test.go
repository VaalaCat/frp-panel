package master

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/cache/apitoken"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

func TestAgentRoutesPersistStartStop(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	created := agentRequest(t, router, token, "/create", `{"name":"home"}`)["body"].(map[string]any)
	info := created["agent"].(map[string]any)
	id := info["agent_id"].(string)
	require.EqualValues(t, 1, info["version"])
	require.EqualValues(t, 1, info["desired_state"])
	for n, path := range []string{"/stop", "/start", "/stop"} {
		result := agentRequest(t, router, token, path, fmt.Sprintf(`{"agent_id":%q,"expected_version":%d}`, id, n+1))
		require.EqualValues(t, 200, result["code"], result)
		info = result["body"].(map[string]any)["agent"].(map[string]any)
		require.EqualValues(t, n+2, info["version"])
		desired := 2
		if path == "/start" {
			desired = 1
		}
		require.EqualValues(t, desired, info["desired_state"])
	}
	for _, request := range []struct{ path, payload string }{
		{"/start", fmt.Sprintf(`{"agent_id":%q,"expected_version":1}`, id)},
		{"/start", fmt.Sprintf(`{"agent_id":%q,"expected_version":0}`, id)},
		{"/stop", `{"agent_id":"missing","expected_version":1}`},
		{"/stop", `{}`},
	} {
		require.NotEqualValues(t, 200, agentRequest(t, router, token, request.path, request.payload)["code"])
	}
	got := agentRequest(t, router, token, "/get", fmt.Sprintf(`{"agent_id":%q}`, id))["body"].(map[string]any)
	require.Equal(t, created["secret"], got["secret"])
	require.EqualValues(t, 4, got["agent"].(map[string]any)["version"])
	require.EqualValues(t, 2, got["agent"].(map[string]any)["desired_state"])
}

func TestAgentRoutesStartStopEnforceOwnership(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	for n, record := range []models.Agent{
		{AgentID: "foreign-owner", Name: "foreign", Secret: "s", TenantID: owner.TenantID, OwnerUserID: owner.UserID + 100},
		{AgentID: "foreign-tenant", Name: "foreign", Secret: "s", TenantID: owner.TenantID + 100, OwnerUserID: owner.UserID},
	} {
		require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&record).Error)
		for _, path := range []string{"/start", "/stop"} {
			payload, err := json.Marshal(map[string]any{"agent_id": record.AgentID, "expected_version": 1})
			require.NoError(t, err)
			require.NotEqualValues(t, 200, agentRequest(t, router, token, path, string(payload))["code"], "case %d", n)
		}
	}
}

func TestAgentRoutesCreateAndRead(t *testing.T) {
	appInstance, owner := newConfiguredTunnelDialTestApp(t)
	appInstance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(appInstance, router)
	token := conf.GetJWTWithAllPermission(appInstance.GetConfig(), owner.UserID)

	create := agentRequest(t, router, token, "/create", `{"name":"home"}`)
	require.EqualValues(t, 200, create["code"])
	body := create["body"].(map[string]any)
	info := body["agent"].(map[string]any)
	id := info["agent_id"].(string)
	_, err := uuid.Parse(id)
	require.NoError(t, err)
	require.Equal(t, "home", info["name"])
	require.EqualValues(t, owner.TenantID, info["tenant_id"])
	require.EqualValues(t, owner.UserID, info["owner_user_id"])
	secret := body["secret"].(string)
	require.Regexp(t, `^[0-9a-f]{64}$`, secret)
	decoded, err := hex.DecodeString(secret)
	require.NoError(t, err)
	require.Len(t, decoded, 32)

	// 保留完整凭据，所有者可以再次复制。
	var storedSecret string
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Table("agents").
		Where("agent_id = ?", id).Pluck("secret", &storedSecret).Error)
	require.Equal(t, secret, storedSecret)

	for i := 0; i < 3; i++ {
		result := agentRequest(t, router, token, "/get", `{"agent_id":"`+id+`"}`)
		require.EqualValues(t, 200, result["code"])
		detail := result["body"].(map[string]any)
		require.Equal(t, secret, detail["secret"])
		require.Equal(t, id, detail["agent"].(map[string]any)["agent_id"])
	}
	listed := agentRequest(t, router, token, "/list", `{}`)
	require.EqualValues(t, 200, listed["code"])
	raw, err := json.Marshal(listed)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "secret")
	require.NotContains(t, string(raw), secret)
	require.Contains(t, string(raw), id)
}

func TestAgentRoutesRejectInvalidRequests(t *testing.T) {
	appInstance, owner := newConfiguredTunnelDialTestApp(t)
	appInstance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(appInstance, router)
	token := conf.GetJWTWithAllPermission(appInstance.GetConfig(), owner.UserID)

	for _, tc := range []struct{ name, path, payload, token string }{
		{"empty name", "/create", `{}`, token},
		{"blank name", "/create", `{"name":"  "}`, token},
		{"long name", "/create", `{"name":"` + strings.Repeat("x", 256) + `"}`, token},
		{"forged owner", "/create", `{"name":"home","owner_user_id":999}`, token},
		{"missing identity", "/get", `{}`, token},
		{"missing agent", "/get", `{"agent_id":"missing"}`, token},
		{"negative page", "/list", `{"page":-1}`, token},
		{"negative size", "/list", `{"page_size":-1}`, token},
		{"oversized page", "/list", `{"page_size":101}`, token},
		{"unauthenticated", "/create", `{"name":"home"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := agentRequest(t, router, tc.token, tc.path, tc.payload)
			require.NotEqualValues(t, 200, result["code"])
		})
	}
	var count int64
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Table("agents").Count(&count).Error)
	require.Zero(t, count)
}

func TestAgentRoutesEnforceOwnershipAndPermissions(t *testing.T) {
	appInstance, owner := newConfiguredTunnelDialTestApp(t)
	appInstance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(appInstance, router)
	token := conf.GetJWTWithAllPermission(appInstance.GetConfig(), owner.UserID)
	created := agentRequest(t, router, token, "/create", `{"name":"home"}`)
	id := created["body"].(map[string]any)["agent"].(map[string]any)["agent_id"].(string)
	for _, tc := range []struct {
		name        string
		uid, tenant int
	}{
		{"other user", 202, owner.TenantID},
		{"other tenant", owner.UserID, owner.TenantID + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := appInstance.GetDBManager().GetDefaultDB()
			if tc.uid != owner.UserID {
				require.NoError(t, db.Create(&models.User{UserEntity: &models.UserEntity{
					UserID: tc.uid, TenantID: tc.tenant, UserName: "other", Email: "other@example.com", Status: models.STATUS_NORMAL,
				}}).Error)
			} else {
				require.NoError(t, db.Model(&models.User{}).Where("user_id = ?", tc.uid).Update("tenant_id", tc.tenant).Error)
			}
			otherToken := conf.GetJWTWithAllPermission(appInstance.GetConfig(), tc.uid)
			denied := agentRequest(t, router, otherToken, "/get", `{"agent_id":"`+id+`"}`)
			missing := agentRequest(t, router, otherToken, "/get", `{"agent_id":"missing"}`)
			require.Equal(t, missing, denied)
			raw, err := json.Marshal(denied)
			require.NoError(t, err)
			require.NotContains(t, string(raw), created["body"].(map[string]any)["secret"])
			listed := agentRequest(t, router, otherToken, "/list", `{}`)
			require.EqualValues(t, 200, listed["code"])
			listBody := listed["body"].(map[string]any)
			require.Empty(t, listBody["agents"])
		})
	}
	limitedToken, err := conf.GetJWTWithPayload(appInstance.GetConfig(), owner.UserID, map[string]interface{}{
		defs.TokenPayloadKey_Permissions: []defs.APIPermission{{Method: "POST", Path: "^/api/v1/client/get$"}},
	})
	require.NoError(t, err)
	result := agentRequest(t, router, limitedToken, "/create", `{"name":"denied"}`)
	require.NotEqualValues(t, 200, result["code"])
}

func TestAPITokenAuthenticationAndPermissions(t *testing.T) {
	// 1. 预置只允许加入的 API Token，装配正式路由。
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	db := instance.GetDBManager().GetDefaultDB()
	permissions := []defs.APIPermission{{
		Method: http.MethodPost,
		Path:   "^/api/v2/agent/create$",
	}}
	expiresAt := time.Now().Add(-time.Minute)
	for _, input := range []struct {
		token     string
		tenantID  int
		expiresAt *time.Time
	}{
		{"frpp_live", owner.TenantID, nil},
		{"frpp_expired", owner.TenantID, &expiresAt},
		{"frpp_wrong_tenant", owner.TenantID + 1, nil},
	} {
		require.NoError(t, db.Create(&models.APIToken{
			ID:          uuid.NewString(),
			TokenHash:   apitoken.HashAPIToken(input.token),
			Permissions: permissions,
			OwnerUserID: owner.UserID,
			TenantID:    input.tenantID,
			ExpiresAt:   input.expiresAt,
		}).Error)
	}
	router := gin.New()
	ConfigureRouter(instance, router)
	shortJWT, err := conf.GetJWTWithPayload(instance.GetConfig(), owner.UserID, map[string]any{
		defs.TokenPayloadKey_Permissions: permissions,
	})
	require.NoError(t, err)

	// 2. 经三处来源提交 API Token，验证授权和旧 JWT 路径。
	for _, tc := range []struct {
		name, path, header, query, cookie string
		success                           bool
	}{
		{"short JWT", "/create", "Bearer " + shortJWT, "", "", true},
		{"raw header", "/create", "frpp_live", "", "", true},
		{"bearer header", "/create", "Bearer frpp_live", "", "", true},
		{"cookie", "/create", "", "", "frpp_live", true},
		{"query", "/create", "", "frpp_live", "", true},
		{"wrong path", "/list", "frpp_live", "", "", false},
		{"invalid query stops fallback", "/create", "Bearer " + shortJWT, "frpp_unknown", "", false},
		{"expired", "/create", "frpp_expired", "", "", false},
		{"wrong tenant", "/create", "frpp_wrong_tenant", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v2/agent"+tc.path, strings.NewReader(`{"name":"sidecar"}`))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set(defs.AuthorizationKey, tc.header)
			if tc.query != "" {
				request.URL.RawQuery = defs.TokenKey + "=" + tc.query
			}
			if tc.cookie != "" {
				request.AddCookie(&http.Cookie{Name: instance.GetConfig().App.CookieName, Value: tc.cookie})
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			var result map[string]any
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
			require.Equal(t, tc.success, result["code"] == float64(200), result)
			if tc.name != "short JWT" {
				require.Empty(t, response.Header().Get(defs.SetAuthorizationKey))
				require.Empty(t, response.Result().Cookies())
			}
		})
	}

	// 3. 令牌表不可用时，新的缓存不能放行请求。
	require.NoError(t, db.Migrator().DropTable(&models.APIToken{}))
	coldRouter := gin.New()
	ConfigureRouter(instance, coldRouter)
	require.NotEqualValues(t, 200, agentRequest(t, coldRouter, "frpp_live", "/create", `{"name":"sidecar"}`)["code"])
	var count int64
	require.NoError(t, db.Model(&models.Agent{}).Count(&count).Error)
	require.EqualValues(t, 5, count)
}

func TestAPITokenManagement(t *testing.T) {
	// 1. 两个账户使用同一 Master，先后创建永久和定期令牌。
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	db := instance.GetDBManager().GetDefaultDB()
	other := &models.UserEntity{
		UserName: "other",
		Email:    "other@example.com",
		TenantID: owner.TenantID,
	}
	require.NoError(t, dao.NewMutation(app.NewContext(context.Background(), instance)).CreateUser(other))
	ownerJWT := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	otherJWT := conf.GetJWTWithAllPermission(instance.GetConfig(), other.UserID)
	router := gin.New()
	ConfigureRouter(instance, router)
	request := func(router http.Handler, token, path, payload string) map[string]any {
		req := httptest.NewRequest(http.MethodPost, "/api/v2/user/api-token/"+path, strings.NewReader(payload))
		req.Header.Set(defs.AuthorizationKey, token)
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		var result map[string]any
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &result))
		return result
	}
	permanent := request(router, ownerJWT, "create", `{"name":" permanent "}`)
	require.EqualValues(t, 200, permanent["code"], permanent)
	permanentToken := permanent["body"].(map[string]any)["token"].(string)
	require.Regexp(t, `^frpp_[A-Za-z0-9_-]{43}$`, permanentToken)
	expiration := time.Now().Add(time.Hour).UnixMilli()
	limited := request(router, ownerJWT, "create", fmt.Sprintf(`{"name":"limited","expires_at_ms":%d}`, expiration))
	require.EqualValues(t, 200, limited["code"], limited)
	limitedToken := limited["body"].(map[string]any)["token"].(string)
	require.NotEqual(t, permanentToken, limitedToken)
	require.NotEqualValues(t, 200, request(router, ownerJWT, "create", `{"name":"  "}`)["code"])
	require.NotEqualValues(t, 200, request(router, ownerJWT, "create", `{"name":"past","expires_at_ms":0}`)["code"])

	// 2. 账号只能列出自己的令牌；加入令牌不能管理令牌。
	listed := request(router, ownerJWT, "list", `{}`)
	require.EqualValues(t, 200, listed["code"])
	tokens := listed["body"].(map[string]any)["tokens"].([]any)
	require.Len(t, tokens, 2)
	limitedInfo := tokens[0].(map[string]any)
	permanentInfo := tokens[1].(map[string]any)
	require.Equal(t, "limited", limitedInfo["name"])
	require.EqualValues(t, expiration, limitedInfo["expires_at_ms"])
	require.Equal(t, "permanent", permanentInfo["name"])
	require.NotContains(t, permanentInfo, "expires_at_ms")
	require.NotContains(t, permanentInfo, "last_used_at_ms")
	require.Positive(t, permanentInfo["created_at_ms"].(float64))
	require.Equal(t, []any{map[string]any{"method": "POST", "path": "^/api/v2/agent/create$"}}, permanentInfo["permissions"])
	raw, err := json.Marshal(listed)
	require.NoError(t, err)
	require.NotContains(t, string(raw), permanentToken)
	require.NotContains(t, string(raw), apitoken.HashAPIToken(permanentToken))
	otherList := request(router, otherJWT, "list", `{}`)
	require.EqualValues(t, 200, otherList["code"])
	require.Empty(t, otherList["body"].(map[string]any)["tokens"])
	payload := fmt.Sprintf(`{"id":%q}`, permanentInfo["id"])
	require.Equal(t, request(router, otherJWT, "revoke", `{"id":"missing"}`), request(router, otherJWT, "revoke", payload))
	for _, path := range []string{"create", "list", "revoke"} {
		require.NotEqualValues(t, 200, request(router, permanentToken, path, payload)["code"])
	}

	// 3. 预热令牌后撤销，现有和重启后的 Master 都拒绝该令牌。
	join := func(router http.Handler, token string) any {
		return agentRequest(t, router, token, "/create", `{"name":"sidecar"}`)["code"]
	}
	require.EqualValues(t, 200, join(router, permanentToken))
	require.EqualValues(t, 200, request(router, ownerJWT, "revoke", payload)["code"])
	require.NotEqualValues(t, 200, join(router, permanentToken))
	require.EqualValues(t, 200, join(router, limitedToken))
	restarted := gin.New()
	ConfigureRouter(instance, restarted)
	require.NotEqualValues(t, 200, join(restarted, permanentToken))
	listed = request(restarted, ownerJWT, "list", `{}`)
	permanentInfo = listed["body"].(map[string]any)["tokens"].([]any)[1].(map[string]any)
	require.Positive(t, permanentInfo["last_used_at_ms"].(float64))
	require.Positive(t, permanentInfo["revoked_at_ms"].(float64))
	var stored models.APIToken
	require.NoError(t, db.Take(&stored, "id = ?", permanentInfo["id"]).Error)
	require.Equal(t, apitoken.HashAPIToken(permanentToken), stored.TokenHash)
}

func TestAgentRoutesReuseByName(t *testing.T) {
	// 1. 创建两个账户，用受限 JWT 发起按名称加入。
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	db := instance.GetDBManager().GetDefaultDB()
	other := &models.UserEntity{
		UserName: "other",
		Email:    "other@example.com",
		TenantID: owner.TenantID,
	}
	require.NoError(t, dao.NewMutation(app.NewContext(context.Background(), instance)).CreateUser(other))
	router := gin.New()
	ConfigureRouter(instance, router)
	ownerToken, err := conf.GetJWTWithPayload(instance.GetConfig(), owner.UserID, map[string]any{
		defs.TokenPayloadKey_Permissions: []defs.APIPermission{{
			Method: http.MethodPost,
			Path:   "^/api/v2/agent/create$",
		}},
	})
	require.NoError(t, err)
	otherToken := conf.GetJWTWithAllPermission(instance.GetConfig(), other.UserID)
	create := func(token, payload string) map[string]any {
		result := agentRequest(t, router, token, "/create", payload)
		require.EqualValues(t, 200, result["code"], result)
		return result["body"].(map[string]any)
	}
	first := create(ownerToken, `{"name":"sidecar","ephemeral":true,"reuse_by_name":true}`)
	firstInfo := first["agent"].(map[string]any)
	firstID := firstInfo["agent_id"]
	foreign := create(otherToken, `{"name":"sidecar","reuse_by_name":true}`)
	require.NotEqual(t, firstID, foreign["agent"].(map[string]any)["agent_id"])

	// 2. 隐藏的同名节点仍复用，原凭据、版本和临时标记不变。
	require.NoError(t, db.Model(&models.Agent{}).Where("agent_id = ?", firstID).
		Update("created_at", time.Now().Add(-time.Hour)).Error)
	ownerSession := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	listed := agentRequest(t, router, ownerSession, "/list", `{}`)
	require.Empty(t, listed["body"].(map[string]any)["agents"])
	reused := create(ownerToken, `{"name":" sidecar ","reuse_by_name":true}`)
	reusedInfo := reused["agent"].(map[string]any)
	require.Equal(t, firstID, reusedInfo["agent_id"])
	require.Equal(t, first["secret"], reused["secret"])
	require.Equal(t, firstInfo["version"], reusedInfo["version"])
	require.Equal(t, true, reusedInfo["ephemeral"])

	// 3. 未置位仍新建；有两条同名记录时报冲突。
	second := create(ownerToken, `{"name":"sidecar"}`)
	require.NotEqual(t, firstID, second["agent"].(map[string]any)["agent_id"])
	conflict := agentRequest(t, router, ownerToken, "/create", `{"name":"sidecar","reuse_by_name":true}`)
	conflictStatus := conflict["body"].(map[string]any)["status"].(map[string]any)
	require.EqualValues(t, pb.RespCode_RESP_CODE_CONFLICT, conflictStatus["code"])
	require.Equal(t, "名字不唯一", conflictStatus["message"])
}

func TestAgentRoutesProtobuf(t *testing.T) {
	appInstance, owner := newConfiguredTunnelDialTestApp(t)
	appInstance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(appInstance, router)
	for _, name := range []string{"home", "测试设备", strings.Repeat("a", 255)} {
		raw, err := proto.Marshal(&pb.CreateAgentRequest{Name: name})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/v2/agent/create", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/x-protobuf")
		req.Header.Set(defs.AuthorizationKey, "Bearer "+conf.GetJWTWithAllPermission(appInstance.GetConfig(), owner.UserID))
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		require.Equal(t, http.StatusOK, resp.Code)
		created := &pb.CreateAgentResponse{}
		require.NoError(t, proto.Unmarshal(resp.Body.Bytes(), created))
		require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, created.GetStatus().GetCode())
		require.Equal(t, name, created.GetAgent().GetName())
		require.NotEmpty(t, created.GetSecret())
	}
}

func agentRequest(t *testing.T, router http.Handler, token, path, payload string) map[string]any {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/v2/agent"+path, strings.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set(defs.AuthorizationKey, "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var result map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &result))
	return result
}

func TestAgentRoutesConnectionState(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	sessions := rpc.NewControlConnections()
	instance.SetControlConnections(sessions)
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	created := agentRequest(t, router, token, "/create", `{"name":"home"}`)
	id := created["body"].(map[string]any)["agent"].(map[string]any)["agent_id"].(string)
	for _, tc := range []struct {
		name, session string
		online        bool
	}{
		{"offline", "", false}, {"connected", "first", true}, {"replaced", "second", true}, {"disconnected", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.online {
				connector := defs.NewConnector(id, tc.session, nil)
				connector.UpdateLastSeenAt(time.UnixMilli(1234))
				sessions.Publish(connector)
			} else {
				sessions.RemoveIfCurrent(id, sessions.Get(id))
			}
			detail := agentRequest(t, router, token, "/get", `{"agent_id":"`+id+`"}`)
			listed := agentRequest(t, router, token, "/list", `{}`)
			for _, info := range []any{detail["body"].(map[string]any)["agent"], listed["body"].(map[string]any)["agents"].([]any)[0]} {
				raw, err := json.Marshal(info)
				require.NoError(t, err)
				var decoded pb.AgentInfo
				require.NoError(t, json.Unmarshal(raw, &decoded))
				require.NotNil(t, decoded.Connection, "connection state must be present")
				require.Equal(t, tc.online, decoded.Connection.GetOnline())
				require.Equal(t, tc.session, decoded.Connection.GetSessionId())
				if tc.online {
					require.EqualValues(t, 1234, decoded.Connection.GetLastSeenAtMs())
				}
			}
		})
	}
}

func TestAgentCertificateUsesDeviceCredentialsWithoutJWT(t *testing.T) {
	instance, _ := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.Create(&models.Agent{AgentID: "cert-agent", Name: "home", Secret: "device-secret"}).Error)
	require.NoError(t, db.Create(&models.Cert{Name: "default", CertFile: []byte("public-certificate"), KeyFile: []byte("private-key-must-stay-on-master")}).Error)
	router := gin.New()
	ConfigureRouter(instance, router)
	for _, tc := range []struct {
		id, secret string
		success    bool
	}{
		{"cert-agent", "device-secret", true}, {"cert-agent", "wrong", false}, {"missing", "device-secret", false}, {"", "", false},
	} {
		data, err := proto.Marshal(&pb.GetAgentCertRequest{AgentId: tc.id, Secret: tc.secret})
		require.NoError(t, err)
		request := httptest.NewRequest(http.MethodPost, "/api/v2/agent/cert", bytes.NewReader(data))
		request.Header.Set("Content-Type", "application/x-protobuf")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		require.NotContains(t, recorder.Body.String(), "private-key-must-stay-on-master")
		if tc.success {
			response := &pb.GetAgentCertResponse{}
			require.NoError(t, proto.Unmarshal(recorder.Body.Bytes(), response))
			require.Equal(t, []byte("public-certificate"), response.GetCert())
			require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
		} else {
			require.NotContains(t, recorder.Body.String(), "public-certificate")
		}
	}
}

func TestConfiguredTunnelDialRoutesUseAgentAndDisableLegacy(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	require.NoError(t, instance.GetDBManager().GetDefaultDB().AutoMigrate(&models.Agent{}))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-agent", Secret: "secret", OwnerUserID: owner.UserID, TenantID: owner.TenantID}).Error)
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	for _, tt := range []struct {
		path, body string
		code       int
	}{
		{"/api/v2/agent/owned-agent/tunnel/dial?host=&port=22", "invalid tunnel target", 400},
		{"/api/v2/agent/owned-agent/tunnel/dial?host=127.0.0.1&port=22", "agent offline", 503},
		{"/api/v2/agent/missing/tunnel/dial?host=127.0.0.1&port=22", "forbidden", 403},
		{"/api/v1/tunnel/dial/owner%2Fname.c.node?host=&port=22", "404 page not found", 404},
		{"/api/v1/tunnel/dial/ordinary.c.node?host=&port=22", "404 page not found", 404},
		{"/api/v1/tunnel/dial/?host=&port=22", "404 page not found", 404},
	} {
		request := httptest.NewRequest(http.MethodGet, tt.path, nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, tt.code, response.Code, tt.path)
		require.Contains(t, response.Body.String(), tt.body)
	}
}

func newConfiguredTunnelDialTestApp(t *testing.T) (app.Application, *models.UserEntity) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&models.User{}))

	dbManager := models.NewDBManager(defs.DBTypeSQLite3)
	dbManager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	appInstance := app.NewApp()
	appInstance.SetConfig(conf.NewConfig())
	appInstance.SetDBManager(dbManager)

	owner := &models.UserEntity{
		UserID:   101,
		UserName: "owner/name",
		Email:    "owner@example.com",
		Status:   models.STATUS_NORMAL,
		Role:     defs.UserRole_Normal,
		TenantID: 7,
	}
	require.NoError(t, dao.NewMutation(app.NewContext(context.Background(), appInstance)).CreateUser(owner))
	return appInstance, owner
}

func frpClientRequest(t *testing.T, router http.Handler, token, path, payload string) map[string]any {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/v2/frp/client"+path, bytes.NewBufferString(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	var result map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	return result
}

func TestFRPClientRoutesPreserveRawConfigAndVersion(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	raw := base64.StdEncoding.EncodeToString([]byte("# comment\r\ninvalid config\x00"))
	result := frpClientRequest(t, router, token, "/create", `{"name":" first ","raw_config":"`+raw+`","config_mode":1,"config_format":2,"desired_state":1}`)
	require.EqualValues(t, 200, result["code"])
	client := result["body"].(map[string]any)["client"].(map[string]any)
	id := client["frp_client_id"].(string)
	require.Equal(t, "first", client["name"])
	require.Equal(t, raw, client["raw_config"])
	require.EqualValues(t, 1, client["version"])
	require.NotContains(t, client, "agent_id")
	validated := frpClientRequest(t, router, token, "/validate_raw_config", `{"raw_config":"`+raw+`"}`)
	require.EqualValues(t, 200, validated["code"])
	require.NotEmpty(t, validated["body"].(map[string]any)["result"].(map[string]any)["errors"])
	built := frpClientRequest(t, router, token, "/build_config", `{"frp_client_id":"`+id+`"}`)
	require.EqualValues(t, 200, built["code"])
	require.Equal(t, raw, built["body"].(map[string]any)["config"])
	require.EqualValues(t, 2, built["body"].(map[string]any)["config_format"])
	result = frpClientRequest(t, router, token, "/update", `{"frp_client_id":"`+id+`","expected_version":1,"raw_config":"","desired_state":2}`)
	require.EqualValues(t, 200, result["code"])
	client = result["body"].(map[string]any)["client"].(map[string]any)
	require.EqualValues(t, 2, client["version"])
	require.Equal(t, "first", client["name"])
	require.EqualValues(t, 2, client["config_format"])
	result = frpClientRequest(t, router, token, "/update", `{"frp_client_id":"`+id+`","expected_version":1,"name":"stale"}`)
	require.NotEqualValues(t, 200, result["code"])
	result = frpClientRequest(t, router, token, "/get", `{"frp_client_id":"`+id+`"}`)
	require.EqualValues(t, 200, result["code"])
	client = result["body"].(map[string]any)["client"].(map[string]any)
	require.Equal(t, "first", client["name"])
	require.EqualValues(t, 2, client["version"])
	require.Empty(t, client["raw_config"])
	result = frpClientRequest(t, router, token, "/list", `{}`)
	require.EqualValues(t, 1, result["body"].(map[string]any)["total"])
}

func TestFRPClientStructuredConfigRoutes(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	commonJSON := base64.StdEncoding.EncodeToString([]byte(`{}`))
	result := frpClientRequest(t, router, token, "/create", `{"name":"structured","config_mode":2,"common_config_json":"`+commonJSON+`","config_format":1,"desired_state":2}`)
	require.EqualValues(t, 200, result["code"])
	client := result["body"].(map[string]any)["client"].(map[string]any)
	id := client["frp_client_id"].(string)

	commonJSON = base64.StdEncoding.EncodeToString([]byte(`{"serverAddr":"frps.example.test"}`))
	result = frpClientRequest(t, router, token, "/common_config/update", `{"frp_client_id":"`+id+`","expected_version":1,"common_config_json":"`+commonJSON+`"}`)
	require.EqualValues(t, 200, result["code"])
	require.EqualValues(t, 2, result["body"].(map[string]any)["version"])

	proxyJSON := base64.StdEncoding.EncodeToString([]byte(`{"name":"proxy","type":"tcp","localPort":8080,"remotePort":18080}`))
	result = frpClientRequest(t, router, token, "/proxy/create", `{"frp_client_id":"`+id+`","expected_version":2,"typed_config_json":"`+proxyJSON+`"}`)
	require.EqualValues(t, 200, result["code"])
	require.EqualValues(t, 3, result["body"].(map[string]any)["version"])

	visitorJSON := base64.StdEncoding.EncodeToString([]byte(`{"name":"visitor","type":"stcp","serverName":"server","secretKey":"secret","bindPort":19000}`))
	result = frpClientRequest(t, router, token, "/visitor/create", `{"frp_client_id":"`+id+`","expected_version":3,"typed_config_json":"`+visitorJSON+`"}`)
	require.EqualValues(t, 200, result["code"])
	require.EqualValues(t, 4, result["body"].(map[string]any)["version"])
}

func TestFRPClientConfigConversionRoutes(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	raw := base64.StdEncoding.EncodeToString([]byte(`{"serverAddr":"frps.example.test"}`))
	result := frpClientRequest(t, router, token, "/create", `{"name":"convert","config_mode":1,"raw_config":"`+raw+`","config_format":1,"desired_state":2}`)
	require.EqualValues(t, 200, result["code"])
	id := result["body"].(map[string]any)["client"].(map[string]any)["frp_client_id"].(string)

	result = frpClientRequest(t, router, token, "/config_conversion/preview", `{"frp_client_id":"`+id+`","expected_version":1,"target_mode":2}`)
	require.EqualValues(t, 200, result["code"])
	require.Equal(t, true, result["body"].(map[string]any)["validation"].(map[string]any)["valid"])
	result = frpClientRequest(t, router, token, "/config_conversion/convert", `{"frp_client_id":"`+id+`","expected_version":1,"target_mode":2}`)
	require.EqualValues(t, 200, result["code"])
	require.EqualValues(t, 2, result["body"].(map[string]any)["version"])
}

func TestFRPClientRoutesRejectInvalidInput(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	for _, test := range []struct{ path, payload string }{
		{"/create", `{}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":99,"desired_state":1}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":1,"desired_state":0}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":1,"desired_state":1,"owner_user_id":999}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":1,"desired_state":1,"agent_id":""}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":1,"desired_state":1,"agent_id":"missing"}`},
		{"/list", `{"page":-1}`},
		{"/list", `{"page_size":101}`},
		{"/get", `{"frp_client_id":"missing"}`},
		{"/update", `{"frp_client_id":"missing","expected_version":1}`},
	} {
		result := frpClientRequest(t, router, token, test.path, test.payload)
		require.NotEqualValues(t, 200, result["code"], test.payload)
	}
}

func TestFRPClientRoutesBindingProtobufAndOwnership(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	createdAgent := agentRequest(t, router, token, "/create", `{"name":"device"}`)
	agentID := createdAgent["body"].(map[string]any)["agent"].(map[string]any)["agent_id"].(string)
	request := &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "二百五十五", AgentId: &agentID, RawConfig: []byte("not valid JSON\x00"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	data, err := proto.Marshal(request)
	require.NoError(t, err)
	httpReq := httptest.NewRequest(http.MethodPost, "/api/v2/frp/client/create", bytes.NewReader(data))
	httpReq.Header.Set("Content-Type", "application/x-protobuf")
	httpReq.Header.Set("Authorization", "Bearer "+token)
	writer := httptest.NewRecorder()
	router.ServeHTTP(writer, httpReq)
	require.Equal(t, http.StatusOK, writer.Code)
	response := &pb.CreateFRPClientResponse{}
	require.NoError(t, proto.Unmarshal(writer.Body.Bytes(), response))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
	require.Equal(t, agentID, response.GetClient().GetAgentId())
	require.Equal(t, request.RawConfig, response.GetClient().GetRawConfig())
	_, err = uuid.Parse(response.GetClient().GetFrpClientId())
	require.NoError(t, err)
	id := response.GetClient().GetFrpClientId()
	for _, payload := range []string{
		`{"frp_client_id":"` + id + `","expected_version":1}`,
		`{"frp_client_id":"` + id + `","expected_version":1,"name":" "}`,
		`{"frp_client_id":"` + id + `","expected_version":1,"config_format":0}`,
		`{"frp_client_id":"` + id + `","expected_version":1,"desired_state":99}`,
		`{"frp_client_id":"` + id + `","expected_version":1,"agent_id":"other"}`,
	} {
		require.NotEqualValues(t, 200, frpClientRequest(t, router, token, "/update", payload)["code"])
	}
	renamed := frpClientRequest(t, router, token, "/update", `{"frp_client_id":"`+id+`","expected_version":1,"name":"renamed"}`)
	require.EqualValues(t, 200, renamed["code"])
	detail := renamed["body"].(map[string]any)["client"].(map[string]any)
	require.Equal(t, base64.StdEncoding.EncodeToString(request.RawConfig), detail["raw_config"])
	require.Equal(t, agentID, detail["agent_id"])
	other := &models.User{UserEntity: &models.UserEntity{UserID: owner.UserID + 1, TenantID: owner.TenantID, UserName: "other", Email: "other@example.com", Status: models.STATUS_NORMAL}}
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.Create(other).Error)
	for _, foreign := range []struct{ uid, tenant int }{{other.UserID, owner.TenantID}, {owner.UserID, owner.TenantID + 1}} {
		require.NoError(t, db.Model(&models.User{}).Where("user_id = ?", foreign.uid).Update("tenant_id", foreign.tenant).Error)
		otherToken := conf.GetJWTWithAllPermission(instance.GetConfig(), foreign.uid)
		denied := frpClientRequest(t, router, otherToken, "/get", `{"frp_client_id":"`+id+`"}`)
		missing := frpClientRequest(t, router, otherToken, "/get", `{"frp_client_id":"missing"}`)
		require.Equal(t, missing, denied)
		require.NotEqualValues(t, 200, frpClientRequest(t, router, otherToken, "/update", `{"frp_client_id":"`+id+`","expected_version":2,"name":"forged"}`)["code"])
		require.NotEqualValues(t, 200, frpClientRequest(t, router, otherToken, "/delete", `{"frp_client_id":"`+id+`","expected_version":2}`)["code"])
		listed := frpClientRequest(t, router, otherToken, "/list", `{}`)
		require.Empty(t, listed["body"].(map[string]any)["clients"])
	}
	httpReq = httptest.NewRequest(http.MethodPost, "/api/v2/frp/client/list", bytes.NewBufferString(`{}`))
	httpReq.Header.Set("Content-Type", "application/json")
	writer = httptest.NewRecorder()
	router.ServeHTTP(writer, httpReq)
	require.NotEqual(t, http.StatusNotFound, writer.Code)
	require.NotContains(t, writer.Body.String(), id)
	require.Contains(t, writer.Body.String(), "invalid authorization")
}

func TestFRPClientRoutesUpdateAssignmentAndDelete(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	a := agentRequest(t, router, token, "/create", `{"name":"a"}`)["body"].(map[string]any)["agent"].(map[string]any)["agent_id"].(string)
	b := agentRequest(t, router, token, "/create", `{"name":"b"}`)["body"].(map[string]any)["agent"].(map[string]any)["agent_id"].(string)
	created := frpClientRequest(t, router, token, "/create", `{"name":"client","agent_id":"`+a+`","config_mode":1,"config_format":1,"desired_state":1}`)
	id := created["body"].(map[string]any)["client"].(map[string]any)["frp_client_id"].(string)

	unbound := frpClientRequest(t, router, token, "/update", `{"frp_client_id":"`+id+`","expected_version":1,"agent_id":""}`)
	require.EqualValues(t, 200, unbound["code"])
	require.NotContains(t, unbound["body"].(map[string]any)["client"].(map[string]any), "agent_id")
	reassigned := frpClientRequest(t, router, token, "/update", `{"frp_client_id":"`+id+`","expected_version":2,"agent_id":"`+b+`"}`)
	require.EqualValues(t, 200, reassigned["code"])
	require.EqualValues(t, 3, reassigned["body"].(map[string]any)["client"].(map[string]any)["version"])
	require.Equal(t, b, reassigned["body"].(map[string]any)["client"].(map[string]any)["agent_id"])
	require.NotEqualValues(t, 200, frpClientRequest(t, router, token, "/update", `{"frp_client_id":"`+id+`","expected_version":3,"agent_id":"missing"}`)["code"])
	detail := frpClientRequest(t, router, token, "/get", `{"frp_client_id":"`+id+`"}`)["body"].(map[string]any)["client"].(map[string]any)
	require.EqualValues(t, 3, detail["version"])
	require.Equal(t, b, detail["agent_id"])
	require.NotEqualValues(t, 200, frpClientRequest(t, router, token, "/delete", `{"frp_client_id":"`+id+`","expected_version":2}`)["code"])

	data, err := proto.Marshal(&pb.DeleteFRPClientRequest{FrpClientId: id, ExpectedVersion: 3})
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, "/api/v2/frp/client/delete", bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/x-protobuf")
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	deleted := &pb.DeleteFRPClientResponse{}
	require.NoError(t, proto.Unmarshal(response.Body.Bytes(), deleted))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, deleted.GetStatus().GetCode())
	require.NotEqualValues(t, 200, frpClientRequest(t, router, token, "/get", `{"frp_client_id":"`+id+`"}`)["code"])
	require.Empty(t, frpClientRequest(t, router, token, "/list", `{}`)["body"].(map[string]any)["clients"])
}

func TestFRPClientRuntimeRouteUnknownAndOwnership(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, dao.NewMutation(app.NewContext(t.Context(), instance)).CreateAgent(owner, &models.Agent{AgentID: "agent", Name: "runtime-agent", Secret: "secret"}))
	for _, record := range []models.FRPClient{
		{FRPClientID: "unbound", TenantID: owner.TenantID, OwnerUserID: owner.UserID, Version: 4},
		{FRPClientID: "bound", AgentID: lo.ToPtr("agent"), TenantID: owner.TenantID, OwnerUserID: owner.UserID, Version: 6},
		{FRPClientID: "foreign", TenantID: owner.TenantID, OwnerUserID: owner.UserID + 1, Version: 1},
		{FRPClientID: "foreign-tenant", TenantID: owner.TenantID + 1, OwnerUserID: owner.UserID, Version: 1},
	} {
		require.NoError(t, db.Create(&record).Error)
	}
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	for _, id := range []string{"unbound", "bound"} {
		response := frpClientRequest(t, router, token, "/runtime", `{"frp_client_id":"`+id+`"}`)
		require.EqualValues(t, 200, response["code"])
		body := response["body"].(map[string]any)
		require.Nil(t, body["runtime"])
		if value, ok := body["freshness"]; ok {
			require.Zero(t, value)
		}
		if id == "unbound" {
			require.EqualValues(t, 4, body["target_version"])
		} else {
			require.EqualValues(t, 6, body["target_version"])
		}
	}
	for _, id := range []string{"foreign", "foreign-tenant", "missing", ""} {
		require.NotEqualValues(t, 200, frpClientRequest(t, router, token, "/runtime", `{"frp_client_id":"`+id+`"}`)["code"])
	}
}

type runtimeQueryCache struct {
	app.FRPClientRuntimeCache
	record *defs.FRPClientRuntimeRecord
	onGet  func()
}

func (c *runtimeQueryCache) Get(string, string) *defs.FRPClientRuntimeRecord {
	if c.onGet != nil {
		c.onGet()
	}
	return c.record
}

func TestFRPClientRuntimeRouteFreshnessBoundaryAndSession(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	require.NoError(t, dao.NewMutation(app.NewContext(t.Context(), instance)).CreateAgent(owner, &models.Agent{AgentID: "agent", Name: "runtime-agent", Secret: "secret"}))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.FRPClient{FRPClientID: "one", AgentID: lo.ToPtr("agent"), TenantID: owner.TenantID, OwnerUserID: owner.UserID, Version: 2}).Error)
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("agent", "current", nil))
	instance.SetControlConnections(connections)
	cache := &runtimeQueryCache{}
	instance.SetFRPClientRuntimeCache(cache)
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	for _, test := range []struct {
		name, session string
		age           time.Duration
		freshness     pb.FRPRuntimeFreshness
	}{
		{"before expiry", "current", 89 * time.Second, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH},
		{"at expiry", "current", 90 * time.Second, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE},
		{"after expiry", "current", 91 * time.Second, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE},
		{"previous session", "old", 0, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE},
	} {
		t.Run(test.name, func(t *testing.T) {
			cache.record = &defs.FRPClientRuntimeRecord{SessionID: test.session, ReceivedAt: time.Now().Add(-test.age), Runtime: &pb.FRPClientRuntimeInfo{FrpClientId: "one", AttemptedVersion: 1, AppliedVersion: 1, Running: true}}
			response := frpClientRequest(t, router, token, "/runtime", `{"frp_client_id":"one"}`)
			require.EqualValues(t, 200, response["code"])
			body := response["body"].(map[string]any)
			require.EqualValues(t, test.freshness, body["freshness"])
			require.EqualValues(t, 2, body["target_version"])
			require.Equal(t, true, body["runtime"].(map[string]any)["running"])
			require.EqualValues(t, cache.record.ReceivedAt.UnixMilli(), body["received_at_ms"])
		})
	}
}

func TestFRPClientRuntimeRouteRechecksSessionAfterCacheRead(t *testing.T) {
	for _, mode := range []string{"reconnect", "offline"} {
		t.Run(mode, func(t *testing.T) {
			instance, owner := newConfiguredTunnelDialTestApp(t)
			instance.GetDBManager().Init()
			require.NoError(t, dao.NewMutation(app.NewContext(t.Context(), instance)).CreateAgent(owner, &models.Agent{AgentID: "agent", Name: "runtime-agent", Secret: "secret"}))
			require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.FRPClient{FRPClientID: "one", AgentID: lo.ToPtr("agent"), TenantID: owner.TenantID, OwnerUserID: owner.UserID, Version: 1}).Error)
			connections := rpc.NewControlConnections()
			connections.Publish(defs.NewConnector("agent", "old", nil))
			instance.SetControlConnections(connections)
			instance.SetFRPClientRuntimeCache(&runtimeQueryCache{record: &defs.FRPClientRuntimeRecord{SessionID: "old", ReceivedAt: time.Now(), Runtime: &pb.FRPClientRuntimeInfo{FrpClientId: "one", AttemptedVersion: 1, AppliedVersion: 1, Running: true}}, onGet: func() {
				if mode == "reconnect" {
					connections.Publish(defs.NewConnector("agent", "new", nil))
				} else {
					connections.Get("agent").Terminate(nil)
				}
			}})
			router := gin.New()
			ConfigureRouter(instance, router)
			response := frpClientRequest(t, router, conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID), "/runtime", `{"frp_client_id":"one"}`)
			require.EqualValues(t, 200, response["code"])
			body := response["body"].(map[string]any)
			require.EqualValues(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE, body["freshness"])
			connection := body["agent_connection"].(map[string]any)
			if mode == "reconnect" {
				require.Equal(t, "new", connection["session_id"])
			} else {
				require.NotEqual(t, true, connection["online"])
			}
		})
	}
}

func frpServerRequest(t *testing.T, router http.Handler, token, path, payload string) map[string]any {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/v2/frp/server"+path, bytes.NewBufferString(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	var result map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	return result
}

func TestFRPServerRoutesPreserveRawConfigAndVersion(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	raw := base64.StdEncoding.EncodeToString([]byte("# comment\r\ninvalid config\x00"))
	result := frpServerRequest(t, router, token, "/create", `{"name":" first ","connect_urls":["tcp://frps.example.test:7000"],"raw_config":"`+raw+`","config_mode":1,"config_format":2,"desired_state":1}`)
	require.EqualValues(t, 200, result["code"], result)
	server := result["body"].(map[string]any)["server"].(map[string]any)
	id := server["frp_server_id"].(string)
	require.Equal(t, "first", server["name"])
	require.Equal(t, raw, server["raw_config"])
	require.EqualValues(t, 1, server["version"])
	require.NotContains(t, server, "agent_id")
	validated := frpServerRequest(t, router, token, "/validate_raw_config", `{"raw_config":"`+raw+`"}`)
	require.EqualValues(t, 200, validated["code"])
	require.NotEmpty(t, validated["body"].(map[string]any)["result"].(map[string]any)["errors"])
	built := frpServerRequest(t, router, token, "/build_config", `{"frp_server_id":"`+id+`"}`)
	require.EqualValues(t, 200, built["code"])
	require.Equal(t, raw, built["body"].(map[string]any)["config"])
	require.EqualValues(t, 2, built["body"].(map[string]any)["config_format"])
	result = frpServerRequest(t, router, token, "/update", `{"frp_server_id":"`+id+`","expected_version":1,"raw_config":"","desired_state":2}`)
	require.EqualValues(t, 200, result["code"], result)
	server = result["body"].(map[string]any)["server"].(map[string]any)
	require.EqualValues(t, 2, server["version"])
	require.Equal(t, "first", server["name"])
	require.EqualValues(t, 2, server["config_format"])
	result = frpServerRequest(t, router, token, "/update", `{"frp_server_id":"`+id+`","expected_version":1,"name":"stale"}`)
	require.NotEqualValues(t, 200, result["code"])
	result = frpServerRequest(t, router, token, "/get", `{"frp_server_id":"`+id+`"}`)
	require.EqualValues(t, 200, result["code"], result)
	server = result["body"].(map[string]any)["server"].(map[string]any)
	require.Equal(t, "first", server["name"])
	require.EqualValues(t, 2, server["version"])
	require.Empty(t, server["raw_config"])
	result = frpServerRequest(t, router, token, "/list", `{}`)
	require.EqualValues(t, 1, result["body"].(map[string]any)["total"])
	result = frpServerRequest(t, router, token, "/runtime", `{"frp_server_id":"`+id+`"}`)
	require.EqualValues(t, 200, result["code"], result)
	require.EqualValues(t, 2, result["body"].(map[string]any)["target_version"])
	require.NotContains(t, result["body"].(map[string]any), "freshness")
}

func TestFRPServerStructuredConfigRoute(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	serverJSON := base64.StdEncoding.EncodeToString([]byte(`{"bindPort":7000}`))
	result := frpServerRequest(t, router, token, "/create", `{"name":"structured","connect_urls":["tcp://frps.example.test:7000"],"config_mode":2,"server_config_json":"`+serverJSON+`","config_format":1,"desired_state":2}`)
	require.EqualValues(t, 200, result["code"], result)
	server := result["body"].(map[string]any)["server"].(map[string]any)
	id := server["frp_server_id"].(string)

	serverJSON = base64.StdEncoding.EncodeToString([]byte(`{"bindPort":7001}`))
	result = frpServerRequest(t, router, token, "/structured_config/update", `{"frp_server_id":"`+id+`","expected_version":1,"server_config_json":"`+serverJSON+`"}`)
	require.EqualValues(t, 200, result["code"], result)
	require.EqualValues(t, 2, result["body"].(map[string]any)["version"])
}

func TestFRPServerConfigConversionRoutes(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	raw := base64.StdEncoding.EncodeToString([]byte(`{"bindPort":7000}`))
	result := frpServerRequest(t, router, token, "/create", `{"name":"convert","connect_urls":["tcp://frps.example.test:7000"],"config_mode":1,"raw_config":"`+raw+`","config_format":1,"desired_state":2}`)
	require.EqualValues(t, 200, result["code"], result)
	id := result["body"].(map[string]any)["server"].(map[string]any)["frp_server_id"].(string)

	result = frpServerRequest(t, router, token, "/config_conversion/preview", `{"frp_server_id":"`+id+`","expected_version":1,"target_mode":2}`)
	require.EqualValues(t, 200, result["code"], result)
	require.Equal(t, true, result["body"].(map[string]any)["validation"].(map[string]any)["valid"])
	result = frpServerRequest(t, router, token, "/config_conversion/convert", `{"frp_server_id":"`+id+`","expected_version":1,"target_mode":2}`)
	require.EqualValues(t, 200, result["code"], result)
	require.EqualValues(t, 2, result["body"].(map[string]any)["version"])
}

func TestFRPServerRoutesRejectInvalidInput(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	for _, test := range []struct{ path, payload string }{
		{"/create", `{}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":99,"desired_state":1}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":1,"desired_state":0}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":1,"desired_state":1,"owner_user_id":999}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":1,"desired_state":1,"agent_id":""}`},
		{"/create", `{"name":"a","config_mode":1,"config_format":1,"desired_state":1,"agent_id":"missing"}`},
		{"/list", `{"page":-1}`},
		{"/list", `{"page_size":101}`},
		{"/get", `{"frp_server_id":"missing"}`},
		{"/update", `{"frp_server_id":"missing","expected_version":1}`},
	} {
		result := frpServerRequest(t, router, token, test.path, test.payload)
		require.NotEqualValues(t, 200, result["code"], test.payload)
	}
}

func TestFRPServerRoutesBindingProtobufAndOwnership(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	createdAgent := agentRequest(t, router, token, "/create", `{"name":"device"}`)
	agentID := createdAgent["body"].(map[string]any)["agent"].(map[string]any)["agent_id"].(string)
	request := &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "二百五十五", AgentId: &agentID, RawConfig: []byte("not valid JSON\x00"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	data, err := proto.Marshal(request)
	require.NoError(t, err)
	httpReq := httptest.NewRequest(http.MethodPost, "/api/v2/frp/server/create", bytes.NewReader(data))
	httpReq.Header.Set("Content-Type", "application/x-protobuf")
	httpReq.Header.Set("Authorization", "Bearer "+token)
	writer := httptest.NewRecorder()
	router.ServeHTTP(writer, httpReq)
	require.Equal(t, http.StatusOK, writer.Code)
	response := &pb.CreateFRPServerResponse{}
	require.NoError(t, proto.Unmarshal(writer.Body.Bytes(), response))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
	require.Equal(t, agentID, response.GetServer().GetAgentId())
	require.Equal(t, request.RawConfig, response.GetServer().GetRawConfig())
	_, err = uuid.Parse(response.GetServer().GetFrpServerId())
	require.NoError(t, err)
	id := response.GetServer().GetFrpServerId()
	for _, payload := range []string{
		`{"frp_server_id":"` + id + `","expected_version":1}`,
		`{"frp_server_id":"` + id + `","expected_version":1,"name":" "}`,
		`{"frp_server_id":"` + id + `","expected_version":1,"config_format":0}`,
		`{"frp_server_id":"` + id + `","expected_version":1,"desired_state":99}`,
		`{"frp_server_id":"` + id + `","expected_version":1,"agent_id":"other"}`,
	} {
		require.NotEqualValues(t, 200, frpServerRequest(t, router, token, "/update", payload)["code"])
	}
	renamed := frpServerRequest(t, router, token, "/update", `{"frp_server_id":"`+id+`","expected_version":1,"name":"renamed"}`)
	require.EqualValues(t, 200, renamed["code"])
	detail := renamed["body"].(map[string]any)["server"].(map[string]any)
	require.Equal(t, base64.StdEncoding.EncodeToString(request.RawConfig), detail["raw_config"])
	require.Equal(t, agentID, detail["agent_id"])
	other := &models.User{UserEntity: &models.UserEntity{UserID: owner.UserID + 1, TenantID: owner.TenantID, UserName: "other", Email: "other@example.com", Status: models.STATUS_NORMAL}}
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.Create(other).Error)
	for _, foreign := range []struct{ uid, tenant int }{{other.UserID, owner.TenantID}, {owner.UserID, owner.TenantID + 1}} {
		require.NoError(t, db.Model(&models.User{}).Where("user_id = ?", foreign.uid).Update("tenant_id", foreign.tenant).Error)
		otherToken := conf.GetJWTWithAllPermission(instance.GetConfig(), foreign.uid)
		denied := frpServerRequest(t, router, otherToken, "/get", `{"frp_server_id":"`+id+`"}`)
		missing := frpServerRequest(t, router, otherToken, "/get", `{"frp_server_id":"missing"}`)
		require.Equal(t, missing, denied)
		require.NotEqualValues(t, 200, frpServerRequest(t, router, otherToken, "/update", `{"frp_server_id":"`+id+`","expected_version":2,"name":"forged"}`)["code"])
		require.NotEqualValues(t, 200, frpServerRequest(t, router, otherToken, "/delete", `{"frp_server_id":"`+id+`","expected_version":2}`)["code"])
		listed := frpServerRequest(t, router, otherToken, "/list", `{}`)
		require.Empty(t, listed["body"].(map[string]any)["servers"])
	}
	httpReq = httptest.NewRequest(http.MethodPost, "/api/v2/frp/server/list", bytes.NewBufferString(`{}`))
	httpReq.Header.Set("Content-Type", "application/json")
	writer = httptest.NewRecorder()
	router.ServeHTTP(writer, httpReq)
	require.NotEqual(t, http.StatusNotFound, writer.Code)
	require.NotContains(t, writer.Body.String(), id)
	require.Contains(t, writer.Body.String(), "invalid authorization")
}

func TestFRPServerRoutesUpdateAssignmentAndDelete(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	a := agentRequest(t, router, token, "/create", `{"name":"a"}`)["body"].(map[string]any)["agent"].(map[string]any)["agent_id"].(string)
	b := agentRequest(t, router, token, "/create", `{"name":"b"}`)["body"].(map[string]any)["agent"].(map[string]any)["agent_id"].(string)
	created := frpServerRequest(t, router, token, "/create", `{"name":"server","agent_id":"`+a+`","connect_urls":["tcp://frps.example.test:7000"],"config_mode":1,"config_format":1,"desired_state":1}`)
	require.EqualValues(t, 200, created["code"], created)
	id := created["body"].(map[string]any)["server"].(map[string]any)["frp_server_id"].(string)

	unbound := frpServerRequest(t, router, token, "/update", `{"frp_server_id":"`+id+`","expected_version":1,"agent_id":""}`)
	require.EqualValues(t, 200, unbound["code"])
	require.NotContains(t, unbound["body"].(map[string]any)["server"].(map[string]any), "agent_id")
	reassigned := frpServerRequest(t, router, token, "/update", `{"frp_server_id":"`+id+`","expected_version":2,"agent_id":"`+b+`"}`)
	require.EqualValues(t, 200, reassigned["code"])
	require.EqualValues(t, 3, reassigned["body"].(map[string]any)["server"].(map[string]any)["version"])
	require.Equal(t, b, reassigned["body"].(map[string]any)["server"].(map[string]any)["agent_id"])
	require.NotEqualValues(t, 200, frpServerRequest(t, router, token, "/update", `{"frp_server_id":"`+id+`","expected_version":3,"agent_id":"missing"}`)["code"])
	detail := frpServerRequest(t, router, token, "/get", `{"frp_server_id":"`+id+`"}`)["body"].(map[string]any)["server"].(map[string]any)
	require.EqualValues(t, 3, detail["version"])
	require.Equal(t, b, detail["agent_id"])
	require.NotEqualValues(t, 200, frpServerRequest(t, router, token, "/delete", `{"frp_server_id":"`+id+`","expected_version":2}`)["code"])

	data, err := proto.Marshal(&pb.DeleteFRPServerRequest{FrpServerId: id, ExpectedVersion: 3})
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, "/api/v2/frp/server/delete", bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/x-protobuf")
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	deleted := &pb.DeleteFRPServerResponse{}
	require.NoError(t, proto.Unmarshal(response.Body.Bytes(), deleted))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, deleted.GetStatus().GetCode())
	require.NotEqualValues(t, 200, frpServerRequest(t, router, token, "/get", `{"frp_server_id":"`+id+`"}`)["code"])
	require.Empty(t, frpServerRequest(t, router, token, "/list", `{}`)["body"].(map[string]any)["servers"])
}

func TestWorkerRuntimeRoute(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	ctx := app.NewContext(t.Context(), instance)
	require.NoError(t, dao.NewMutation(ctx).CreateAgent(owner, &models.Agent{
		AgentID: "agent", Name: "agent", Secret: "secret",
	}))
	require.NoError(t, dao.NewMutation(ctx).CreateWorkerForAgents(owner, &models.Worker{
		WorkerEntity: &models.WorkerEntity{ID: "worker", Name: "worker"},
		Agents:       []models.Agent{{AgentID: "agent"}},
	}))
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("agent", "session", nil))
	instance.SetControlConnections(connections)
	cache := workerd.NewWorkerRuntimeCache(connections)
	instance.SetWorkerRuntimeCache(cache)
	require.NoError(t, cache.Save("agent", "session", 1, &pb.WorkerRuntimeInfo{
		WorkerId: "worker", AttemptedVersion: 1, AppliedVersion: 1, Running: true,
	}))

	router := gin.New()
	ConfigureRouter(instance, router)
	request := httptest.NewRequest(http.MethodPost, "/api/v2/worker/runtime/get", bytes.NewBufferString(
		`{"worker_id":"worker","agent_id":"agent"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.EqualValues(t, 200, body["code"])
	runtime := body["body"].(map[string]any)
	require.EqualValues(t, 1, runtime["target_version"])
	require.EqualValues(t, pb.WorkerRuntimeFreshness_WORKER_RUNTIME_FRESHNESS_FRESH, runtime["freshness"])
}

func TestWorkerV1RoutesUnavailable(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	ctx := app.NewContext(t.Context(), instance)
	require.NoError(t, dao.NewMutation(ctx).CreateAgent(owner, &models.Agent{
		AgentID: "agent", Name: "agent", Secret: "secret",
	}))
	worker := &models.Worker{
		WorkerEntity: &models.WorkerEntity{ID: "worker", Name: "worker"},
		Agents:       []models.Agent{{AgentID: "agent"}},
	}
	require.NoError(t, dao.NewMutation(ctx).CreateWorkerForAgents(owner, worker))
	db := instance.GetDBManager().GetDefaultDB()
	counts := func() map[string]int64 {
		result := make(map[string]int64, 3)
		for _, table := range []string{"workers", "worker_agents"} {
			var count int64
			require.NoError(t, db.Table(table).Count(&count).Error)
			result[table] = count
		}
		return result
	}
	before := counts()
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	payload := []byte(`{"worker_id":"worker","client_id":"client","client_ids":["client"],"server_id":"server","worker":{"worker_id":"worker","name":"changed"}}`)
	for _, path := range []string{"get", "status", "create", "list", "remove", "update", "redeploy", "create_ingress", "get_ingress"} {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/worker/"+path, bytes.NewReader(payload))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Authorization", "Bearer "+token)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, http.StatusNotFound, response.Code)
		})
	}
	require.Equal(t, before, counts())
}

func TestPTYRoutesUseAgentAndDisableLegacy(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	require.NoError(t, instance.GetDBManager().GetDefaultDB().AutoMigrate(&models.Agent{}))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-agent", Secret: "secret", OwnerUserID: owner.UserID, TenantID: owner.TenantID}).Error)
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	for _, tt := range []struct {
		path, body string
		status     int
	}{
		{"/api/v2/agent/owned-agent/pty", "agent offline", 503},
		{"/api/v2/agent/missing/pty", "forbidden", 403},
		{"/api/v1/pty/owned-agent", "404 page not found", 404},
	} {
		request := httptest.NewRequest(http.MethodGet, tt.path, nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, tt.status, response.Code, tt.path)
		require.Contains(t, response.Body.String(), tt.body)
	}
}

func TestLogRoutesUseAgentAndDisableLegacy(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	require.NoError(t, instance.GetDBManager().GetDefaultDB().AutoMigrate(&models.Agent{}))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-agent", Secret: "secret", OwnerUserID: owner.UserID, TenantID: owner.TenantID}).Error)
	router := gin.New()
	ConfigureRouter(instance, router)
	token := conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID)
	for _, tt := range []struct {
		path, body string
		status     int
	}{
		{"/api/v2/agent/owned-agent/log", "agent offline", 503},
		{"/api/v2/agent/missing/log", "forbidden", 403},
		{"/api/v1/log?id=owned-agent", "404 page not found", 404},
	} {
		request := httptest.NewRequest(http.MethodGet, tt.path, nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, tt.status, response.Code, tt.path)
		require.Contains(t, response.Body.String(), tt.body)
	}
}
