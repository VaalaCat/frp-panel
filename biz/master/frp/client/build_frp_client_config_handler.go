package client

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

func BuildFRPClientConfig(ctx *app.Context, req *pb.BuildFRPClientConfigRequest) (*pb.BuildFRPClientConfigResponse, error) {
	client, err := dao.NewQuery(ctx).GetFRPClient(common.GetUserInfo(ctx), req.GetFrpClientId())
	if err != nil {
		return nil, err
	}
	config, err := buildStoredFRPClientConfig(ctx, client)
	if err != nil {
		return nil, err
	}
	return &pb.BuildFRPClientConfigResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Config: config, ConfigFormat: client.ConfigFormat,
	}, nil
}

func buildStoredFRPClientConfig(ctx *app.Context, client *models.FRPClient) ([]byte, error) {
	switch client.ConfigMode {
	case models.FRPConfigModeRaw:
		return bytes.Clone(client.RawConfig), nil
	case models.FRPConfigModeStructured:
		owner := &models.UserEntity{UserID: client.OwnerUserID, TenantID: client.TenantID}
		query := dao.NewQuery(ctx)
		if client.AgentID != nil {
			agent, err := query.GetAgent(owner, *client.AgentID)
			if err != nil {
				return nil, err
			}
			parent, proxies, visitors, err := query.GetFRPClientTargetSnapshot(agent, client.FRPClientID)
			if err != nil {
				return nil, err
			}
			structured, sources, err := frpconfig.ClientSourcesFromModels(parent, proxies, visitors, true)
			if err != nil {
				return nil, err
			}
			return frpconfig.BuildClientSourceJSON(structured, sources)
		}
		proxies, err := query.ListFRPClientProxies(owner, client.FRPClientID)
		if err != nil {
			return nil, err
		}
		visitors, err := query.ListFRPClientVisitors(owner, client.FRPClientID)
		if err != nil {
			return nil, err
		}
		structured, sources, err := frpconfig.ClientSourcesFromModels(client, proxies, visitors, true)
		if err != nil {
			return nil, err
		}
		return frpconfig.BuildClientSourceJSON(structured, sources)
	default:
		return nil, fmt.Errorf("invalid frp client config mode")
	}
}

func buildFRPClientTarget(client *models.FRPClient, proxies []*models.FRPClientProxy, visitors []*models.FRPClientVisitor) (*pb.FRPClientInfo, error) {
	target := client.ToPB()
	if client.ConfigMode == models.FRPConfigModeRaw {
		return target, nil
	}
	if client.ConfigMode != models.FRPConfigModeStructured {
		return nil, fmt.Errorf("invalid frp client config mode")
	}
	base, _, err := frpconfig.ClientSourcesFromModels(client, nil, visitors, false)
	if err != nil {
		return nil, err
	}
	target.RawConfig, err = frpconfig.BuildClientJSON(base)
	if err != nil {
		return nil, err
	}
	for _, proxy := range proxies {
		info, err := proxy.ToPB()
		if err != nil {
			return nil, err
		}
		if len(info.RawConfig) == 0 {
			info.RawConfig, err = json.Marshal(map[string]any{"proxies": []json.RawMessage{info.TypedConfigJson}})
			if err != nil {
				return nil, err
			}
			info.ConfigFormat = pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON
		}
		target.ProxyConfigs = append(target.ProxyConfigs, info)
	}
	return target, nil
}
