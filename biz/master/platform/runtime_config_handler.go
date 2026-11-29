package platform

import (
	"fmt"
	"strings"
	"sync"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/gin-gonic/gin"
	"golang.org/x/net/http/httpguts"
)

// GetRuntimeConfig 返回当前已发布的运行时配置。
func GetRuntimeConfig(instance app.Application) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 1. 读取当前配置并返回统一的 API 响应。
		cfg := instance.GetRuntimeConfig()
		common.OKResp(c, runtimeConfigResponse(cfg))
	}
}

// UpdateRuntimeConfig 校验、持久化并发布运行时配置。
func UpdateRuntimeConfig(instance app.Application) gin.HandlerFunc {
	var saves sync.Mutex
	return app.Wrapper(instance, func(ctx *app.Context, req *pb.UpdateRuntimeConfigRequest) (*pb.RuntimeConfigResponse, error) {
		// 1. 清洗请求头，并保留首次出现的顺序。
		cfg := models.RuntimeConfig{ClientIPHeaders: make([]string, 0, len(req.GetClientIpHeaders()))}
		seen := make(map[string]struct{}, len(req.GetClientIpHeaders()))
		for _, header := range req.GetClientIpHeaders() {
			header = strings.TrimSpace(header)
			if header == "" {
				continue
			}
			if !httpguts.ValidHeaderFieldName(header) {
				return nil, fmt.Errorf("invalid HTTP header field name: %q", header)
			}
			key := strings.ToLower(header)
			if _, exists := seen[key]; !exists {
				seen[key] = struct{}{}
				cfg.ClientIPHeaders = append(cfg.ClientIPHeaders, header)
			}
		}

		// 2. 按保存顺序提交数据库并发布新配置。
		saves.Lock()
		defer saves.Unlock()
		requestCtx := ctx.GetGinCtx().Request.Context()
		if err := dao.NewMutation(ctx).SaveRuntimeConfig(requestCtx, cfg); err != nil {
			return nil, err
		}
		instance.SetRuntimeConfig(cfg)
		return runtimeConfigResponse(cfg), nil
	})
}

// runtimeConfigResponse 编码配置和 API 成功状态。
func runtimeConfigResponse(cfg models.RuntimeConfig) *pb.RuntimeConfigResponse {
	// 1. 输出客户端可编辑的运行时配置字段。
	return &pb.RuntimeConfigResponse{
		Status:          &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		ClientIpHeaders: cfg.ClientIPHeaders,
	}
}
