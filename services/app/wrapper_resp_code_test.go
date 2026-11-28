package app_test

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

// 页面按响应码显示翻译后的失败原因；handler 返回的 error 决定码，而不是它顺带返回的响应体。
func TestWrapperRespCode(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code pb.RespCode
	}{
		{"wrapped frp server bindings", fmt.Errorf("wrap: %w", dao.ErrFRPServerHasBindings), pb.RespCode_RESP_CODE_HAS_DEPENDENTS},
		{"agent bindings", dao.ErrAgentHasBindings, pb.RespCode_RESP_CODE_HAS_DEPENDENTS},
		{"agent version conflict", dao.ErrAgentVersionConflict, pb.RespCode_RESP_CODE_CONFLICT},
		{"frp server version conflict", dao.ErrFRPServerVersionConflict, pb.RespCode_RESP_CODE_CONFLICT},
		{"frp client version conflict", dao.ErrFRPClientVersionConflict, pb.RespCode_RESP_CODE_CONFLICT},
		{"worker version conflict", dao.ErrWorkerVersionConflict, pb.RespCode_RESP_CODE_CONFLICT},
		{"worker ingress exists", dao.ErrWorkerIngressExists, pb.RespCode_RESP_CODE_CONFLICT},
		{"wireguard port in use", dao.ErrWireGuardPortInUse, pb.RespCode_RESP_CODE_CONFLICT},
		{"wrapped record not found", fmt.Errorf("wrap: %w", gorm.ErrRecordNotFound), pb.RespCode_RESP_CODE_NOT_FOUND},
		{"plain error", errors.New("x"), pb.RespCode_RESP_CODE_INVALID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.POST("/delete", app.Wrapper(app.NewApp(), func(*app.Context, *pb.DeleteFRPServerRequest) (*pb.DeleteFRPServerResponse, error) {
				// 响应体写成成功，用来证明出错时不会把它回传给页面。
				return &pb.DeleteFRPServerResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ignored"}}, tc.err
			}))
			request := httptest.NewRequest(http.MethodPost, "/delete", bytes.NewReader(nil))
			request.Header.Set("Content-Type", "application/x-protobuf")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			require.Equal(t, http.StatusInternalServerError, response.Code)
			failure := &pb.CommonResponse{}
			require.NoError(t, proto.Unmarshal(response.Body.Bytes(), failure))
			require.Equal(t, tc.code, failure.GetStatus().GetCode())
			require.Equal(t, tc.err.Error(), failure.GetStatus().GetMessage())
		})
	}
}
