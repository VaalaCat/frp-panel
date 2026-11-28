package agent

import (
	"context"
	"fmt"
	"github.com/VaalaCat/frp-panel/defs"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/samber/lo"
)

func ReportWireGuardRuntimeInfo(ctx *app.Context, agentID, agentSecret string) error {
	requestCtx, cancel := context.WithTimeout(ctx, defs.PullConfigDuration)
	defer cancel()
	log := ctx.Logger().WithField("op", "ReportWireGuardRuntimeInfo")

	log.Debugf("start to report wireguard runtime info, agentID: [%s]", agentID)

	cli := ctx.GetApp().GetMasterCli()

	wgs := ctx.GetApp().GetWireGuardManager().GetAllServices()
	for _, wg := range wgs {
		runtimeInfo, err := wg.GetWGRuntimeInfo()
		if err != nil {
			log.WithError(err).Errorf("failed to get wireguard runtime info")
			continue
		}

		runtimeInfo.AgentId = agentID
		resp, err := cli.Call().ReportWireGuardRuntimeInfo(requestCtx, &pb.ReportWireGuardRuntimeInfoReq{
			Base: &pb.AgentBase{
				AgentId: agentID,
				Secret:  agentSecret,
			},
			InterfaceName: lo.ToPtr(wg.GetBaseIfceConfig().InterfaceName),
			RuntimeInfo:   runtimeInfo,
		})
		if err != nil {
			log.WithError(err).Errorf("failed to report wireguard runtime info")
			return err
		}
		if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
			return fmt.Errorf("wireguard runtime report rejected")
		}
		log.Debugf("report wireguard runtime info success, agentID: [%s], resp: %s", agentID, resp.String())
	}

	return nil
}
