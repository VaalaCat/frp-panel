package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"gorm.io/datatypes"
)

// FRPClientProxy 描述 FRPClient 的一个 Proxy 配置。
type FRPClientProxy struct {
	FRPClientProxyID string                                   `gorm:"column:frp_client_proxy_id;type:varchar(36);primaryKey"`
	TenantID         int                                      `gorm:"not null;uniqueIndex:idx_frp_client_proxy_name;uniqueIndex:idx_frp_client_worker_ingress"`
	FRPClientID      string                                   `gorm:"column:frp_client_id;type:varchar(36);not null;index;uniqueIndex:idx_frp_client_proxy_name;uniqueIndex:idx_frp_client_worker_ingress"`
	WorkerID         *string                                  `gorm:"type:varchar(255);index;uniqueIndex:idx_frp_client_worker_ingress"`
	WorkerTarget     *Worker                                  `gorm:"-"`
	Name             string                                   `gorm:"type:varchar(255);not null;uniqueIndex:idx_frp_client_proxy_name"`
	PublicURL        string                                   `gorm:"type:text"`
	Stopped          bool                                     `gorm:"not null;default:false"`
	ProxyType        string                                   `gorm:"type:varchar(16);not null"`
	TypedConfig      datatypes.JSONType[FRPClientProxyConfig] `gorm:"type:text;not null"`
	RawConfig        []byte
	ConfigFormat     pb.FRPConfigFormat
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (*FRPClientProxy) TableName() string { return "frp_client_proxies" }

func (p *FRPClientProxy) ToPB() (*pb.FRPClientProxyInfo, error) {
	var workerSocketAddress *string
	if p.WorkerTarget != nil {
		address := p.WorkerTarget.Socket.Data.GetAddress()
		workerSocketAddress = &address
	}
	var typedConfigJSON []byte
	if len(p.RawConfig) == 0 {
		var err error
		typedConfigJSON, err = json.Marshal(p.TypedConfig.Data())
		if err != nil {
			return nil, err
		}
	}
	return &pb.FRPClientProxyInfo{
		FrpClientProxyId:    p.FRPClientProxyID,
		FrpClientId:         p.FRPClientID,
		Name:                p.Name,
		PublicUrl:           p.PublicURL,
		ProxyType:           p.ProxyType,
		TypedConfigJson:     typedConfigJSON,
		WorkerId:            p.WorkerID,
		Stopped:             p.Stopped,
		RawConfig:           bytes.Clone(p.RawConfig),
		ConfigFormat:        p.ConfigFormat,
		WorkerSocketAddress: workerSocketAddress,
	}, nil
}

// SetWorkerIngressConfig 保留接入配置，重建 Worker 的后端、标记和负载均衡组。
func (p *FRPClientProxy) SetWorkerIngressConfig(worker *Worker) error {
	if p == nil || worker == nil || worker.WorkerEntity == nil || worker.ID == "" {
		return fmt.Errorf("worker ingress requires a worker and proxy")
	}
	var config v1.ProxyConfigurer
	var group string
	switch original := p.TypedConfig.Data().Configurer().(type) {
	case *v1.HTTPProxyConfig:
		copied := *original
		config = &copied
		group = HttpIngressLBGroup(worker.ID, &copied)
	case *v1.TCPProxyConfig:
		copied := *original
		config = &copied
		group = fmt.Sprintf("lb-group-%s-tcp-%d", worker.ID, copied.RemotePort)
	default:
		return fmt.Errorf("worker ingress supports tcp or http proxies")
	}
	socketPath, err := WorkerIngressSocketPath(worker)
	if err != nil {
		return err
	}
	base := config.GetBaseConfig()
	base.Annotations = maps.Clone(base.Annotations)
	if base.Annotations == nil {
		base.Annotations = make(map[string]string)
	}
	base.Plugin = v1.TypedClientPluginOptions{
		Type: v1.PluginUnixDomainSocket,
		ClientPluginOptions: &v1.UnixDomainSocketPluginOptions{
			Type: v1.PluginUnixDomainSocket, UnixPath: socketPath,
		},
	}
	base.LocalIP, base.LocalPort = "", 0
	base.Annotations[defs.FrpProxyAnnotationsKey_Ingress] = "true"
	base.Annotations[defs.FrpProxyAnnotationsKey_WorkerId] = worker.ID
	base.LoadBalancer = v1.LoadBalancerConfig{
		Group: group, GroupKey: worker.ID,
	}
	typedConfig, err := NewFRPClientProxyConfig(config)
	if err != nil {
		return err
	}
	p.Name, p.ProxyType = typedConfig.Name(), typedConfig.Type()
	p.TypedConfig = datatypes.NewJSONType(typedConfig)
	return nil
}

func WorkerIngressSocketPath(worker *Worker) (string, error) {
	if worker == nil || worker.WorkerEntity == nil || worker.ID == "" {
		return "", fmt.Errorf("worker ingress requires a worker")
	}
	socketName, ok := strings.CutPrefix(worker.Socket.Data.GetAddress(), "unix-abstract:")
	if !ok || socketName == "" {
		return "", fmt.Errorf("worker ingress requires a non-empty abstract unix socket")
	}
	return "@" + socketName, nil
}
