package middleware

import (
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// TraceID 给每个请求一个 Trace ID，写进响应头；页面出错时用户可以复制给管理员查日志。
func TraceID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.NewString()
		c.Set(defs.TraceIDKey, id)
		c.Header(defs.TraceIDKey, id)
		c.Next()
	}
}
