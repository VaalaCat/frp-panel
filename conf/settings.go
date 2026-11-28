package conf

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gin-gonic/gin"
	"github.com/ilyakaznacheev/cleanenv"
	"github.com/joho/godotenv"
	"github.com/tidwall/pretty"
)

type AgentConfig struct {
	Ephemeral             bool              `env:"EPHEMERAL" env-default:"false" env-description:"hide a newly joined agent after five minutes offline"`
	ID                    string            `env:"ID" env-description:"agent id"`
	Secret                string            `env:"SECRET" env-description:"agent secret"`
	RPCURL                string            `env:"RPC_URL" env-description:"master RPC URL, support grpc/ws/wss"`
	APIURL                string            `env:"API_URL" env-description:"master API URL, support http/https"`
	TLSRPC                bool              `env:"TLS_RPC" env-default:"true" env-description:"use tls for rpc connection"`
	TLSInsecureSkipVerify bool              `env:"TLS_INSECURE_SKIP_VERIFY" env-default:"true" env-description:"skip tls verify"`
	Features              AgentFeatures     `env-prefix:"FEATURES_"`
	Worker                AgentWorkerConfig `env-prefix:"WORKER_" env-description:"worker's config"`
}

type AgentFeatures struct {
	EnableFunctions   bool `env:"ENABLE_FUNCTIONS" env-default:"true" env-description:"enable functions"`
	EnableRemoteShell bool `env:"ENABLE_REMOTE_SHELL" env-default:"true" env-description:"enable remote shell"`
	EnableRemoteDial  bool `env:"ENABLE_REMOTE_DIAL" env-default:"true" env-description:"enable remote target dialing through reverse tunnels"`
}

type AgentWorkerConfig struct {
	WorkerdDownloadURL struct {
		UseProxy   bool   `env:"USE_PROXY" env-default:"true"`
		LinuxArm64 string `env:"LINUX_ARM64" env-default:"https://github.com/cloudflare/workerd/releases/download/v1.20250505.0/workerd-linux-arm64.gz"`
		LinuxX8664 string `env:"LINUX_X86_64" env-default:"https://github.com/cloudflare/workerd/releases/download/v1.20250505.0/workerd-linux-64.gz"`
	} `env-prefix:"WORKERD_DOWNLOAD_URL_"`

	WorkerdBinaryPath string `env:"WORKERD_BINARY_PATH" env-description:"workerd binary path"`
	WorkerdWorkDir    string `env:"WORKERD_WORK_DIR" env-default:"/tmp/frpp-v02/agent/workerd" env-description:"workerd work dir"`
}

type Config struct {
	Agent AgentConfig `env-prefix:"AGENT_"`
	App   struct {
		UseGvisorNet   bool   `env:"USE_GVISOR_NET" env-default:"false" env-description:"use gvisor netstack for TUN device"`
		GlobalSecret   string `env:"GLOBAL_SECRET" env-default:"frp-panel" env-description:"global secret, used in manager gen secret, keep it safe"`
		CookieAge      int    `env:"COOKIE_AGE" env-default:"86400" env-description:"cookie age in second, default is 1 day"`
		CookieName     string `env:"COOKIE_NAME" env-default:"frpp-v02-cookie" env-description:"cookie name"`
		CookiePath     string `env:"COOKIE_PATH" env-default:"/" env-description:"cookie path"`
		CookieDomain   string `env:"COOKIE_DOMAIN" env-default:"" env-description:"cookie domain"`
		CookieSecure   bool   `env:"COOKIE_SECURE" env-default:"false" env-description:"cookie secure"`
		CookieHTTPOnly bool   `env:"COOKIE_HTTP_ONLY" env-default:"true" env-description:"cookie http only"`
		EnableRegister bool   `env:"ENABLE_REGISTER" env-default:"false" env-description:"enable register, only allow the first admin to register"`
		GithubProxyUrl string `env:"GITHUB_PROXY_URL" env-default:"https://ghfast.top/" env-description:"github proxy url"`
	} `env-prefix:"APP_"`
	Master struct {
		APIPort     int    `env:"API_PORT" env-default:"9881" env-description:"master api port"`
		APIHost     string `env:"API_HOST" env-description:"master host, can behind proxy like cdn"`
		APIScheme   string `env:"API_SCHEME" env-default:"http" env-description:"master api scheme"`
		CacheSize   int    `env:"CACHE_SIZE" env-default:"10" env-description:"cache size in MB"`
		RPCHost     string `env:"RPC_HOST" env-default:"127.0.0.1" env-description:"master host, is a public ip or domain"`
		RPCPort     int    `env:"RPC_PORT" env-default:"9882" env-description:"master rpc port"`
		GeoIPDBPath string `env:"GEOIP_DB_PATH" env-default:"/data/frpp-v02/geoip.mmdb" env-description:"local .mmdb path for node geolocation"`
		GeoIPDBURL  string `env:"GEOIP_DB_URL" env-description:"optional .mmdb or .mmdb.gz download URL"`
	} `env-prefix:"MASTER_"`
	DB struct {
		Type      string `env:"TYPE" env-default:"sqlite3" env-description:"db type, mysql or sqlite3 and so on"`
		DSN       string `env:"DSN" env-default:"/data/frpp-v02/master.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)" env-description:"db dsn, for sqlite is path, other is dsn, look at https://github.com/go-sql-driver/mysql#dsn-data-source-name"`
		LogDBType string `env:"LOGDB_TYPE" env-description:"log database driver, sqlite3, mysql, or postgres"`
		LogDBDSN  string `env:"LOGDB_DSN" env-description:"log database DSN"`
	} `env-prefix:"DB_"`
	IsDebug bool `env:"IS_DEBUG" env-default:"false" env-description:"is debug mode"`
	Debug   struct {
		ProfilerEnabled bool `env:"PROFILER_ENABLED" env-default:"false" env-description:"enable profiler"`
		ProfilerPort    int  `env:"PROFILER_PORT" env-default:"6961" env-description:"profiler port"`
	} `env-prefix:"DEBUG_"`
	Logger struct {
		DefaultLoggerLevel string `env:"DEFAULT_LOGGER_LEVEL" env-default:"info" env-description:"frp-panel internal default logger level"`
		FRPLoggerLevel     string `env:"FRP_LOGGER_LEVEL" env-default:"info" env-description:"frp logger level"`
		HistoryDir         string `env:"HISTORY_DIR" env-description:"node history log directory"`
		HistoryMaxMB       int64  `env:"HISTORY_MAX_MB" env-default:"64" env-description:"node history log retention size in MiB"`
	} `env-prefix:"LOGGER_"`
	HTTP_PROXY string `env:"HTTP_PROXY" env-description:"http proxy"`
}

func NewConfig() Config {
	var (
		err        error
		useEnvFile bool
		ctx        = context.Background()
	)

	// 越前面优先级越高，后面的不会覆盖前面的
	envFiles := []string{
		defs.CurEnvPath,
		defs.SysEnvPath,
	}

	for _, envFile := range envFiles {
		if err = godotenv.Load(envFile); err == nil {
			logger.Logger(ctx).Infof("load env file success: %s", envFile)
			useEnvFile = true
		}
	}

	if !useEnvFile {
		logger.Logger(ctx).Info("use runtime env variables")
	}

	cfg := Config{}
	if err = cleanenv.ReadEnv(&cfg); err != nil {
		logger.Logger(ctx).Panic(err)
	}
	cfg.Complete()

	if !cfg.IsDebug {
		gin.SetMode(gin.ReleaseMode)
	}

	return cfg
}

func (cfg *Config) Complete() {
	if cfg.Master.APIHost == "" {
		cfg.Master.APIHost = cfg.Master.RPCHost
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Println("failed to get current working directory:", err)
		os.Exit(1)
	}

	completeWorkerdBinaryPath(&cfg.Agent.Worker.WorkerdBinaryPath, cwd)
}

func completeWorkerdBinaryPath(binaryPath *string, cwd string) {
	if *binaryPath != "" {
		return
	}
	paths, _ := utils.FindExecutableNames(func(name string) bool {
		return strings.HasPrefix(name, "workerd")
	}, cwd, "/")
	if len(paths) > 0 {
		*binaryPath = paths[0]
	}
}

func (cfg Config) PrintStr() string {
	raw, _ := json.Marshal(cfg)
	return string(pretty.Pretty(raw))
}
