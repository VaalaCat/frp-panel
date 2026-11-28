# 从旧版 (v1) 升级与数据库迁移

如果你之前部署过早期拆分为 `server` / `client` 模式的 **v1（`v0.1.x`）**，本页帮助你把原有节点、隧道与配置安全迁移到当前统一 `agent` 架构，并保留浏览器端本地 SQLite 转换工具。

当前架构使用独立默认端口（`9881`/`9882`）、独立配置路径（`/etc/frpp-v02/.env`）、独立数据库路径（`/data/frpp-v02/master.db`）、独立 Cookie（`frpp-v02-cookie`）与 systemd 服务名（`frpp-master-v02` / `frpp-agent-v02`），与 `v1` 默认值完全隔离。因此**无需原地覆盖旧服务**，推荐采用**并行部署 → 本地转换数据库 → 节点逐台接入 → 确认后下线旧版**的平滑切换流程。

## 意外升级到 v2 怎么办

如果 v2 Master 启动时提示检测到 v1（`v0.1.x`）数据库，它会停止启动，原库没有被修改。要继续升级，请用本页下方的工具转换 SQLite 副本，再让 v2 使用下载的新库。要立即恢复原服务，保留原来的数据卷和数据库配置，按部署方式回退：

- **Docker**：将镜像固定为 `vaalacat/frp-panel:v0.1.37` 并重新创建容器。使用 Compose 时，修改 `image` 后执行 `docker compose up -d`。
- **systemd**：将服务使用的程序换回 v0.1.37，再用原 Master 的服务名执行 `systemctl restart <服务名>`。用户级服务使用 `systemctl --user restart <服务名>`。
- **手动运行**：换回 v0.1.37 的程序，使用原配置重新启动 Master。

## 并行升级总流程

1. **保留现有 v1 运行不动**：找到旧版 Master 数据目录中的 `master.db`，先复制一份副本（不要直接覆盖或停止原进程）。
2. **在下方迁移工具中转换数据库**：工具完全在你的浏览器内存中通过 WebAssembly 运行 `sql.js`，**数据库与密钥不会上传到任何服务器**。
3. **在同一台或新主机部署新版 Master**：
   - 参考 [安装部署](./install) 下载当前版本二进制或运行新版 Docker 镜像。
   - 默认监听 `9881`（Web/API）与 `9882`（gRPC），系统服务名 `frpp-master-v02`，环境配置 `/etc/frpp-v02/.env`，数据库 `/data/frpp-v02/master.db`。
   - 将浏览器下载得到的迁移版 `master.db` 放入 `/data/frpp-v02/master.db` 后再启动新版 Master。
4. **节点逐步接入新版 Agent**：
   - 登录新版控制台 `http://<host>:9881` 核对迁移后的服务与记录。
   - 在各台机器按 [安装部署](./install) 与 [快速开始](./quickstart) 运行 `frp-panel join` / `frpp-agent-v02` 重新绑定节点（原有公网业务监听端口先避开互抢，逐步切流）。
5. **验证业务正常后下线旧版 v1**：停止并卸载旧版 `frpp-master`、`frpp-server` / `frpp-client` 服务与二进制。

> [!WARNING]
> **同一台主机并行运行注意事项**：`v1` 控制面使用 `9000` / `9001` 与 `/api/v1/*`，新版控制面使用 `9881` / `9882` 与 `/api/v2/*`，控制面本身不会撞端口；但在同机切换转发隧道时，需注意两边不要同时监听完全相同的公网业务端口（例如同时占着同一个 `:8080` 或 `:2222`）。

## 浏览器端 SQLite 迁移工具

选择旧版 `master.db` 副本即可预览待迁移的表记录与兼容性提示，并直接下载转换后的 SQLite 文件：

<SQLiteMigration locale="zh" />
