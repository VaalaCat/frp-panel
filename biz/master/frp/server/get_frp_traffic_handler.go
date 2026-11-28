package server

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

func GetFRPTraffic(ctx *app.Context, req *pb.GetFRPTrafficRequest) (*pb.GetFRPTrafficResponse, error) {
	user := common.GetUserInfo(ctx)
	query := dao.NewQuery(ctx)
	var names []string
	if req.GetFrpClientProxyId() != "" && req.GetFrpClientId() == "" {
		return nil, fmt.Errorf("frp_client_id required for proxy filter")
	}
	if req.GetFrpClientId() != "" {
		client, err := query.GetFRPClient(user, req.GetFrpClientId())
		if err != nil {
			return nil, err
		}
		if req.GetFrpClientProxyId() != "" {
			proxy, err := query.GetFRPClientProxy(user, client.FRPClientID, req.GetFrpClientProxyId())
			if err != nil {
				return nil, err
			}
			name := proxy.Name
			if prefix := client.CommonConfig.Data().User; prefix != "" {
				name = prefix + "." + name
			}
			names = []string{name}
		} else if client.ConfigMode == models.FRPConfigModeStructured {
			// 历史流量按保存的名称检索，停用代理仍属于该 Client。
			proxies, err := query.ListFRPClientProxies(user, client.FRPClientID)
			if err != nil {
				return nil, err
			}
			names = []string{}
			for _, proxy := range proxies {
				name := proxy.Name
				if prefix := client.CommonConfig.Data().User; prefix != "" {
					name = prefix + "." + name
				}
				names = append(names, name)
			}
		} else {
			config, valid := frpconfig.ParseClientRaw(client.RawConfig)
			if !valid.Valid {
				return nil, fmt.Errorf("cannot filter traffic by invalid client configuration")
			}
			names = []string{}
			for _, proxy := range config.Proxies {
				name := proxy.GetBaseConfig().Name
				if config.Common.User != "" {
					name = config.Common.User + "." + name
				}
				names = append(names, name)
			}
		}
	}
	samples, err := query.GetFRPTraffic(user, req, names)
	if err != nil {
		return nil, err
	}
	return &pb.GetFRPTrafficResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Samples: samples}, nil
}
