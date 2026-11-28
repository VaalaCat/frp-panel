# Master 控制面配置

Master 负责存储所有节点、服务、网关、连接器、WireGuard 网络与 Worker 配置（SQLite / MySQL），向在线节点下发配置并聚合在线状态、运行日志与统计信息，同时提供 Web 控制台与 `/api/v2/*` HTTP/WS 接口。

> [!TIP]
> 生产部署前请优先确认两项：**至少填写正确的 `MASTER_RPC_HOST` 与 `MASTER_API_HOST`**（让外部节点能正确拼出控制面地址），以及**把 `APP_GLOBAL_SECRET` 替换为独立生成的强随机字符串**。

## 监听与对外地址

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `MASTER_API_PORT` | `9881` | Web 控制台、HTTP `/api/v2/*` 与 WS 监听端口 |
| `MASTER_API_HOST` | 空 | 反向代理或公网访问的域名/IP，用于控制台生成节点接入命令 |
| `MASTER_API_SCHEME` | `http` | 对外协议方案（经 HTTPS 反向代理对外提供服务时设为 `https`） |
| `MASTER_RPC_HOST` | `127.0.0.1` | 告知节点连入的控制面 gRPC 地址（务必改为节点可达的 IP 或域名） |
| `MASTER_RPC_PORT` | `9882` | 控制面 gRPC 端口 |
| `MASTER_CACHE_SIZE` | `10` | 内存缓存大小（MiB） |

## 数据库与安全认证

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `DB_TYPE` | `sqlite3` | 数据库引擎（支持 `sqlite3`、`mysql`） |
| `DB_DSN` | `/data/frpp-v02/master.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)` | SQLite 文件路径或 MySQL DSN |
| `APP_GLOBAL_SECRET` | `frp-panel` | 用于签名会话与派生凭据的全局密钥；**部署前务必生成高强度随机值覆盖**（例如 `openssl rand -hex 24`） |
| `APP_ENABLE_REGISTER` | `false` | 默认仅允许首个管理员注册；如需开放多用户自行注册请显式设为 `true` |
| `APP_COOKIE_NAME` | `frpp-v02-cookie` | 会话认证 Cookie 名称 |
| `APP_COOKIE_AGE` | `86400` | Cookie 有效期（秒，默认 1 天） |
| `APP_COOKIE_PATH` | `/` | Cookie 作用域路径 |
| `APP_COOKIE_DOMAIN` | 空 | Cookie 域名 |
| `APP_COOKIE_SECURE` | `false` | 使用 HTTPS 访问控制台时建议开启 `true` |
| `APP_COOKIE_HTTP_ONLY` | `true` | 禁止前端 JS 直接读取认证 Cookie |
| `APP_GITHUB_PROXY_URL` | `https://ghfast.top/` | 下载远程组件或在线升级使用的 GitHub 代理前缀 |

## 日志统计库

`DB_TYPE` 和 `DB_DSN` 指定核心库。Master 将 FRP 流量和 WireGuard 路由变更历史写入独立的日志统计库。两库支持 `sqlite3`、`mysql` 和 `postgres`。

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `DB_LOGDB_TYPE` | 空 | 仅配置统计 DSN 时沿用核心库驱动。两项均留空时使用 SQLite |
| `DB_LOGDB_DSN` | 空 | SQLite 可自动派生路径。选择 MySQL 或 PostgreSQL 时填写预建的独立数据库 DSN |

磁盘 SQLite 核心库默认在同目录生成统计文件，去掉核心文件的扩展名后加上 `-log.db`，并沿用原 DSN 的查询参数。默认文件为 `/data/frpp-v02/master-log.db`。MySQL 或 PostgreSQL 核心库在两项统计配置均留空时，也使用这个本地 SQLite 文件，并启用 WAL 和外键检查。容器部署应给本 Master 挂载专用持久卷，包含默认的 `/data/frpp-v02` 或自定义 SQLite 文件目录。

下面的配置将统计文件放在专用卷。

```dotenv
DB_LOGDB_TYPE=sqlite3
DB_LOGDB_DSN=/data/frpp-stats/master-log.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)
```

同一实例的多个 Master 若要共享统计，将它们指向同一个预建的服务型统计库。统计库可以与核心库共用数据库服务器，数据库名必须独立。

```dotenv
DB_TYPE=mysql
DB_DSN=frpp:password@tcp(db.example.com:3306)/frpp?parseTime=true
DB_LOGDB_TYPE=mysql
DB_LOGDB_DSN=frpp:password@tcp(db.example.com:3306)/frpp_log?parseTime=true
```

从单库升级后，旧流量和路由事件表原地封存，新统计库从空库开始累计。在线且仍持有计数器的 Agent 可以重报最近 7 个节点自然日的数据。7 天是上报窗口，30 天流量图会暂时缺少之前的历史。旧 WireGuard 路由事件也留在核心库的归档表中。

若需保留连续历史，先停写，在统计库建表且仍为空时离线复制流量表和事件表的完整字段，保留事件 ID 并校准目标自增序列。恢复写入前核对两边的行数、每用户每日双向流量和每网络事件数。

## 日志与调试

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `LOGGER_DEFAULT_LOGGER_LEVEL` | `info` | `frp-panel` 内部日志级别 |
| `LOGGER_FRP_LOGGER_LEVEL` | `info` | 内嵌 FRP 组件日志级别 |
| `LOGGER_HISTORY_DIR` | 空 | 节点历史日志持久化目录 |
| `LOGGER_HISTORY_MAX_MB` | `64` | 历史日志保留上限（MiB） |
| `IS_DEBUG` | `false` | 开启详细调试输出 |
| `DEBUG_PROFILER_ENABLED` | `false` | 是否开启 Go pprof 性能剖析服务 |
| `DEBUG_PROFILER_PORT` | `6961` | pprof 端口 |
| `HTTP_PROXY` | 空 | 控制面外发请求的代理地址 |
