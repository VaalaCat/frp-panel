# FRP-Panel v0.2

在一个 Web 控制台里管理 frp 内网穿透、WireGuard 设备组网和节点上的 JavaScript Worker 函数。

[文档](https://vaala.cat/frp-panel/) | [快速开始](https://vaala.cat/frp-panel/v2/getting-started/quickstart) | [Frp-panel Blog 开发记录](https://vaala.cat/posts/frp-panel-doc/) | [截图/视频展示](https://vaala.cat/frp-panel/screenshots) | QQ 群：830620423

> [WireGuard 多跳智能组网功能开发笔记](https://vaala.cat/posts/frp-panel-with-wireguard/) 点开有好玩的 Demo 哦！

中文文档 | [English](./README.md)

<div align="center">
<a href="https://trendshift.io/repositories/7147" target="_blank"><img src="https://trendshift.io/api/badge/repositories/7147" alt="VaalaCat%2Ffrp-panel | Trendshift" style="width: 250px; height: 55px;" width="250" height="55"/></a>
</div>


## 核心能力

- **frp 内网穿透**。把内网网站或 TCP／UDP 服务通过隧道发布到公网，在控制台配置和查看隧道状态。
- **WireGuard 设备组网**。把不同网络里的设备连进同一个加密网络，按需配置多跳中继和子网路由。
- **边缘 Worker 函数**。在指定节点运行 JavaScript 函数，按需通过 frp 网关发布为服务。
- **统一节点程序**。各台被管理的设备运行 `frp-panel agent`，通过控制台接入并按需启用功能。

## 架构概览

- **Master** 是控制面和配置中心，提供 Web 控制台与 HTTP API（默认 `9881`），通过 gRPC（默认 `9882`）向节点下发配置并接收状态。
- **Agent** 是运行在每台被管理设备上的统一节点程序，可按需运行网关（FRPS）、连接器（FRPC）、WireGuard 和 Worker。

## 社区与赞助

本项目完全开源，欢迎 Star、Issues、PR。
若 FRP-Panel 为您带来价值，欢迎赞助作者：

-  邮箱：me@vaala.cat

[NodeSupport](https://github.com/NodeSeekDev/NodeSupport) / [林枫云](https://www.dkdun.cn) 赞助了该项目

<div align="left">
  <a href="https://yxvm.com/">
    <img src="https://github.com/user-attachments/assets/0bd7087a-7994-4caf-a465-a428af19c5aa" width="300" />
  </a>
</div>
<div align="left">
  <a href="https://www.dkdun.cn">
    <img src="https://www.dkdun.cn/themes/web/www/upload/local68c2dbb2ab148.png" width="300" />
  </a>
</div>

## 项目状态

[![Star History](https://api.star-history.com/svg?repos=vaalacat/frp-panel&type=Date)](https://www.star-history.com/#vaalacat/frp-panel&Date)

---

已有 v1 部署可参阅[从 v1 升级与数据库迁移](https://vaala.cat/frp-panel/v2/getting-started/migration)，也可以查阅[旧版 v1 文档](https://vaala.cat/frp-panel/quick-start)。
