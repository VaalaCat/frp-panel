package common

import (
	"net/http"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/gin-gonic/gin"
)

type RespType = any

func OKResp[T RespType](c *gin.Context, origin *T) {
	c.Header(defs.TraceIDKey, c.GetString(defs.TraceIDKey))
	if c.ContentType() == "application/x-protobuf" {
		c.ProtoBuf(http.StatusOK, origin)
	} else {
		c.JSON(http.StatusOK, OK(defs.ReqSuccess).WithBody(origin))
	}
}

func ErrResp[T RespType](c *gin.Context, origin *T, err string) {
	c.Header(defs.TraceIDKey, c.GetString(defs.TraceIDKey))
	if c.ContentType() == "application/x-protobuf" {
		if origin == nil {
			c.ProtoBuf(http.StatusInternalServerError, &pb.CommonResponse{
				Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID, Message: err},
			})
			return
		}
		c.ProtoBuf(http.StatusInternalServerError, origin)
	} else {
		c.JSON(http.StatusOK, Err(err).WithBody(origin))
	}
}

func ErrUnAuthorized(c *gin.Context, err string) {
	c.Header(defs.TraceIDKey, c.GetString(defs.TraceIDKey))
	if c.ContentType() == "application/x-protobuf" {
		c.ProtoBuf(http.StatusUnauthorized,
			&pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_UNAUTHORIZED, Message: err}})
	} else {
		c.JSON(http.StatusOK, Err(err))
	}
}
