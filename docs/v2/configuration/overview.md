# 配置总览与加载顺序

`frp-panel` 统一通过命令行参数、环境变量、`.env` 文件以及节点本地状态文件配置 Master 和 Agent 节点。如非自定义路径，程序默认使用独立目录与端口，不会与早期的 v1 部署目录发生冲突。

> [!TIP]
> 如果你是第一次部署，通常不需要逐项手动配置全部参数——先按 [安装部署](../getting-started/install) 启动 Master，再按 [快速开始](../getting-started/quickstart) 使用控制台生成的命令接入节点即可。需要反向代理、固定 `.env` 或精细调优时再查阅本节与 [Master 控制面配置](./master)、[Agent 节点配置](./agent)。

## 配置生效优先级

当同一项参数出现在多个位置时，优先级从高到低依次为：

1. **命令行参数（CLI Flags）**：例如 `frp-panel agent --api-url ... --join-token ...`。
2. **进程环境变量与 `.env` 文件**：程序默认检查 `/etc/frpp-v02/.env`（或当前工作目录环境变量）。
3. **持久化 Agent 状态文件**：由 `frp-panel join` 写入的 `agent.json`（仅节点运行时读取 `agent_id`、`secret`、`api_url`、`rpc_url`、`tls_rpc`、`tls_insecure_skip_verify`）。
4. **程序内置默认值**：例如 `9881`（HTTP/WebUI）、`9882`（gRPC）与 `/data/frpp-v02/master.db`。

## 默认端口与路径清单

| 类别 | 默认值 | 对应参数 / 说明 |
| --- | --- | --- |
| HTTP / Web 控制台端口 | `9881` | `MASTER_API_PORT` |
| Master gRPC 控制端口 | `9882` | `MASTER_RPC_PORT` |
| SQLite 数据库路径 | `/data/frpp-v02/master.db` | `DB_DSN`（默认启用 WAL 与外键） |
| 服务默认 `.env` 路径 | `/etc/frpp-v02/.env` | 安装为系统服务或手动放置 `.env` 时的默认读取路径 |
| 节点状态文件默认路径 | `<系统配置目录>/frpp/agent.json` | `--state-file` 或 `AGENT_STATE_FILE` 可覆盖 |
| 认证 Cookie 名称 | `frpp-v02-cookie` | `APP_COOKIE_NAME` |
| systemd 服务名 | `frpp-master-v02` / `frpp-agent-v02` | `frp-panel install [master\|agent]` |
| WireGuard TUN 模式 | `false`（使用系统内核 TUN） | `APP_USE_GVISOR_NET` |

## 反向代理配置（Nginx / Caddy）

将 Master 部署在反向代理与 TLS 证书后面时，需要同时转发普通 HTTP 请求与 WebSocket 连接（控制台实时日志、远程终端 PTY 及部分节点控制通信依赖 `Upgrade` 协议升级）。

Nginx 参考片段：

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

并在 Master 的环境配置中同步告知外部域名与协议：

```ini
MASTER_API_SCHEME=https
MASTER_API_HOST=panel.example.com
APP_COOKIE_SECURE=true
```
