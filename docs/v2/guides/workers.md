# 部署第一个 Worker 函数

完成本教程后，你可以把一段轻量 JavaScript 代码部署到运行中的节点上，并通过网关把它发布成一个可公网访问的 HTTP API 接口。

## 适用场景与前提

`frp-panel` 内置基于 `workerd` 的边缘函数运行时，适合托管无状态轻量 HTTP 接口、Webhook 接收器、健康检查或简单自定义响应，无需额外搭建容器或 Node.js 进程。

开始前请确认：

1. **至少一台部署目标节点在线**（参考[安装部署](../getting-started/install)与[快速开始](../getting-started/quickstart)）。
   - 如果需要直接用控制台自动安装运行时，该目标节点目前需为 **Linux（`amd64` 或 `arm64`）**。其他系统或无法直连 GitHub 的环境，可手动准备 `workerd` 二进制并放到 `PATH` / 工作目录，或通过 `AGENT_WORKER_WORKERD_BINARY_PATH` 指定路径。
   - 请确认节点环境变量没有关闭函数功能（`AGENT_FEATURES_ENABLE_FUNCTIONS` 默认为 `true`）。
2. **如需公网访问，至少准备一台带 HTTP 监听的在线网关**（参考[把内网网站发布到公网](./services)中的网关准备步骤，例如公网网关 `gw-public` 已开启 `8080` HTTP 端口且测试域名 `api.example.com` 已解析到 `203.0.113.10`）。

> [!NOTE]
> 在控制台中首次创建或部署 Worker 时，**不会**自动后台下载 `workerd`。如果目标节点尚未安装 `workerd`，部署步骤会提示缺失运行时；按下面第二步在控制台触发安装后重新部署即可。

## 第一步：创建 Worker 并写入最小代码

1. 在控制台左侧导航栏「应用」分组下打开 **Worker**，点击 **创建**。
2. 填写 **名称**（例如 `hello-worker`），在 **节点** 选择框中勾选要部署到的目标节点（如 `node-home`）。
3. 确认入口文件保持默认 `entry.js`，将代码编辑区内容替换为下面的最小 ES Module HTTP 函数：

```js
export default {
  async fetch(req, env) {
    const url = new URL(req.url);
    return Response.json({
      ok: true,
      method: req.method,
      path: url.pathname,
      time: new Date().toISOString(),
    });
  },
};
```

4. 点击 **创建并部署**。

![Worker 编辑器与部署视图](/images/v2/workers/zh-worker.png)

*Worker 详情页可编辑代码、查看各部署节点的运行状态，并发布对外服务入口*

## 第二步：确认 `workerd` 运行时并完成部署

创建后进入该 Worker 的 **详情** 页，在 **部署节点** 列表里观察目标节点 `node-home` 的状态：

- **情况 A（节点已有 `workerd`）**：状态很快变为 **运行**，可直接跳到第三步发布公网入口。
- **情况 B（节点未安装 `workerd`）**：状态显示 **部署失败**，通常会提示找不到 `workerd` 可执行文件。在对应节点行操作中点击 **安装 workerd**（Linux `amd64`/`arm64` 节点可留空使用节点默认下载源，无法直连时可填入可达的 **workerd 下载地址（可选）**），等待控制台提示安装完成后，点击 **重新部署**，直到状态变为 **运行**。

> [!WARNING]
> **更新代码与重新部署时注意**：每次更新并重新部署 Worker 代码时，节点会停止该 Worker 的旧 `workerd` 进程并启动新实例，因此这个 Worker 本身会短暂重启，**不是零中断热替换**；节点上的其他隧道和其他 Worker 不受影响。

## 第三步：发布公网 HTTP 服务

Worker 在节点内部通过本地 Unix Socket 运行；要让外部直接访问它，还需要在面板中为它绑定一条服务入口。

1. 在该 Worker 详情页找到 **已发布服务** 区域，点击 **发布服务**（对话框标题为 **发布 Worker 服务**）。
2. 填写发布信息：
   - **接入网关**：选择公网网关 `gw-public`
   - **节点**：选择已部署运行该 Worker 的 `node-home`（注：同一个 Worker 在同一节点与同一网关下最多支持发布一条服务）
   - **协议**：选择 **HTTP**（Worker 服务发布支持 **HTTP** 和 **TCP**）
   - **访问地址**：填写绑定域名与网关端口，例如 `http://api.example.com:8080`
3. 点击确认创建。发布完成后，该服务会出现在 **已发布服务** 与左侧 **服务** 列表中。

> [!TIP]
> 如果你选择 **TCP** 协议发布，则把 **访问地址** 设为公网端口（例如 `tcp://203.0.113.10:18080`），适合脚本或自定义客户端直接按端口调用。

## 第四步：测试调用并核对预期返回

在外部终端执行：

```bash
curl -i http://api.example.com:8080/ping
```

预期返回 `HTTP/1.1 200 OK` 及类似如下 JSON 响应体：

```json
{"ok":true,"method":"GET","path":"/ping","time":"2026-11-15T12:00:00.000Z"}
```

如果域名仍在解析中，同样可以先用 `Host` 头直连网关验证：

```bash
curl -i -H "Host: api.example.com" http://203.0.113.10:8080/ping
```

## 常见问题排查

- **点击“安装 workerd”失败**：确认目标节点系统为 Linux `amd64` 或 `arm64`，且节点能访问默认下载源（受限网络请在安装对话框填写可达镜像 URL，或手动放置 `workerd` 并通过 `AGENT_WORKER_WORKERD_BINARY_PATH` 指定路径后重新部署）。
- **代码更新后返回值没变化**：编辑器修改后需先保存再点击 **重新部署**——**重新部署** 使用的是已保存的版本，不包含未保存草稿。
- **发布服务时提示节点或端口不可用**：确认目标节点已经在该 Worker 的 **部署节点** 列表中、所选网关已启用 HTTP 监听端口，且同一个 `(Worker, 节点, 网关)` 组合尚未创建过服务。
- **需要查看 Worker 输出或报错信息**：可在控制台打开 **运维 → 调试**，切换对应节点查看实时日志中的 Worker 运行记录。
