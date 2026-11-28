package app

import (
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

func Wrapper[T common.ReqType, U common.RespType](appInstance Application, handler func(*Context, *T) (*U, error)) func(c *gin.Context) {
	return func(c *gin.Context) {
		req, err := common.GetProtoRequest[T](c)
		if err != nil {
			failRequest(c, pb.RespCode_RESP_CODE_INVALID, err)
			return
		}

		resp, err := handler(NewContext(c, appInstance), req)
		if err != nil {
			// 出错时只回传错误码和文案，handler 随错误返回的响应体不会发给页面。
			failRequest(c, respCodeOf(err), err)
			return
		}

		common.OKResp(c, resp)
	}
}

// failRequest 回传错误，并按 Trace ID 记一行日志，用户报来的 Trace ID 能在日志里找到原因。
func failRequest(c *gin.Context, code pb.RespCode, err error) {
	logger.Logger(c).WithError(err).WithFields(logrus.Fields{
		"trace_id": c.GetString(defs.TraceIDKey),
		"path":     c.Request.URL.Path,
		"code":     code.String(),
	}).Warn("request failed")
	common.ErrResp(c, &pb.CommonResponse{
		Status: &pb.Status{Code: code, Message: err.Error()},
	}, err.Error())
}

// respCodeOf 取错误携带的响应码；记录不存在归为 NOT_FOUND，其余为 INVALID。
func respCodeOf(err error) pb.RespCode {
	var respErr *RespError
	if errors.As(err, &respErr) {
		return respErr.Code
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return pb.RespCode_RESP_CODE_NOT_FOUND
	}
	return pb.RespCode_RESP_CODE_INVALID
}

func WrapperServerMsg[T common.ReqType, U common.RespType](ctx *Context, req *pb.MasterMessage,
	handler func(*Context, *T) (*U, error)) *pb.AgentMessage {
	r := new(T)
	if err := common.GetServerMessageRequest(req.GetData(), r, proto.Unmarshal); err != nil {
		logger.Logger(ctx).WithError(err).Errorf("cannot unmarshal")
		return AgentErrorResponse(req, codes.InvalidArgument, "invalid request payload")
	}

	resp, err := handler(ctx, r)
	if err != nil {
		logger.Logger(ctx).WithError(err).Errorf("handler error")
		return AgentErrorResponse(req, codes.Internal, err.Error())
	}

	message, ok := any(resp).(proto.Message)
	if !ok {
		return AgentErrorResponse(req, codes.Internal, "invalid response payload")
	}
	data, err := proto.Marshal(message)
	if err != nil {
		return AgentErrorResponse(req, codes.Internal, err.Error())
	}
	return &pb.AgentMessage{Event: req.GetEvent(), Data: data}
}

// AgentErrorResponse 按统一控制协议编码错误，并保留请求关联信息。
func AgentErrorResponse(request *pb.MasterMessage, code codes.Code, message string) *pb.AgentMessage {
	// 控制错误使用 protobuf 载荷，不再传递裸字符串。
	data, _ := proto.Marshal(&pb.ControlError{Code: int32(code), Message: message})
	return &pb.AgentMessage{AgentId: request.GetAgentId(), SessionId: request.GetSessionId(), RequestId: request.GetRequestId(),
		Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: pb.Event_EVENT_ERROR, Data: data}
}
