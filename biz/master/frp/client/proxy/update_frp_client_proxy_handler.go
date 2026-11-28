package proxy

import (
	"errors"
	"fmt"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"gorm.io/gorm"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
)

func UpdateFRPClientProxy(ctx *app.Context, req *pb.UpdateFRPClientProxyRequest) (*pb.UpdateFRPClientProxyResponse, error) {
	if req == nil || (len(req.GetTypedConfigJson()) == 0 && req.RawConfig == nil && req.Stopped == nil && req.AgentId == nil && req.FrpServerId == nil && req.ServerConnectUrl == nil && req.PublicUrl == nil) {
		return nil, fmt.Errorf("proxy config or stopped is required")
	}
	if (req.AgentId == nil) != (req.FrpServerId == nil && req.ServerConnectUrl == nil) {
		return nil, fmt.Errorf("node and public entry must be provided together")
	}
	query, user := dao.NewQuery(ctx), common.GetUserInfo(ctx)
	if req.PublicUrl != nil && len(req.GetTypedConfigJson()) == 0 && req.RawConfig == nil && req.Stopped == nil && req.AgentId == nil && req.FrpServerId == nil && req.ServerConnectUrl == nil {
		proxy, client, err := dao.NewMutation(ctx).UpdateFRPClientProxyPublicURL(user, req.GetFrpClientId(), req.GetFrpClientProxyId(), req.GetExpectedVersion(), req.GetPublicUrl())
		if err != nil {
			return nil, err
		}
		info, err := frpClientProxyInfo(proxy)
		if err != nil {
			return nil, err
		}
		return &pb.UpdateFRPClientProxyResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Proxy: info, Version: client.Version}, nil
	}
	service, parent, serviceErr := query.GetFRPService(user, req.GetFrpClientProxyId())
	// Worker 入口保存的是类型化配置，只有连接器的类型化更新会重写它的 Worker 插件；改成原文会留下请求里的 unixPath。
	typedWorkerIngress := serviceErr == nil && service.WorkerID != nil && len(service.RawConfig) == 0 && req.AgentId == nil && len(req.GetTypedConfigJson()) > 0
	if serviceErr == nil && !typedWorkerIngress {
		var source *frpconfig.ProxySource
		if len(req.GetTypedConfigJson()) > 0 || req.RawConfig != nil {
			value, err := proxyRequestSource(req.GetRawConfig(), req.GetTypedConfigJson(), req.GetConfigFormat())
			if err != nil {
				return nil, err
			}
			source = &value
		}
		var placement *dao.FRPServicePlacement
		if req.AgentId != nil {
			placement = &dao.FRPServicePlacement{AgentID: req.GetAgentId(), FRPServerID: req.GetFrpServerId(), ConnectURL: req.ServerConnectUrl}
		}
		if placement == nil && req.ServerConnectUrl != nil {
			placement = &dao.FRPServicePlacement{AgentID: lo.FromPtr(parent.AgentID), FRPServerID: lo.FromPtr(parent.FRPServerID), ConnectURL: req.ServerConnectUrl}
		}
		result, err := dao.NewMutation(ctx).UpdateFRPService(user, req.GetFrpClientId(), req.GetFrpClientProxyId(), req.GetExpectedVersion(), placement, source, req.Stopped, req.PublicUrl)
		if err != nil {
			return nil, err
		}
		info, err := frpClientProxyInfo(result.Proxy)
		if err != nil {
			return nil, err
		}
		notifyFRPServiceChanges(ctx, result.Changes)
		return &pb.UpdateFRPClientProxyResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Proxy: info, Version: result.Client.Version}, nil
	}
	if serviceErr != nil && !errors.Is(serviceErr, gorm.ErrRecordNotFound) {
		return nil, serviceErr
	}
	if req.AgentId != nil || req.ServerConnectUrl != nil {
		return nil, fmt.Errorf("only ordinary services can change placement")
	}
	proxy, err := dao.NewQuery(ctx).GetFRPClientProxy(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetFrpClientProxyId())
	if err != nil {
		return nil, err
	}
	if len(req.GetTypedConfigJson()) > 0 || req.RawConfig != nil {
		if proxy.WorkerID != nil {
			if req.RawConfig != nil {
				return nil, fmt.Errorf("worker ingress uses its typed configuration")
			}
			config, err := decodeFRPClientProxy(req.GetFrpClientProxyId(), req.GetFrpClientId(), req.GetTypedConfigJson())
			if err != nil {
				return nil, err
			}
			proxy.Name, proxy.ProxyType, proxy.TypedConfig = config.Name, config.ProxyType, config.TypedConfig
		} else {
			source, err := proxyRequestSource(req.GetRawConfig(), req.GetTypedConfigJson(), req.GetConfigFormat())
			if err != nil {
				return nil, err
			}
			config, err := decodeFRPClientProxySource(req.GetFrpClientProxyId(), req.GetFrpClientId(), source)
			if err != nil {
				return nil, err
			}
			proxy.Name, proxy.ProxyType, proxy.TypedConfig = config.Name, config.ProxyType, config.TypedConfig
			proxy.RawConfig, proxy.ConfigFormat = config.RawConfig, config.ConfigFormat
		}
	}
	if req.Stopped != nil {
		proxy.Stopped = req.GetStopped()
	}
	client, err := dao.NewMutation(ctx).UpdateFRPClientProxy(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetExpectedVersion(), proxy, req.PublicUrl)
	if err != nil {
		return nil, err
	}
	info, err := frpClientProxyInfo(proxy)
	if err != nil {
		return nil, err
	}
	if client.AgentID != nil {
		frpclient.NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
	}
	return &pb.UpdateFRPClientProxyResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Proxy: info, Version: client.Version}, nil
}
