package agent

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func CreateWireGuard(ctx *app.Context, req *pb.CreateWireGuardRequest) (*pb.CreateWireGuardResponse, error) {

	if req.GetWireguardConfig() == nil || req.GetWireguardConfig().GetAgentId() != ctx.GetApp().GetConfig().Agent.ID || req.GetWireguardConfig().GetInterfaceName() == "" {
		return nil, fmt.Errorf("invalid wireguard configuration for this agent")
	}

	log := ctx.Logger().WithField("op", "CreateWireGuard")
	cfg := defs.WireGuardConfig{WireGuardConfig: req.GetWireguardConfig()}

	log.Debugf("create wireguard service, cfg: %s", cfg.String())

	mgr := ctx.GetApp().GetWireGuardManager()
	if svc, exists := mgr.GetService(cfg.GetInterfaceName()); exists {
		if !svc.NeedRecreate(&cfg) {
			if err := syncExistingWireGuard(log, svc, &cfg); err != nil {
				return nil, err
			}
			return &pb.CreateWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
		}
		if err := mgr.RemoveService(cfg.GetInterfaceName()); err != nil {
			return nil, err
		}
	}
	_, err := mgr.CreateService(&cfg)
	if err != nil {
		log.WithError(err).Errorf("create wireguard service failed")
		return nil, err
	}

	if err := startServiceOrRollback(mgr, cfg.GetInterfaceName()); err != nil {
		log.WithError(err).Errorf("start wireguard service failed, rolled back")
		return nil, err
	}

	log.Debugf("start wireguard service success")

	return &pb.CreateWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}}, nil
}
