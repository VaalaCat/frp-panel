# FRP-Panel v0.2

Manage NAT traversal with frp, WireGuard mesh networking, and JavaScript Workers on your nodes from one web console.

[Documentation](https://vaala.cat/frp-panel/en/) · [Quickstart](https://vaala.cat/frp-panel/en/v2/getting-started/quickstart) · [Development Blog](https://vaala.cat/posts/frp-panel-doc/) · [Screenshots & Videos](https://vaala.cat/frp-panel/en/screenshots) · QQ Group: 830620423

> [WireGuard Multi-Hop Smart Networking Dev Notes](https://vaala.cat/posts/frp-panel-with-wireguard/) — includes a funny demo you can try.

English | [中文](./README_zh.md)

<div align="center">
  <a href="https://trendshift.io/repositories/7147" target="_blank">
    <img src="https://trendshift.io/api/badge/repositories/7147" alt="VaalaCat/frp-panel | Trendshift" width="250" height="55"/>
  </a>
</div>

## Capabilities

- **frp tunneling.** Publish an internal website or TCP/UDP service over a tunnel. Configure and monitor tunnels in the console.
- **WireGuard mesh networking.** Connect devices on different networks over an encrypted mesh with optional multi-hop relays and subnet routes.
- **Edge Worker functions.** Run JavaScript functions on selected nodes and publish them as services through an frp gateway when needed.
- **Unified node runtime.** Run `frp-panel agent` on each managed device and use the console to enroll it and enable the capabilities it needs.

## Architecture Overview

- **Master** is the control plane and configuration center. It serves the web console and HTTP API on port `9881` by default and uses gRPC on port `9882` by default to push configuration and collect node status.
- **Agent** is the unified runtime on each managed device. It can run a Gateway (FRPS), Connector (FRPC), WireGuard, and Workers as needed.

## Community & Sponsorship

FRP-Panel is fully open source—welcome Stars, Issues, and PRs.  
If FRP-Panel brings you value, consider sponsoring the author:

- Email: me@vaala.cat

Sponsored by [NodeSupport](https://github.com/NodeSeekDev/NodeSupport) / [DartNode](https://dartnode.com) / [DK Cloud](https://www.dkdun.cn)

<div align="left">
  <a href="https://yxvm.com/">
    <img src="https://github.com/user-attachments/assets/0bd7087a-7994-4caf-a465-a428af19c5aa" width="300"/>
  </a>
  <div align="left">
  <a href="https://dartnode.com">
    <img src="docs/public/sponsors/dartnode.png" width="300"/>
  </a>
</div>
  <div align="left">
  <a href="https://www.dkdun.cn">
    <img src="https://www.dkdun.cn/themes/web/www/upload/local68c2dbb2ab148.png" width="300"/>
  </a>
</div>
</div>

## Project Status

[![Star History](https://api.star-history.com/svg?repos=vaalacat/frp-panel&type=Date)](https://www.star-history.com/#vaalacat/frp-panel&Date)

---

For existing v1 deployments, see [Upgrading from v1 and migrating your database](https://vaala.cat/frp-panel/en/v2/getting-started/migration) and the [legacy v1 docs](https://vaala.cat/frp-panel/en/quick-start).
