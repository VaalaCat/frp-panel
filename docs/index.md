---
layout: home

hero:
  title: 在一个控制台里管理穿透、组网与节点函数
  tagline: frp-panel 提供统一控制台来管理内网穿透（frp）、WireGuard 设备组网与节点上的 JavaScript Worker 函数，配置集中下发、状态一目了然。
  installCommand: frp-panel master
  actions:
    - text: 开始使用
      link: /v2/getting-started/quickstart
    - text: 了解用途与准备
      link: /v2/getting-started/overview

features:
  - title: 把内网网站或端口发布到公网
    details: 在控制台为公网入口和内网主机配置转发规则，几步就能用域名或公网端口访问内网 Web、SSH 等服务，也支持仅对授权节点开放的 STCP 私有访问。
    link: /v2/guides/services
  - title: 把多台主机和移动设备连成私有网
    details: 创建 WireGuard 虚拟网络后自动建立连接，在直连受阻时通过中继节点或 WebSocket 转发，并支持导出手机配置和打通设备背后的内网网段。
    link: /v2/guides/wireguard
  - title: 在节点上运行轻量 JavaScript 函数
    details: 在控制台编写兼容 Cloudflare Workers 的 fetch 函数，下发到指定节点上的 workerd 进程运行，并直接绑定公网 HTTP 或 TCP 入口对外提供服务。
    link: /v2/guides/workers
---

# frp-panel

<!-- site-home-body -->

<div class="home-reading-grid">
<div class="home-reading-col">

## 怎么开始

先准备一台节点与浏览器可访问的主机运行控制台（需要面向公网发布服务时使用公网服务器），再把要提供或访问服务的机器接入进来（完整获取二进制、Docker 与系统服务步骤见 [安装控制台与节点](/v2/getting-started/install)）：

```bash
# 1. 在公网服务器启动控制台（默认 Web 端口 9881，控制端口 9882）
frp-panel master

# 2. 登录控制台，在「节点」页生成加入命令并在目标机器执行
frp-panel join -j <join-token> --api-url http://<master-host>:9881

# 3. 启动节点守护进程（也可安装为系统服务开机自启）
frp-panel agent
```

</div>
<div class="home-reading-col">

## 按用途找教程

- **还不知道适不适合自己**：看 [项目用途与准备](/v2/getting-started/overview) 与 [接入第一台设备](/v2/getting-started/quickstart)
- **想从公网访问内网网站或端口**：看 [把内网网站发布到公网](/v2/guides/services)、[开放 TCP/UDP 端口](/v2/guides/ports) 或 [配置 STCP 私有访问](/v2/guides/private-access)
- **想把几台设备连进同一个内网**：看 [连接两台设备](/v2/guides/wireguard)、[接入手机与原生客户端](/v2/guides/wireguard-clients) 或 [访问对端内网子网](/v2/guides/subnets)
- **想在节点跑 JavaScript 接口**：看 [部署第一个 Worker 函数](/v2/guides/workers)
- **需要查看参数或从旧版迁移**：看 [配置说明](/v2/configuration/overview)、[CLI 命令参考](/v2/reference/cli) 或 [从 v1 升级与迁移](/v2/getting-started/migration)

</div>
</div>
