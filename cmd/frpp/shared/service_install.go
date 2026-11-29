package shared

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
)

func newInstallCommand(defaultRole string) *cobra.Command {
	cmd := &cobra.Command{
		Use: "install [master|agent]", Short: "install a v02 Master or Agent service",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, target, err := serviceCommandTarget(args, defaultRole)
			if err != nil {
				return err
			}
			serviceArgs, err := prepareServiceInstall(cmd, target[0])
			if err != nil {
				return err
			}
			return utils.ManageSystemService(name, serviceArgs, "install")
		},
	}
	cmd.Flags().String("env-file", "", "load configuration from this env file")
	AddConnectionFlags(cmd)
	cmd.Flags().String("state-file", "", "existing Agent identity file")
	return cmd
}

// prepareServiceInstall 校验安装参数，返回服务管理器需要保存的启动参数。
func prepareServiceInstall(cmd *cobra.Command, role string) ([]string, error) {
	// 1. 解析安装参数，防止连接参数和凭据进入服务定义。
	envFile, err := commandEnvFile(cmd)
	if err != nil {
		return nil, err
	}
	connection, err := GetCommonArgs(cmd)
	if err != nil {
		return nil, err
	}
	hasConnection := connection.ID != nil || connection.Secret != nil || connection.APIURL != nil ||
		connection.RPCURL != nil || connection.TLSRPC != nil || connection.TLSSkipVerify != nil
	if role == "master" && (hasConnection || connection.StateFile != nil) {
		return nil, errors.New("install master accepts only --env-file")
	}

	// 2. Master 用原入口启动，指定文件时只保存绝对路径。
	if role == "master" && envFile == "" {
		return []string{role}, nil
	}
	explicitFile := envFile != ""
	if explicitFile {
		envFile, err = filepath.Abs(envFile)
		if err != nil {
			return nil, err
		}
	}
	if role == "master" {
		if _, err := conf.LoadConfig(envFile); err != nil {
			return nil, err
		}
		return []string{role, "--env-file", envFile}, nil
	}

	// 3. 读取目标配置，合并本次安装的参数并完成启动校验。
	if !explicitFile {
		envFile, err = defaultAgentEnvFile()
		if err != nil {
			return nil, err
		}
	}
	values, err := godotenv.Read(envFile)
	exists := err == nil
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) || (explicitFile && !hasConnection && connection.StateFile == nil) {
			return nil, fmt.Errorf("cannot read or parse env file %q", envFile)
		}
		values = make(map[string]string)
	}
	if connection.StateFile != nil && hasConnection {
		return nil, errors.New("use --state-file or Agent connection flags")
	}
	if connection.StateFile != nil {
		if *connection.StateFile == "" {
			return nil, errors.New("agent state file path is empty")
		}
		path, err := filepath.Abs(*connection.StateFile)
		if err != nil {
			return nil, err
		}
		connection.StateFile = &path
		for _, key := range agentConnectionEnvKeys {
			delete(values, key)
		}
		values["AGENT_STATE_FILE"] = path
	} else if hasConnection {
		delete(values, "AGENT_STATE_FILE")
		if connection.APIURL != nil && connection.RPCURL == nil {
			delete(values, "AGENT_RPC_URL")
		}
		if connection.APIURL != nil || connection.RPCURL != nil {
			delete(values, "AGENT_TLS_RPC")
			delete(values, "AGENT_TLS_INSECURE_SKIP_VERIFY")
		}
		for key, value := range map[string]*string{
			"AGENT_ID": connection.ID, "AGENT_SECRET": connection.Secret,
			"AGENT_API_URL": connection.APIURL, "AGENT_RPC_URL": connection.RPCURL,
		} {
			if value != nil {
				values[key] = *value
			}
		}
		if connection.TLSRPC != nil {
			values["AGENT_TLS_RPC"] = strconv.FormatBool(*connection.TLSRPC)
		}
		if connection.TLSSkipVerify != nil {
			values["AGENT_TLS_INSECURE_SKIP_VERIFY"] = strconv.FormatBool(*connection.TLSSkipVerify)
		}
	}
	cfg, err := validateAgentInstall(cmd, values)
	if err != nil {
		return nil, err
	}

	// 4. 原子发布新的凭据，或收紧现有文件权限后复用。
	if hasConnection || connection.StateFile != nil || !exists {
		if connection.StateFile == nil {
			values["AGENT_ID"] = cfg.Agent.ID
			values["AGENT_SECRET"] = cfg.Agent.Secret
			values["AGENT_API_URL"] = cfg.Agent.APIURL
			values["AGENT_RPC_URL"] = cfg.Agent.RPCURL
			values["AGENT_TLS_RPC"] = strconv.FormatBool(cfg.Agent.TLSRPC)
			values["AGENT_TLS_INSECURE_SKIP_VERIFY"] = strconv.FormatBool(cfg.Agent.TLSInsecureSkipVerify)
		}
		if err := writeAgentEnvFile(envFile, values); err != nil {
			return nil, fmt.Errorf("write Agent env file: %w", err)
		}
	} else if err := protectAgentEnvFile(envFile); err != nil {
		return nil, fmt.Errorf("protect Agent env file: %w", err)
	}
	return []string{role, "--env-file", envFile}, nil
}

var agentConnectionEnvKeys = [...]string{
	"AGENT_ID", "AGENT_SECRET", "AGENT_API_URL", "AGENT_RPC_URL",
	"AGENT_TLS_RPC", "AGENT_TLS_INSECURE_SKIP_VERIFY",
}

// validateAgentInstall 只解码候选配置并验证已有身份。
func validateAgentInstall(cmd *cobra.Command, values map[string]string) (conf.Config, error) {
	lookup := func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
	cfg, err := conf.DecodeConfig(lookup)
	if err != nil {
		return cfg, err
	}
	// 安装只验证现有身份，创建身份由 join 负责。
	noJoinToken := ""
	return prepareAgentConfigFromEnv(cmd.Context(), cfg, CommonArgs{JoinToken: &noJoinToken}, lookup)
}

func defaultAgentEnvFile() (string, error) {
	if runtime.GOOS != "windows" {
		return "/etc/frpp-v02/agent.env", nil
	}
	programData := os.Getenv("ProgramData")
	if programData == "" {
		return "", errors.New("ProgramData is not set; specify --env-file")
	}
	return filepath.Abs(filepath.Join(programData, "frpp-agent-v02", ".env"))
}

// writeAgentEnvFile 先写入同目录的私有文件，再原子替换目标。
func writeAgentEnvFile(path string, values map[string]string) error {
	// 1. 使用 dotenv 编码，并确认值可完整读回。
	lines := make([]string, 0, len(values))
	for key, value := range values {
		if _, err := strconv.Atoi(value); err == nil {
			// godotenv.Marshal 会将数字字符串标准化，凭据必须保留原样。
			lines = append(lines, key+"="+value)
			continue
		}
		line, err := godotenv.Marshal(map[string]string{key: value})
		if err != nil {
			return err
		}
		lines = append(lines, line)
	}
	sort.Strings(lines)
	content := strings.Join(lines, "\n")
	decoded, err := godotenv.Unmarshal(content)
	if err != nil {
		return errors.New("cannot encode Agent configuration as dotenv")
	}
	for key, value := range values {
		if decoded[key] != value || strings.ContainsRune(value, 0) {
			return fmt.Errorf("cannot encode %s as dotenv", key)
		}
	}

	// 2. os.CreateTemp 以 0600 创建文件，写完关闭后再发布。
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".agent-env-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := protectAgentEnvFile(file.Name()); err != nil {
		_ = file.Close()
		return err
	}
	_, writeErr := file.WriteString(content + "\n")
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
