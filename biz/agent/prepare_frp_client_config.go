package agent

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"github.com/VaalaCat/frp-panel/utils"
	frpnative "github.com/fatedier/frp/pkg/config"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"google.golang.org/protobuf/proto"
	"gorm.io/datatypes"
)

func PrepareFRPClientTarget(target *pb.FRPClientInfo) (*defs.FRPClientConfig, error) {
	common, proxies, visitors, err := utils.LoadClientConfig(target.GetRawConfig(), true)
	if err != nil {
		return nil, err
	}
	config := &defs.FRPClientConfig{Common: common, Proxies: proxies, Visitors: visitors}
	if len(target.GetProxyConfigs()) == 0 {
		if target.GetConfigMode() == pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED {
			common.Start = nil
		}
		return config, nil
	}
	if target.GetConfigMode() != pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED || len(proxies) != 0 {
		return nil, fmt.Errorf("proxy sources require a structured common/visitor base")
	}
	values := &frpnative.Values{Envs: map[string]string{}}
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			values.Envs[key] = value
		}
	}
	for _, source := range target.GetProxyConfigs() {
		if source == nil {
			return nil, fmt.Errorf("nil proxy source")
		}
		if source.Stopped || (len(common.Start) > 0 && !slices.Contains(common.Start, source.Name)) {
			continue
		}
		rendered, err := frpnative.RenderWithTemplate(source.RawConfig, values)
		if err != nil {
			return nil, fmt.Errorf("proxy %s: %w", source.Name, err)
		}
		inspection := frpconfig.InspectProxySource(frpconfig.ProxySource{Raw: rendered, Format: source.ConfigFormat})
		if len(inspection.Validation.BlockingErrors) > 0 {
			return nil, fmt.Errorf("proxy %s: %s", source.Name, strings.Join(inspection.Validation.BlockingErrors, "; "))
		}
		if inspection.Name != source.Name || inspection.ProxyType != source.ProxyType {
			return nil, fmt.Errorf("proxy %s changed identity after node rendering", source.Name)
		}
		var parsed v1.ClientConfig
		if err := frpnative.LoadConfigure(rendered, &parsed, true); err != nil {
			return nil, fmt.Errorf("proxy %s: %w", source.Name, err)
		}
		if len(parsed.Proxies) != 1 || parsed.Proxies[0].ProxyConfigurer == nil {
			return nil, fmt.Errorf("proxy %s requires exactly one source member", source.Name)
		}
		proxy := parsed.Proxies[0].ProxyConfigurer
		if source.WorkerId != nil && (source.WorkerSocketAddress != nil || len(source.TypedConfigJson) == 0) {
			typed, err := models.NewFRPClientProxyConfig(proxy)
			if err != nil {
				return nil, err
			}
			bound := &models.FRPClientProxy{TypedConfig: datatypes.NewJSONType(typed)}
			worker := &models.Worker{WorkerEntity: &models.WorkerEntity{
				ID: source.GetWorkerId(), Socket: models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String(source.GetWorkerSocketAddress())}},
			}}
			if err := bound.SetWorkerIngressConfig(worker); err != nil {
				return nil, fmt.Errorf("proxy %s: %w", source.Name, err)
			}
			proxy = bound.TypedConfig.Data().Configurer()
		}
		proxy.Complete(common.User)
		config.Proxies = append(config.Proxies, proxy)
	}
	common.Start = nil
	return config, nil
}
