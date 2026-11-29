# 接入第一台设备

做完这页，你会启动控制台、注册第一个管理员账号，并把第一台机器作为节点连入控制台，在页面上看到它的状态变成「在线」。

## 需要准备什么

1. 已在主机上安装或准备好 `frp-panel`（见 [安装控制台与节点](/v2/getting-started/install)）。
2. 控制端主机的防火墙已放行 TCP `9881`（Web 控制台）与 TCP `9882`（节点 gRPC 控制端口）。
3. 至少一台待接入的机器（可以是运行控制台的同一台主机，也可以是另一台 Linux / macOS / Windows 设备）。

## 第一步：启动控制台并注册管理员

在控制端主机上，先创建配置与数据目录（如果后续用当前普通用户在前台试跑 `frp-panel master`，需同时把新建的 `/data/frpp-v02` 目录属主设为当前用户，避免普通用户无写权限；或者直接按[安装文档](/v2/getting-started/install)注册系统服务），再生成随机全局密钥并写入 `/etc/frpp-v02/.env`（把下面示例里的 `203.0.113.10` 换成节点实际能访问的控制端 IP 或域名）：

```bash
sudo mkdir -p /etc/frpp-v02 /data/frpp-v02
sudo chown "$USER" /data/frpp-v02
APP_GLOBAL_SECRET=$(openssl rand -hex 24)
cat <<EOF | sudo tee /etc/frpp-v02/.env
MASTER_API_HOST=203.0.113.10
MASTER_RPC_HOST=203.0.113.10
APP_GLOBAL_SECRET=${APP_GLOBAL_SECRET}
EOF
```

先在前台运行控制台方便观察启动日志（测试通过后可按 [安装文档](/v2/getting-started/install) 改用 `frp-panel install master` 作为系统服务运行）：

```bash
frp-panel master
```

在浏览器打开 `http://203.0.113.10:9881`：

1. 点击注册入口，自己设定用户名、邮箱与高强度管理员密码创建首个管理员账号（`APP_ENABLE_REGISTER` 默认为 `false`，但系统允许在尚无任何用户时创建第一个管理员）。
2. 注册并登录后进入 **概览** 页，确认底部的 **节点接入地址** 中显示正确的 `API` 与 `RPC` 地址。

## 第二步：在控制台生成加入命令

在控制台左侧边栏进入 **网络 → 节点**：

1. 点击右上角 **加入节点**。
2. 在弹窗中核对：
   - **操作系统**：选择目标机器的系统（`Linux` / `macOS` / `Windows`）。
   - **Master API 地址** 与 **Master RPC 地址**：确保目标机器可以连到（例如 `http://203.0.113.10:9881` 与 `grpc://203.0.113.10:9882`；如果前面挂了 HTTPS 反向代理且不想开 `9882`，RPC 地址可改为 `wss://panel.example.com/api/v2/wsgrpc`）。
   - **二进制文件路径**：如果目标机器已把 `frp-panel` 放进系统 `PATH`，可填 `frp-panel`（Windows 保持 `.\frp-panel.exe` 或绝对路径）。
3. 点击 **生成加入命令**，展开并复制命令中的 `-j <join-token>` 与连接地址（或者在 **节点 → 创建节点 → 接入与凭据** 页签里直接选用 **安装为服务** 方式复制完整脚本）。

> [!TIP]
> 如果你想先自定义节点名称（如 `home-nas`）并直接生成包含系统服务安装脚本的命令，推荐点击 **节点 → 创建节点**，创建后进入 **接入与凭据** 页签切换到 **安装为服务**。

## 第三步：在目标机器接入并启动节点

根据你打算**前台试跑**还是**长期作为系统服务后台运行**，任选以下一种方式即可（注意保持身份文件 `agent.json` 归属一致）：

### 方式 A：先在前台终端测试接入

使用当前登录用户直接完成一次接入并启动进程：

```bash
# 1. 注册并将身份保存到当前用户配置目录下的 frpp/agent.json
frp-panel join \
  -j <你的-join-token> \
  --api-url http://203.0.113.10:9881 \
  --rpc-url grpc://203.0.113.10:9882 \
  --tls-insecure-skip-verify

# 2. 启动节点（后续再次前台运行只需执行这一行，不需要再传 join token）
frp-panel agent
```

### 方式 B：作为系统服务后台运行（推荐生产使用）

控制台 **节点 → 接入与凭据 → 安装为服务** 生成的命令会将 `AGENT_ID` 和 `AGENT_SECRET` 写入 Agent 环境文件，Linux 和 macOS 使用 `/etc/frpp-v02/agent.env`，Windows 使用 `%ProgramData%\frpp-agent-v02\.env`。

> [!IMPORTANT]
> 手动安装 systemd 服务时，给 `join` 和 `install agent` 传入相同的 `--state-file /etc/frpp/agent.json`。省略 `--state-file` 时，普通用户执行 `join` 会写入自己的 `~/.config/frpp/agent.json`，以 `root` 运行的服务默认读取 `/root/.config/frpp/agent.json`。

```bash
# 将凭据写入系统服务使用的同一个文件
sudo frp-panel join \
  --state-file /etc/frpp/agent.json \
  -j <你的-join-token> \
  --api-url http://203.0.113.10:9881 \
  --rpc-url grpc://203.0.113.10:9882 \
  --tls-insecure-skip-verify

sudo frp-panel install agent --state-file /etc/frpp/agent.json
sudo frp-panel start agent
```

## 怎么确认成功

1. 终端（或 `sudo journalctl -u frpp-agent-v02 -f`）日志看到节点连接 Master 成功，没有持续重试报错。
2. 回到控制台 **网络 → 节点** 列表，能看到这台机器，**当前连接** 状态显示为绿色 **在线**。
3. 点开节点名称进入 **节点详情**，可以看到它的程序版本、运行平台、连接来源地址和控制请求延迟。

## 常见问题

- **节点连不上 `grpc://...:9882`**：检查控制端主机防火墙 / 安全组是否放行了 TCP `9882`；或在加入弹窗里把 RPC 地址改成 `ws://<host>:9881/api/v2/wsgrpc`（HTTPS 反代场景用 `wss://.../api/v2/wsgrpc`），只走 HTTP 端口即可。
- **安装了系统服务后报错 `agent id and secret are required`**：常见原因是普通用户运行 `frp-panel join` 后，安装服务时省略了 `--state-file`，导致以 `root` 运行的服务找不到普通用户的 `~/.config/frpp/agent.json`。按上方「方式 B」给 `join` 和 `install agent` 传入相同的 `--state-file /etc/frpp/agent.json`。
- **提示 `saved agent belongs to a different Master`**：目标位置已存在另一套 Master 留下的 `agent.json`。确认不再需要旧连接后删除旧 `agent.json` 重试，或改用新的 `--state-file` 路径。

## 接下来去做什么

第一台节点在线后（如需发布公网服务，通常也会把公网服务器自己作为一个节点接入），按你的目标直接进入对应实战教程：

- **把内网网站或端口暴露到公网** → [把内网网站发布到公网](/v2/guides/services) · [转发 TCP / UDP 端口](/v2/guides/ports)
- **把两台及以上设备连进一个私有网络** → [用 WireGuard 连接两台设备](/v2/guides/wireguard)
- **在节点上运行 JavaScript 函数** → [部署第一个 Worker 函数](/v2/guides/workers)
