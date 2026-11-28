package master

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// 每个 API 响应都带 Trace ID；失败的请求按同一个 Trace ID 记日志，用户报来的 ID 能查到原因。
func TestAPIResponsesCarryTraceID(t *testing.T) {
	instance, owner := newConfiguredTunnelDialTestApp(t)
	instance.GetDBManager().Init()
	router := gin.New()
	ConfigureRouter(instance, router)
	logs := logtest.NewLocal(logger.Instance())
	t.Cleanup(logs.Reset)

	failed := httptest.NewRequest(http.MethodPost, "/api/v2/agent/cert", bytes.NewReader(nil))
	failed.Header.Set("Content-Type", "application/x-protobuf")
	failure := httptest.NewRecorder()
	router.ServeHTTP(failure, failed)
	require.Equal(t, http.StatusInternalServerError, failure.Code)
	status := &pb.CommonResponse{}
	require.NoError(t, proto.Unmarshal(failure.Body.Bytes(), status))
	require.Equal(t, pb.RespCode_RESP_CODE_INVALID, status.GetStatus().GetCode())
	failedTraceID := failure.Header().Get(defs.TraceIDKey)
	require.NotEmpty(t, failedTraceID)
	var logged *logrus.Entry
	for _, entry := range logs.AllEntries() {
		if entry.Data["trace_id"] == failedTraceID {
			logged = entry
		}
	}
	require.NotNil(t, logged, "failure must be logged with its trace id")
	require.Equal(t, logrus.WarnLevel, logged.Level)
	require.Equal(t, "/api/v2/agent/cert", logged.Data["path"])
	require.Equal(t, pb.RespCode_RESP_CODE_INVALID.String(), logged.Data["code"])

	succeeded := httptest.NewRequest(http.MethodPost, "/api/v2/agent/list", strings.NewReader(`{}`))
	succeeded.Header.Set("Content-Type", "application/json")
	succeeded.Header.Set(defs.AuthorizationKey, "Bearer "+conf.GetJWTWithAllPermission(instance.GetConfig(), owner.UserID))
	success := httptest.NewRecorder()
	router.ServeHTTP(success, succeeded)
	require.Equal(t, http.StatusOK, success.Code, success.Body.String())
	successTraceID := success.Header().Get(defs.TraceIDKey)
	require.NotEmpty(t, successTraceID)
	require.NotEqual(t, failedTraceID, successTraceID)
}
