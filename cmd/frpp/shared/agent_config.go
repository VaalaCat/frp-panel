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
	if args.Ephemeral != nil {
		cfg.Agent.Ephemeral = *args.Ephemeral
	}
	for _, field := range []struct {
		value *string
		dest  *string
	}{
		{args.ID, &cfg.Agent.ID}, {args.Secret, &cfg.Agent.Secret},
		{args.RPCURL, &cfg.Agent.RPCURL}, {args.APIURL, &cfg.Agent.APIURL},
	} {
		if field.value != nil {
			*field.dest = *field.value
		}
	}
	if cfg.Agent.ID != "" || cfg.Agent.Secret != "" || args.ID != nil || args.Secret != nil {
		completeAgentConnectionConfig(&cfg)
		return cfg, validateAgentConfig(cfg)
	}
	path, err := agentStatePath(args)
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
		if _, explicit := os.LookupEnv("AGENT_TLS_RPC"); !explicit {
			cfg.Agent.TLSRPC = *saved.TLSRPC
		}
		if _, explicit := os.LookupEnv("AGENT_TLS_INSECURE_SKIP_VERIFY"); !explicit {
			cfg.Agent.TLSInsecureSkipVerify = *saved.TLSInsecureSkipVerify
		}
		cfg.Agent.ID, cfg.Agent.Secret = saved.ID, saved.Secret
		completeAgentConnectionConfig(&cfg)
		return cfg, validateAgentConfig(cfg)
	}
	token := os.Getenv("FRPP_TOKEN")
	if args.JoinToken != nil {
		token = *args.JoinToken
	}
	if token == "" {
		return cfg, fmt.Errorf("agent id and secret are required, or use --join-token to join")
	}
	completeAgentConnectionConfig(&cfg)
	if err := validateAgentConnectionConfig(cfg); err != nil {
		return cfg, err
	}
	return joinAgent(ctx, cfg, path, token)
}

func completeAgentConnectionConfig(cfg *conf.Config) {
	if cfg.Agent.RPCURL == "" {
		cfg.Agent.RPCURL = "grpc://" + net.JoinHostPort(cfg.Master.RPCHost, strconv.Itoa(cfg.Master.RPCPort))
	}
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
	api, err := url.Parse(cfg.Agent.APIURL)
	if err != nil || api.Hostname() == "" || (api.Scheme != "http" && api.Scheme != "https") || api.User != nil || api.RawQuery != "" || api.Fragment != "" {
		return fmt.Errorf("invalid agent API URL")
	}
	return nil
}
