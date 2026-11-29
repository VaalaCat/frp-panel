# CLI 命令参考

`frp-panel` 单一可执行文件内置了控制端（`master`）、节点守护进程（`agent`）、节点接入（`join`）、远程拨号调试（`dial`）、系统服务管理（`install` 等）以及程序升级（`upgrade`）全部子命令。运行前可用 `frp-panel --help` 确认当前程序包含以下子命令。

## `master`

启动 Master 控制端（Web 控制台、HTTP API、gRPC 服务与数据库）：

```bash
frp-panel master
```

全部行为由 `MASTER_*`、`DB_*`、`APP_*`、`LOGGER_*` 环境变量或 `/etc/frpp-v02/.env` 控制；详情见 [Master 控制面配置](../configuration/master)（或在 [配置总览](../configuration/overview) 查看加载顺序）。

## `join`

使用控制台生成的 Join Token 向 Master 注册节点，并将凭据持久化写入状态文件（后续运行 `frp-panel agent` 即可自动读取该状态文件重连）：

```bash
frp-panel join -j <join-token> --api-url https://panel.example.com
```

常用参数：

- `-j`, `--join-token`：从控制台「节点 → 加入节点」生成的有效 Join Token。
- `--api-url`：Master HTTP/HTTPS 地址。
- `--rpc-url`：可选，覆盖默认探测到的 `grpc://` / `ws://` / `wss://` 控制地址。
- `--state-file`：凭据 JSON 文件路径，默认写入当前用户配置目录下的 `frpp/agent.json`。手动安装以 `root` 运行的系统服务时，给 `join` 和 `install agent` 传入相同的 `/etc/frpp/agent.json`。
- `--ephemeral`：注册为临时节点（离线 5 分钟后自动从节点视图隐藏）。

## `agent`

启动节点守护进程并连接 Master（按控制台配置运行网关 FRPS、连接器 FRPC、WireGuard、Worker、远程终端与 Dial）：

```bash
frp-panel agent
```

常用参数：

- `--state-file`：指定或覆盖读取的 `agent.json` 路径。
- `-j`, `--join-token`：启动时直接完成接入；若本地已有状态文件则复用已有身份。
- `-i`, `--id` 与 `-s`, `--secret`：手动指定节点 ID 与通信密钥。
- `--api-url`、`--rpc-url`：指定控制面连接入口。
- `--ephemeral`：以临时节点身份运行。

## `dial <agentID>`

经由控制面反连通道，从本机按需拨号访问在线节点可触及的任意 TCP / UDP 地址（支持本地监听端口或 `stdio` 模式）：

```bash
# 本地端口转发模式
frp-panel dial <agentID> --target 127.0.0.1:22 --listen 127.0.0.1:2222 --api https://panel.example.com --token <bearer-token>

# stdio 管道模式（省略 --listen）
frp-panel dial <agentID> --target 10.0.0.5:5432 --net tcp --api https://panel.example.com
```

可用参数：`--target`、`--net`、`--listen`、`--token`（未传时默认读取 `FRPP_TOKEN`）、`--api`。

## 系统服务管理

注册、启停与卸载系统服务时，`install` / `uninstall` / `start` / `stop` / `restart` 需显式指定角色 `master` 或 `agent`，分别对应服务名 `frpp-master-v02` 与 `frpp-agent-v02`。

控制台 **安装为服务** 命令将 `AGENT_ID` 和 `AGENT_SECRET` 写入 Agent 环境文件，Linux 和 macOS 使用 `/etc/frpp-v02/agent.env`，Windows 使用 `%ProgramData%\frpp-agent-v02\.env`。手动安装 systemd 服务时，在执行下方的 `install agent` 前，先用 `join --state-file /etc/frpp/agent.json` 写入凭据。

```bash
# 角色后的运行参数会写入服务配置
sudo frp-panel install agent --state-file /etc/frpp/agent.json
sudo frp-panel start agent
sudo frp-panel restart agent
sudo frp-panel stop agent
sudo frp-panel uninstall agent
```

## `upgrade` 与 `version`

替换当前二进制并按指定服务名触发重启：

```bash
sudo frp-panel upgrade \
  --download-url https://releases.example.com/frp-panel-linux-amd64 \
  --service-name frpp-agent-v02
```

完整可用参数：

- `-v`, `--version`：目标版本标签，默认 `latest`（如果使用 GitHub Release 下载，请先核实目标 tag 确实对应包含 `agent` 子命令的当前版本）。
- `--download-url`：直接指定完整下载地址（最高优先级，忽略 GitHub 代理）。
- `--use-github-proxy` / `--github-proxy`：是否通过 GitHub 代理前缀加速下载。
- `--http-proxy`：下载用 HTTP/HTTPS 代理，默认读取 `HTTP_PROXY`。
- `--bin`：目标替换的可执行文件路径，默认当前正在运行的程序。
- `--no-backup`：替换前是否跳过 `.bak` 备份。
- `--service-name`：升级后重启的系统服务名；配合 `--restart-service=false` 可仅替换程序文件不立即重启。
- `--workdir`：后台升级任务锁与计划临时目录。
- `frp-panel upgrade status`：查看最近一次升级任务结果。
- `frp-panel version`：打印当前程序构建版本信息。
