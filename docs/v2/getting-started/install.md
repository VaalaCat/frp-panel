# 安装控制台与节点

照着这页做完，你会在服务器上准备好当前版本的 `frp-panel` 程序、配置目录，并了解如何安装为系统服务或使用 Docker 运行。

## 准备条件

- Linux / macOS / Windows 主机（以下示例以 Linux `amd64` 为主，`arm64` 请把文件名改为对应架构，Windows 请使用 `.exe`）。
- 如果要注册为系统服务，Linux / macOS 需要 `sudo` 权限，Windows 需要管理员 PowerShell。

## 方式一：获取二进制程序（推荐）

`frp-panel` 使用同一个二进制文件承载控制台（`master`）与节点（`agent`）。

> [!NOTE]
> 本页使用包含 `agent`、`join` 与 `master` 子命令的当前程序；仓库早期根目录里的一键安装脚本仅面向早期独立 client/server 版本，不适用于本页流程。

### 1. 下载或构建可执行文件并核验子命令

在 [GitHub Releases](https://github.com/VaalaCat/frp-panel/releases) 查看并下载对应你系统与 CPU 架构的构建包（也可按你的目标版本标签替换下载链接）：

```bash
# Linux amd64 下载示例（arm64 请将 amd64 替换为 arm64）
curl -fsSL -o frp-panel \
  https://github.com/VaalaCat/frp-panel/releases/latest/download/frp-panel-linux-amd64
chmod +x frp-panel
sudo mv frp-panel /usr/local/bin/frp-panel

# 核验版本与可用子命令
frp-panel version
frp-panel --help
```

请确认 `frp-panel --help` 的子命令列表里包含 `agent`、`join`、`master`、`install` 和 `dial`。如果下到的构建版本不包含 `agent` / `join`，请核对目标 Release 标签，或直接在当前代码库目录执行源码构建（先构建前端静态资源再构建二进制）：

```bash
pnpm --dir www install && pnpm --dir www build
go build -o frp-panel ./cmd/frpp
sudo mv frp-panel /usr/local/bin/frp-panel
```

### 2. 安装为系统服务（systemd / Windows 服务）

程序内置了 `install` / `uninstall` / `start` / `stop` / `restart` 子命令，必须显式指明角色 `master` 或 `agent`：

```bash
# 在控制端服务器安装并启动 Master 服务（服务名：frpp-master-v02）
sudo frp-panel install master
sudo frp-panel start master
```

在工作节点上安装 Agent 服务时，可以复制控制台生成的 **安装为服务** 命令。CLI 会校验连接配置，再把凭据和地址原子写入 Agent 的环境文件。Linux 和 macOS 默认使用 `/etc/frpp-v02/agent.env`，Windows 默认使用 `%ProgramData%\frpp-agent-v02\.env`。同名服务可以重新安装，服务定义只保存环境文件的绝对路径。

在 Linux 上手动安装 systemd 服务时，给 `join` 和 `install agent` 传入相同的 `--state-file /etc/frpp/agent.json`。`join` 将凭据写入该文件，服务以 `root` 运行时从同一个文件读取凭据。

```bash
# 先以固定全局路径完成首次接入，再将该路径传给系统服务（服务名：frpp-agent-v02）
sudo frp-panel join \
  --state-file /etc/frpp/agent.json \
  -j <join-token> \
  --api-url http://<master-host>:9881
sudo frp-panel install agent --state-file /etc/frpp/agent.json
sudo frp-panel start agent
```

> [!TIP]
> 在控制台 **节点** 页面创建节点后，打开 **接入与凭据** 页签并选择 **安装为服务**、操作系统和架构，即可直接复制包含下载链接、环境变量与系统服务注册的完整命令。

### 3. 默认文件位置与端口

配置优先级从高到低为显式命令行参数、进程环境变量、当前工作目录 `.env`、`/etc/frpp-v02/.env`、内置默认值。传入 `--env-file <路径>` 时只加载指定文件，文件不存在或解析失败时命令报错。可以在 `install agent` 和 `install master` 中指定现成的环境文件，服务启动时会使用该文件的绝对路径。

Agent 连接只配置 `--api-url` 或 `AGENT_API_URL` 时，会从该地址推导同域的 WebSocket RPC，例如 `https://panel.example.com/prefix` 对应 `wss://panel.example.com/prefix/api/v2/wsgrpc`。HTTP 地址对应 `ws://`，两个地址均未配置时仍使用本地 gRPC 默认值。面板对 HTTPS 默认选 WSS 并校验证书，对 HTTP 默认推荐原生 gRPC TLS 并允许自签证书。

| 资源 | 默认位置或端口 | 对应环境变量 |
| --- | --- | --- |
| 环境变量文件 | `/etc/frpp-v02/.env`（安装服务时推荐放在此处） | — |
| SQLite 数据库 | `/data/frpp-v02/master.db`（目录不存在时尝试自动创建，无权限时回退到当前目录） | `DB_DSN` |
| Web 控制台与 API 端口 | `9881` | `MASTER_API_PORT` |
| 节点 gRPC 控制端口 | `9882` | `MASTER_RPC_PORT` |
| Master 系统服务名 | `frpp-master-v02` | — |
| Agent 系统服务名 | `frpp-agent-v02` | — |

常用系统服务命令：

```bash
# 查看状态与日志（Linux systemd）
sudo systemctl status frpp-master-v02
sudo journalctl -u frpp-agent-v02 -f

# 重启或卸载服务（卸载不会删除 /data/frpp-v02 数据目录）
sudo frp-panel restart master
sudo frp-panel uninstall agent
```

## 方式二：使用 Docker 运行

在使用镜像启动容器前，先确认所用镜像标签包含当前带 `agent` 与 `join` 子命令的构建：可以使用已核实包含 `agent` 的发布标签（先将下面占位符替换为真实标签），或者直接在当前代码仓库根目录用 `Dockerfile.standalone` 自建完整镜像后设置 `IMAGE=frp-panel:local`：

```bash
# 方式 A：从当前源码多阶段构建完整镜像（可选）
# docker build -f Dockerfile.standalone -t frp-panel:local .
# IMAGE=frp-panel:local

# 方式 B：使用已发布镜像标签（请先把占位符替换为已核实包含 agent 的真实标签）
IMAGE="vaalacat/frp-panel:REPLACE_WITH_VERIFIED_TAG"
docker run --rm "$IMAGE" --help
```

确认输出列表中包含 `master`、`agent` 与 `join` 后，再用同一镜像标签启动 Master 与 Agent。

### 启动控制台（Master）

先生成一个随机强密钥（不要在生产环境使用固定默认口令），再启动容器：

```bash
APP_GLOBAL_SECRET=$(openssl rand -hex 24)
echo "保存你的全局密钥（勿泄露）: $APP_GLOBAL_SECRET"

docker run -d \
  --name frpp-master-v02 \
  --restart unless-stopped \
  -p 9881:9881 \
  -p 9882:9882 \
  -v /data/frpp-v02:/data/frpp-v02 \
  -e MASTER_API_HOST=panel.example.com \
  -e MASTER_RPC_HOST=panel.example.com \
  -e APP_GLOBAL_SECRET="$APP_GLOBAL_SECRET" \
  "$IMAGE" master
```

### 启动节点（Agent）

节点常需监听映射端口或创建 WireGuard 虚拟网卡，在 Linux 上推荐使用 `--network host`。如果节点需要运行 WireGuard，请挂载 `/dev/net/tun` 并开启 `NET_ADMIN`；**同时挂载专用持久化目录并显式传入 `--state-file`**，这样容器重建或升级镜像时不会丢失节点身份、重复注册新节点：

```bash
sudo mkdir -p /etc/frpp-v02-agent

docker run -d \
  --name frpp-agent-v02 \
  --restart unless-stopped \
  --network host \
  --cap-add NET_ADMIN \
  --device /dev/net/tun \
  -v /etc/frpp-v02-agent:/data/agent \
  "$IMAGE" \
  agent \
  --state-file /data/agent/agent.json \
  --join-token <join-token> \
  --api-url http://<master-host>:9881 \
  --rpc-url grpc://<master-host>:9882 \
  --tls-insecure-skip-verify
```

> [!NOTE]
> **无 `/dev/net/tun` 或无特权容器环境**：不启用 WireGuard 时可以去掉 `--cap-add NET_ADMIN` 和 `--device /dev/net/tun`；如果必须在受限容器里运行 WireGuard，可添加 `-e APP_USE_GVISOR_NET=true` 使用用户态转发（注意 gVisor 模式不支持将宿主机及子网常规 IP 流量路由出虚拟网）。

### 在 Kubernetes 中作为 sidecar 运行节点

在控制台打开「节点 → 加入节点」，选择 **Kubernetes** 和 **长期**，填写令牌用途、兼容镜像，以及 Pod 能访问的 Master API 和 RPC 地址。生成并复制 YAML，将这个容器列表项追加到 Deployment 的 `spec.template.spec.containers`，与应用容器并列。令牌以明文写在清单的 `FRPP_TOKEN` 中。

- **固定节点：** 填写一个名字（如 `prod-api-sidecar`），不勾选「临时节点」，并给这个逻辑实例使用单副本 Deployment。生成的 `AGENT_NAME` 让新 Pod 不用挂载身份卷也能接回原节点，继续使用之前在控制台配置的隧道。滚动更新期间新旧 Pod 短时重叠时，后连接的 Pod 接管节点身份。不要为多个长期并行的副本填写同一个节点名。
- **无状态多副本：** 节点名留空，勾选「临时节点」，片段会写入 `AGENT_EPHEMERAL: "true"` 对应的环境变量。各 Pod 分别加入。节点离线 5 分钟后从列表隐藏；离线超过 1 小时且没有绑定资源时，下次清理扫描才会删除记录。

在「设置 → API 令牌」可以撤销长期令牌。已加入的节点不受影响；之后没有本地身份的新 Pod 无法再用该令牌加入。

## 放在 Nginx / Caddy 反向代理后面

当控制台通过 HTTPS 域名（如 `https://panel.example.com`）对外提供服务时，请将 HTTP 与 WebSocket 升级头（控制台实时日志、远程终端 PTY 及 `ws`/`wss` 节点连接依赖 WebSocket）一并反代到本机 `9881` 端口：

```nginx
location / {
    proxy_pass http://127.0.0.1:9881;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
}
```

并在控制台环境变量（`/etc/frpp-v02/.env` 或容器参数）中同步设置对外访问信息：

```ini
MASTER_API_SCHEME=https
MASTER_API_HOST=panel.example.com
APP_COOKIE_SECURE=true
```

这样控制台生成的节点接入地址和登录 Cookie 才会与外部 HTTPS 域名保持一致。如果不想单独开放 `9882` 端口，节点连接地址也可以选用 `wss://panel.example.com/api/v2/wsgrpc`。

## 常见问题

- **启动 `master` 报错无法写入 `/data/frpp-v02/master.db`**：当前用户对 `/data` 缺少写权限。请先执行 `sudo mkdir -p /data/frpp-v02 && sudo chown $USER /data/frpp-v02`，或设置 `DB_DSN` 到有写权限的路径。
- **执行 `frp-panel install` 时提示 `specify master or agent as the service role`**：必须在 `install` 后显式写出 `master` 或 `agent`（例如 `frp-panel install agent ...`）。

## 下一步

程序安装完成后，前往 [接入第一台设备](/v2/getting-started/quickstart) 启动控制台并让第一台节点显示为「在线」。
