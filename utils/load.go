package utils

import (
	"encoding/json"
	"fmt"

	"github.com/fatedier/frp/pkg/config"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/samber/lo"
	"k8s.io/apimachinery/pkg/util/sets"
)

func LoadContentWithTemplate(content []byte, values *config.Values) ([]byte, error) {
	return config.RenderWithTemplate(content, values)
}

func LoadConfigureFromContent(content []byte, c any, strict bool) error {
	ans, err := LoadContentWithTemplate(content, config.GetValues())
	if err != nil {
		return err
	}
	return config.LoadConfigure(ans, c, strict)
}

func LoadProxiesFromContent(content []byte) ([]v1.TypedProxyConfig, error) {
	allCfg := &v1.ClientConfig{}

	if err := LoadConfigureFromContent(content, allCfg, true); err != nil {
		return nil, err
	}

	return allCfg.Proxies, nil
}

func LoadVisitorsFromContent(content []byte) ([]v1.TypedVisitorConfig, error) {
	allCfg := &v1.ClientConfig{}

	if err := LoadConfigureFromContent(content, allCfg, true); err != nil {
		return nil, err
	}

	return allCfg.Visitors, nil
}

func LoadClientConfigNormal(content []byte, strict bool) (*v1.ClientConfig, error) {
	var (
		cliCfg *v1.ClientCommonConfig
	)

	allCfg := v1.ClientConfig{}
	if err := LoadConfigureFromContent(content, &allCfg, strict); err != nil {
		return nil, err
	}
	cliCfg = &allCfg.ClientCommonConfig
	cliCfg.Complete()
	allCfg.ClientCommonConfig = *cliCfg
	return &allCfg, nil
}

func LoadClientConfig(content []byte, strict bool) (
	*v1.ClientCommonConfig,
	[]v1.ProxyConfigurer,
	[]v1.VisitorConfigurer,
	error,
) {
	var (
		cliCfg      *v1.ClientCommonConfig
		proxyCfgs   = make([]v1.ProxyConfigurer, 0)
		visitorCfgs = make([]v1.VisitorConfigurer, 0)
	)

	allCfg := v1.ClientConfig{}
	if err := LoadConfigureFromContent(content, &allCfg, strict); err != nil {
		return nil, nil, nil, err
	}
	cliCfg = &allCfg.ClientCommonConfig
	for _, c := range allCfg.Proxies {
		proxyCfgs = append(proxyCfgs, c.ProxyConfigurer)
	}
	for _, c := range allCfg.Visitors {
		visitorCfgs = append(visitorCfgs, c.VisitorConfigurer)
	}

	// Filter by start
	if len(cliCfg.Start) > 0 {
		startSet := sets.New(cliCfg.Start...)
		proxyCfgs = lo.Filter(proxyCfgs, func(c v1.ProxyConfigurer, _ int) bool {
			return startSet.Has(c.GetBaseConfig().Name)
		})
		visitorCfgs = lo.Filter(visitorCfgs, func(c v1.VisitorConfigurer, _ int) bool {
			return startSet.Has(c.GetBaseConfig().Name)
		})
	}

	cliCfg.Complete()

	for _, c := range proxyCfgs {
		c.Complete(cliCfg.User)
	}
	for _, c := range visitorCfgs {
		c.Complete(cliCfg)
	}
	return cliCfg, proxyCfgs, visitorCfgs, nil
}

func LoadServerConfig(content []byte, strict bool) (*v1.ServerConfig, error) {
	var (
		svrCfg = &v1.ServerConfig{}
	)
	if err := LoadConfigureFromContent(content, svrCfg, strict); err != nil {
		return nil, err
	}

	if err := svrCfg.Complete(); err != nil {
		return nil, err
	}

	return svrCfg, nil
}

// CloneClientConfig 深拷贝已补全的 FRP 强类型配置，避免重复补全名称和默认值。
func CloneClientConfig(commonCfg *v1.ClientCommonConfig, proxies []v1.ProxyConfigurer, visitors []v1.VisitorConfigurer) (*v1.ClientCommonConfig, []v1.ProxyConfigurer, []v1.VisitorConfigurer, error) {
	raw, err := json.Marshal(struct {
		*v1.ClientCommonConfig
		Proxies  []v1.ProxyConfigurer   `json:"proxies"`
		Visitors []v1.VisitorConfigurer `json:"visitors"`
	}{commonCfg, proxies, visitors})
	if err != nil {
		return nil, nil, nil, err
	}
	var copied v1.ClientConfig
	// 强类型解码会读取 FRP 全局解析选项，与 LoadConfigure 共用锁。
	v1.DisallowUnknownFieldsMu.Lock()
	err = json.Unmarshal(raw, &copied)
	v1.DisallowUnknownFieldsMu.Unlock()
	if err != nil {
		return nil, nil, nil, err
	}
	return &copied.ClientCommonConfig,
		lo.Map(copied.Proxies, func(p v1.TypedProxyConfig, _ int) v1.ProxyConfigurer { return p.ProxyConfigurer }),
		lo.Map(copied.Visitors, func(v v1.TypedVisitorConfig, _ int) v1.VisitorConfigurer { return v.VisitorConfigurer }), nil
}

// CloneServerConfig 深拷贝已补全的 FRPS 强类型配置。
func CloneServerConfig(cfg *v1.ServerConfig) (*v1.ServerConfig, error) {
	if cfg == nil {
		return nil, fmt.Errorf("frp server config is required")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	copied := &v1.ServerConfig{}
	// 强类型解码会读取 FRP 全局解析选项，与 LoadConfigure 共用锁。
	v1.DisallowUnknownFieldsMu.Lock()
	err = json.Unmarshal(raw, copied)
	v1.DisallowUnknownFieldsMu.Unlock()
	if err != nil {
		return nil, err
	}
	if err := copied.Complete(); err != nil {
		return nil, err
	}
	return copied, nil
}
