package frpc

import (
	"context"
	"fmt"
	"sync"

	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/fatedier/frp/client"
	"github.com/fatedier/frp/client/proxy"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/config/v1/validation"
	"github.com/samber/lo"
)

type frpClientService struct {
	mu          sync.Mutex
	cli         *client.Service
	Common      *v1.ClientCommonConfig
	ProxyCfgs   map[string]v1.ProxyConfigurer
	VisitorCfgs map[string]v1.VisitorConfigurer
}

func NewFRPClientService(commonCfg *v1.ClientCommonConfig, proxyCfgs []v1.ProxyConfigurer, visitorCfgs []v1.VisitorConfigurer) (app.FRPClientService, error) {
	if commonCfg == nil {
		return nil, fmt.Errorf("frp client common config is required")
	}
	commonCfg, proxyCfgs, visitorCfgs, err := utils.CloneClientConfig(commonCfg, proxyCfgs, visitorCfgs)
	if err != nil {
		return nil, err
	}
	if err := ValidateFRPClientConfig(commonCfg, proxyCfgs, visitorCfgs); err != nil {
		return nil, err
	}
	cli, err := client.NewService(client.ServiceOptions{Common: commonCfg, ProxyCfgs: proxyCfgs, VisitorCfgs: visitorCfgs})
	// 构造失败返回错误，由配置应用流程决定是否恢复上一份配置。
	if err != nil {
		return nil, err
	}
	return &frpClientService{cli: cli, Common: commonCfg,
		ProxyCfgs:   lo.SliceToMap(proxyCfgs, utils.TransformProxyConfigurerToMap),
		VisitorCfgs: lo.SliceToMap(visitorCfgs, utils.TransformVisitorConfigurerToMap)}, nil
}

func ValidateFRPClientConfig(c *v1.ClientCommonConfig, p []v1.ProxyConfigurer, v []v1.VisitorConfigurer) error {
	if c == nil {
		return fmt.Errorf("frp client common config is required")
	}
	if err := frpconfig.CheckClientAgentCompatibility(c); err != nil {
		return err
	}
	for _, cfg := range p {
		if cfg == nil {
			return fmt.Errorf("nil frp proxy config")
		}
	}
	for _, cfg := range v {
		if cfg == nil {
			return fmt.Errorf("nil frp visitor config")
		}
	}
	warning, err := validation.ValidateAllClientConfig(c, p, v)
	if warning != nil {
		logger.Logger(context.Background()).WithError(warning).Warn("validate client config warning")
	}
	return err
}

// Run 阻塞运行一个 FRPC Service，调用方通过上下文控制本轮生命周期。
func (c *frpClientService) Run(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.cli.Run(ctx)
}

func (c *frpClientService) Update(p []v1.ProxyConfigurer, v []v1.VisitorConfigurer) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.update(p, v)
}

func (c *frpClientService) update(p []v1.ProxyConfigurer, v []v1.VisitorConfigurer) error {
	_, p, v, err := utils.CloneClientConfig(c.Common, p, v)
	if err != nil {
		return err
	}
	if err := ValidateFRPClientConfig(c.Common, p, v); err != nil {
		return err
	}
	// FRP 接受更新后才替换当前配置，失败时继续保留上一份配置。
	if err := c.cli.UpdateAllConfigurer(p, v); err != nil {
		return err
	}
	c.ProxyCfgs = lo.SliceToMap(p, utils.TransformProxyConfigurerToMap)
	c.VisitorCfgs = lo.SliceToMap(v, utils.TransformVisitorConfigurerToMap)
	return nil
}

func (c *frpClientService) AddProxy(p v1.ProxyConfigurer) error {
	if p == nil {
		return fmt.Errorf("nil frp proxy config")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cfgs := lo.Assign(c.ProxyCfgs)
	cfgs[p.GetBaseConfig().Name] = p
	return c.update(lo.Values(cfgs), lo.Values(c.VisitorCfgs))
}

func (c *frpClientService) AddVisitor(v v1.VisitorConfigurer) error {
	if v == nil {
		return fmt.Errorf("nil frp visitor config")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cfgs := lo.Assign(c.VisitorCfgs)
	cfgs[v.GetBaseConfig().Name] = v
	return c.update(lo.Values(c.ProxyCfgs), lo.Values(cfgs))
}

func (c *frpClientService) RemoveProxy(p v1.ProxyConfigurer) error {
	if p == nil {
		return fmt.Errorf("nil frp proxy config")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cfgs := lo.Assign(c.ProxyCfgs)
	delete(cfgs, p.GetBaseConfig().Name)
	return c.update(lo.Values(cfgs), lo.Values(c.VisitorCfgs))
}

func (c *frpClientService) RemoveVisitor(v v1.VisitorConfigurer) error {
	if v == nil {
		return fmt.Errorf("nil frp visitor config")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cfgs := lo.Assign(c.VisitorCfgs)
	delete(cfgs, v.GetBaseConfig().Name)
	return c.update(lo.Values(c.ProxyCfgs), lo.Values(cfgs))
}

func (c *frpClientService) GetProxyStatus(name string) (*proxy.WorkingStatus, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	status, ok := c.cli.StatusExporter().GetProxyStatus(name)
	if !ok || status == nil {
		return nil, false
	}
	copied := *status
	if status.Cfg != nil {
		_, cfgs, _, err := utils.CloneClientConfig(c.Common, []v1.ProxyConfigurer{status.Cfg}, nil)
		if err != nil {
			return nil, false
		}
		copied.Cfg = cfgs[0]
	}
	return &copied, true
}

func (c *frpClientService) GetCommonCfg() *v1.ClientCommonConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	copied, _, _, _ := utils.CloneClientConfig(c.Common, nil, nil)
	return copied
}

func (c *frpClientService) GetProxyCfgs() map[string]v1.ProxyConfigurer {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, p, _, _ := utils.CloneClientConfig(c.Common, lo.Values(c.ProxyCfgs), nil)
	return lo.SliceToMap(p, utils.TransformProxyConfigurerToMap)
}

func (c *frpClientService) GetVisitorCfgs() map[string]v1.VisitorConfigurer {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, _, v, _ := utils.CloneClientConfig(c.Common, nil, lo.Values(c.VisitorCfgs))
	return lo.SliceToMap(v, utils.TransformVisitorConfigurerToMap)
}
