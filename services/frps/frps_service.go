package frps

import (
	"context"
	"fmt"
	"sync"

	"github.com/VaalaCat/frp-panel/defs"
	server "github.com/VaalaCat/frp-panel/internal/frpserver"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/VaalaCat/frp-panel/utils/logger"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/config/v1/validation"
	"google.golang.org/protobuf/proto"
)

type frpServerService struct {
	srv      *server.Service
	Common   *v1.ServerConfig
	stopOnce sync.Once
	auth     *localAuth
}

func NewFRPServerService(svrCfg *v1.ServerConfig, auth *pb.FRPServerAuth) (app.FRPServerService, error) {
	if svrCfg == nil {
		return nil, fmt.Errorf("frp server config is required")
	}
	svrCfg, err := utils.CloneServerConfig(svrCfg)
	if err != nil {
		return nil, err
	}
	if err := ValidateFRPServerConfig(svrCfg); err != nil {
		return nil, err
	}
	service := &frpServerService{Common: svrCfg}
	runtimeConfig := *svrCfg
	if auth != nil {
		service.auth, err = newLocalAuth(auth)
		if err != nil {
			return nil, err
		}
		runtimeConfig.HTTPPlugins = make([]v1.HTTPPluginOptions, 0, len(svrCfg.HTTPPlugins)+1)
		for _, p := range svrCfg.HTTPPlugins {
			if p.Name != defs.FRP_Plugin_Multiuser {
				runtimeConfig.HTTPPlugins = append(runtimeConfig.HTTPPlugins, p)
			}
		}
		runtimeConfig.HTTPPlugins = append(runtimeConfig.HTTPPlugins, service.auth.plugin())
	}
	svr, err := server.NewService(&runtimeConfig)
	if err != nil {
		if service.auth != nil {
			service.auth.close()
		}
		return nil, err
	}
	service.srv = svr
	return service, nil
}

func ValidateFRPServerConfig(svrCfg *v1.ServerConfig) error {
	if svrCfg == nil {
		return fmt.Errorf("frp server config is required")
	}
	warning, err := validation.ValidateServerConfig(svrCfg)
	if warning != nil {
		logger.Logger(context.Background()).WithError(warning).Warn("validate server config warning")
	}
	return err
}

func (s *frpServerService) Run(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		s.Stop()
		return err
	}
	done := make(chan struct{})
	go func() {
		s.srv.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		s.Stop()
		return ctx.Err()
	}
}

func (s *frpServerService) Stop() {
	s.stopOnce.Do(func() {
		if err := s.srv.Close(); err != nil {
			logger.Logger(context.Background()).WithError(err).Error("close server error")
		}
		if s.auth != nil {
			s.auth.close()
		}
	})
}

func (s *frpServerService) GetCommonCfg() *v1.ServerConfig {
	copied, _ := utils.CloneServerConfig(s.Common)
	return copied
}

func (s *frpServerService) GetPlatformAuth() *pb.FRPServerAuth {
	if s.auth == nil {
		return nil
	}
	return proto.Clone(s.auth.snapshot.Load()).(*pb.FRPServerAuth)
}

// UpdatePlatformAuth 不重启 FRPS；开启/关闭认证仍由配置应用流程替换 Service。
func (s *frpServerService) UpdatePlatformAuth(auth *pb.FRPServerAuth) error {
	if s.auth == nil {
		if auth != nil {
			return fmt.Errorf("platform authentication is not enabled")
		}
		return nil
	}
	return s.auth.update(auth)
}
