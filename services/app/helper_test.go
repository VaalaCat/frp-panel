package app

import (
	"bytes"
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestWrapperServerMessageEncodesControlErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		fail bool
	}{
		{"handler failure", nil, true},
		{"malformed payload", []byte{255}, false},
		{"empty valid payload", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := &pb.MasterMessage{AgentId: "a1", SessionId: "s1", RequestId: "r1", Event: pb.Event_EVENT_DATA, Data: tc.data}
			response := WrapperServerMsg(NewContext(context.Background(), NewApp()), request, func(*Context, *pb.CommonRequest) (*pb.CommonResponse, error) {
				if tc.fail {
					return nil, errors.New("handler failed")
				}
				return &pb.CommonResponse{}, nil
			})
			require.NotNil(t, response)
			if tc.fail || len(tc.data) > 0 {
				require.Equal(t, pb.Event_EVENT_ERROR, response.GetEvent())
				failure := &pb.ControlError{}
				require.NoError(t, proto.Unmarshal(response.GetData(), failure))
				require.NotZero(t, failure.GetCode())
				require.NotEmpty(t, failure.GetMessage())
				require.Equal(t, "r1", response.GetRequestId())
				require.Equal(t, "s1", response.GetSessionId())
				require.Equal(t, "a1", response.GetAgentId())
			}
		})
	}
}

func TestWrapperServerMsgPreservesControlContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	appCtx := NewContext(ctx, NewApp())
	WrapperServerMsg(appCtx, &pb.MasterMessage{}, func(received *Context, _ *pb.CommonRequest) (*pb.CommonResponse, error) {
		require.Same(t, appCtx, received)
		require.ErrorIs(t, received.Err(), context.Canceled)
		return &pb.CommonResponse{}, nil
	})
}

// 页面必须收到真实业务错误，才能显示依赖阻止、版本冲突等失败原因。
func TestWrapperHTTPFailureIncludesProtobufStatus(t *testing.T) {
	router := gin.New()
	router.POST("/delete", Wrapper(NewApp(), func(_ *Context, _ *pb.DeleteFRPServerRequest) (*pb.DeleteFRPServerResponse, error) {
		return nil, errors.New("frp server still has client bindings")
	}))
	request := httptest.NewRequest(http.MethodPost, "/delete", bytes.NewReader(nil))
	request.Header.Set("Content-Type", "application/x-protobuf")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusInternalServerError, response.Code)
	failure := &pb.CommonResponse{}
	require.NoError(t, proto.Unmarshal(response.Body.Bytes(), failure))
	require.NotEqual(t, pb.RespCode_RESP_CODE_SUCCESS, failure.GetStatus().GetCode())
	require.Equal(t, "frp server still has client bindings", failure.GetStatus().GetMessage())
}
