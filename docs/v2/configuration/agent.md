# Agent 节点配置

每台接入控制台的工作节点（无论是充当公网网关、内网服务出口、WireGuard 成员还是 Worker 运行宿主）都统一运行 `frp-panel agent`。

> [!TIP]
> 常规情况下直接用控制台生成的 **加入节点** 或 **安装为服务** 命令接入即可，无需手填下面的所有变量；只有在容器编排、跨网络禁用高危功能、或需要手动指定 `workerd` 路径时再调整这些环境变量。

## 连接与身份凭据

控制台 **安装为服务** 命令将 `AGENT_ID` 和 `AGENT_SECRET` 写入 Agent 环境文件。Linux 和 macOS 使用 `/etc/frpp-v02/agent.env`，Windows 使用 `%ProgramData%\frpp-agent-v02\.env`。手动安装 systemd 服务时，给 `join` 和 `install agent` 传入相同的 `--state-file /etc/frpp/agent.json`。

| 环境变量 / 命令行参数 | 默认值 | 说明 |
| --- | --- | --- |
| `AGENT_ID` / `--id` (`-i`) | 空 | 节点唯一 ID；通常由 `frp-panel join` 自动写入 `agent.json` |
| `AGENT_SECRET` / `--secret` (`-s`) | 空 | 节点通信密钥 |
| `AGENT_API_URL` / `--api-url` | 空 | Master API 地址（支持 `http://`、`https://`） |
| `AGENT_RPC_URL` / `--rpc-url` | 空 | Master RPC 地址（支持 `grpc://`、`ws://`、`wss://`） |
| `AGENT_TLS_RPC` | `true` | RPC 连接是否启用 TLS |
| `AGENT_TLS_INSECURE_SKIP_VERIFY` | `false` | RPC TLS 是否跳过自签证书校验 |
| `AGENT_EPHEMERAL` / `--ephemeral` | `false` | 设为 `true` 时，临时节点在离线 5 分钟后自动隐藏 |
| `--join-token` (`-j`) | 空 | 配合控制台生成的 Join Token 首次自动创建并绑定节点 |
| `AGENT_STATE_FILE` / `--state-file` | 用户配置目录下 `frpp/agent.json`（Linux 上通常为 `~/.config/frpp/agent.json`） | 节点持久化凭据路径。手动安装系统服务时可指定 `/etc/frpp/agent.json` |

## 节点功能开关（Features）

可根据宿主机安全边界关闭不希望开放的控制能力：

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `AGENT_FEATURES_ENABLE_FUNCTIONS` | `true` | 是否允许该节点运行 Worker (`workerd`) 函数 |
| `AGENT_FEATURES_ENABLE_REMOTE_SHELL` | `true` | 是否允许控制台「运维 → 调试」打开远程 PTY 终端 |
| `AGENT_FEATURES_ENABLE_REMOTE_DIAL` | `true` | 是否允许通过 `frp-panel dial` 经控制面拨号访问节点本地网络 |

## WireGuard TUN 模式

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `APP_USE_GVISOR_NET` | `false` | 默认使用系统内核 TUN（System TUN）；在无 `/dev/net/tun` 或无 `NET_ADMIN` 权限的受限容器环境中可设为 `true` 切入 gVisor 用户态转发（注意 gVisor 不路由宿主机及子网常规 IP 流量） |

## Workerd 运行时配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `AGENT_WORKER_WORKERD_BINARY_PATH` | 空 | 手动指定节点本地已存在的 `workerd` 可执行文件路径 |
| `AGENT_WORKER_WORKERD_WORK_DIR` | `/tmp/frpp-v02/agent/workerd` | Worker 运行与配置工作目录 |
| `AGENT_WORKER_WORKERD_DOWNLOAD_URL_USE_PROXY` | `true` | 控制台安装 `workerd` 时是否应用代理前缀 |
| `AGENT_WORKER_WORKERD_DOWNLOAD_URL_LINUX_ARM64` | v1.20250505.0 arm64 官方包地址 | Linux ARM64 下载源覆写 |
| `AGENT_WORKER_WORKERD_DOWNLOAD_URL_LINUX_X86_64` | v1.20250505.0 x86_64 官方包地址 | Linux x86_64 下载源覆写 |
