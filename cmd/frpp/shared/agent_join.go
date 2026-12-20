package shared

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/services/rpc"
)

// agentState 只持久化本部署的连接身份，加入 token 不进入文件。
type agentState struct {
	ID                    string `json:"agent_id"`
	Secret                string `json:"secret"`
	APIURL                string `json:"api_url"`
	RPCURL                string `json:"rpc_url"`
	TLSRPC                *bool  `json:"tls_rpc"`
	TLSInsecureSkipVerify *bool  `json:"tls_insecure_skip_verify"`
}

func agentStatePath(args CommonArgs, lookup func(string) (string, bool)) (string, error) {
	if args.StateFile != nil {
		if *args.StateFile == "" {
			return "", errors.New("agent state file path is empty")
		}
		return *args.StateFile, nil
	}
	if path, _ := lookup("AGENT_STATE_FILE"); path != "" {
		return path, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		if runtime.GOOS == "linux" && os.Geteuid() == 0 {
			return "/etc/frpp-v02/agent.json", nil
		}
		return "", fmt.Errorf("locate agent config directory: %w", err)
	}
	return filepath.Join(dir, "frpp", "agent.json"), nil
}

func readAgentState(path string) (*agentState, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read agent state: %w", err)
	}
	var saved agentState
	if json.Unmarshal(raw, &saved) != nil || saved.TLSRPC == nil || saved.TLSInsecureSkipVerify == nil {
		return nil, errors.New("invalid agent state file")
	}
	cfg := conf.Config{Agent: conf.AgentConfig{ID: saved.ID, Secret: saved.Secret, APIURL: saved.APIURL, RPCURL: saved.RPCURL}}
	if err := validateAgentConfig(cfg); err != nil {
		return nil, errors.New("invalid agent state file")
	}
	return &saved, nil
}

// joinAgent 准备临时文件，申请节点身份后原子发布文件。
func joinAgent(ctx context.Context, cfg conf.Config, path, token string) (conf.Config, error) {
	// 1. 准备私有临时文件。
	if err := ctx.Err(); err != nil {
		return cfg, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return cfg, fmt.Errorf("prepare agent state directory: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".agent-*.json")
	if err != nil {
		return cfg, fmt.Errorf("prepare agent state file: %w", err)
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	// 2. 显式提供名称时请求复用，否则使用主机名新建。
	name := strings.TrimSpace(cfg.Agent.Name)
	reuseByName := name != ""
	if !reuseByName {
		name, err = os.Hostname()
		if err != nil {
			return cfg, fmt.Errorf("get agent name: %w", err)
		}
	}
	created, err := rpc.CreateAgent(ctx, cfg.Agent, token, name, reuseByName)
	if err != nil {
		return cfg, err
	}
	// 3. 将身份写入文件并原子发布。
	cfg.Agent.ID, cfg.Agent.Secret = created.GetAgent().GetAgentId(), created.GetSecret()
	saved := agentState{ID: cfg.Agent.ID, Secret: cfg.Agent.Secret, APIURL: cfg.Agent.APIURL, RPCURL: cfg.Agent.RPCURL,
		TLSRPC: &cfg.Agent.TLSRPC, TLSInsecureSkipVerify: &cfg.Agent.TLSInsecureSkipVerify}
	if err = json.NewEncoder(temporary).Encode(saved); err == nil {
		err = temporary.Sync()
	}
	if err == nil {
		err = temporary.Close()
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = os.Link(temporary.Name(), path)
	}
	if err != nil {
		return cfg, fmt.Errorf("agent %s was created but its identity could not be saved: %w", cfg.Agent.ID, err)
	}
	return cfg, nil
}
