package shared

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/VaalaCat/frp-panel/conf"
)

func prepareAgentConfig(ctx context.Context, cfg conf.Config, args CommonArgs) (conf.Config, error) {
	return prepareAgentConfigFromEnv(ctx, cfg, args, os.LookupEnv)
}

func prepareAgentConfigFromEnv(ctx context.Context, cfg conf.Config, args CommonArgs, lookup func(string) (string, bool)) (conf.Config, error) {
	if args.Ephemeral != nil {
		cfg.Agent.Ephemeral = *args.Ephemeral
	}
	if args.Name != nil {
		cfg.Agent.Name = *args.Name
	}
	applyAgentConnectionFlags(&cfg.Agent, args)
	if cfg.Agent.ID != "" || cfg.Agent.Secret != "" || args.ID != nil || args.Secret != nil {
		if err := completeAgentConnectionConfig(&cfg); err != nil {
			return cfg, err
		}
		return cfg, validateAgentConfig(cfg)
	}
	path, err := agentStatePath(args, lookup)
	if err != nil {
		return cfg, err
	}
	saved, err := readAgentState(path)
	if err != nil {
		return cfg, err
	}
	if saved != nil {
		if cfg.Agent.APIURL != "" || args.APIURL != nil {
			requested, requestedErr := url.Parse(cfg.Agent.APIURL)
			stored, _ := url.Parse(saved.APIURL)
			if requestedErr != nil || requested.User != nil || requested.RawQuery != "" || requested.Fragment != "" ||
				!strings.EqualFold(requested.Scheme, stored.Scheme) || !strings.EqualFold(requested.Host, stored.Host) ||
				strings.TrimRight(requested.EscapedPath(), "/") != strings.TrimRight(stored.EscapedPath(), "/") {
				return cfg, fmt.Errorf("saved agent belongs to a different Master; use another state file or complete credentials")
			}
		} else {
			cfg.Agent.APIURL = saved.APIURL
		}
		if cfg.Agent.RPCURL == "" && args.RPCURL == nil {
			cfg.Agent.RPCURL = saved.RPCURL
		}
		if _, explicit := lookup("AGENT_TLS_RPC"); !explicit && args.TLSRPC == nil {
			cfg.Agent.TLSRPC = *saved.TLSRPC
		}
		if _, explicit := lookup("AGENT_TLS_INSECURE_SKIP_VERIFY"); !explicit && args.TLSSkipVerify == nil {
			cfg.Agent.TLSInsecureSkipVerify = *saved.TLSInsecureSkipVerify
		}
		cfg.Agent.ID, cfg.Agent.Secret = saved.ID, saved.Secret
		if err := completeAgentConnectionConfig(&cfg); err != nil {
			return cfg, err
		}
		return cfg, validateAgentConfig(cfg)
	}
	token, _ := lookup("FRPP_TOKEN")
	if args.JoinToken != nil {
		token = *args.JoinToken
	}
	if token == "" {
		return cfg, fmt.Errorf("agent id and secret are required, or use --join-token to join")
	}
	if err := completeAgentConnectionConfig(&cfg); err != nil {
		return cfg, err
	}
	if err := validateAgentConnectionConfig(cfg); err != nil {
		return cfg, err
	}
	return joinAgent(ctx, cfg, path, token)
}

// applyAgentConnectionFlags 仅覆盖调用方显式传入的连接参数。
func applyAgentConnectionFlags(cfg *conf.AgentConfig, args CommonArgs) {
	for _, field := range []struct {
		value *string
		dest  *string
	}{
		{args.ID, &cfg.ID}, {args.Secret, &cfg.Secret},
		{args.RPCURL, &cfg.RPCURL}, {args.APIURL, &cfg.APIURL},
	} {
		if field.value != nil {
			*field.dest = *field.value
		}
	}
	if args.TLSRPC != nil {
		cfg.TLSRPC = *args.TLSRPC
	}
	if args.TLSSkipVerify != nil {
		cfg.TLSInsecureSkipVerify = *args.TLSSkipVerify
	}
}

// completeAgentConnectionConfig 优先从显式 API 地址推导 RPC，最后才使用本地默认值。
func completeAgentConnectionConfig(cfg *conf.Config) error {
	if cfg.Agent.RPCURL == "" {
		if cfg.Agent.APIURL != "" {
			rpcURL, err := conf.WebSocketRPCURL(cfg.Agent.APIURL)
			if err != nil {
				return err
			}
			cfg.Agent.RPCURL = rpcURL
		} else {
			cfg.Agent.RPCURL = "grpc://" + net.JoinHostPort(cfg.Master.RPCHost, strconv.Itoa(cfg.Master.RPCPort))
		}
	}
	completeAgentAPIConfig(cfg)
	return nil
}

func completeAgentAPIConfig(cfg *conf.Config) {
	if cfg.Agent.APIURL == "" {
		cfg.Agent.APIURL = cfg.Master.APIScheme + "://" + net.JoinHostPort(cfg.Master.APIHost, strconv.Itoa(cfg.Master.APIPort))
	}
}

func validateAgentConfig(cfg conf.Config) error {
	if cfg.Agent.ID == "" || cfg.Agent.Secret == "" {
		return fmt.Errorf("agent id and secret are required")
	}
	return validateAgentConnectionConfig(cfg)
}

func validateAgentConnectionConfig(cfg conf.Config) error {
	if _, err := conf.ParseRPCConnInfo(cfg.Agent.RPCURL); err != nil {
		return fmt.Errorf("invalid agent RPC URL")
	}
	_, err := conf.ParseAgentAPIURL(cfg.Agent.APIURL)
	return err
}
