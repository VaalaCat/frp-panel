---
layout: home

hero:
  title: One console for tunnels, mesh, and node functions
  tagline: frp-panel gives you one web console to manage frp port forwarding, WireGuard device mesh networks, and JavaScript Workers on your nodes—without hand-editing config files on every machine.
  installCommand: frp-panel master
  actions:
    - text: Get started
      link: /en/v2/getting-started/quickstart
    - text: Overview & prerequisites
      link: /en/v2/getting-started/overview

features:
  - title: Expose local websites and ports safely
    details: Configure public gateways and forwarding rules in the console to reach internal web apps or SSH over a domain or port, or keep them private behind STCP visitors.
    link: /en/v2/guides/services
  - title: Connect servers and personal devices in a mesh
    details: Create a WireGuard virtual network with automatic peer links, WebSocket fallback when UDP is blocked, mobile config export, and LAN subnet routing.
    link: /en/v2/guides/wireguard
  - title: Run lightweight JavaScript Workers on your nodes
    details: Write Cloudflare-compatible fetch handlers in the browser, deploy them to node-side workerd processes, and publish them over HTTP or TCP in a few clicks.
    link: /en/v2/guides/workers
---

# frp-panel

<!-- site-home-body -->

<div class="home-reading-grid">
<div class="home-reading-col">

## How to begin

Run the console on a host reachable by your nodes (use a public server when exposing services to the internet), then connect the machines you want to expose or link (see [Install the console & nodes](/en/v2/getting-started/install) for binary downloads, Docker, and system services):

```bash
# 1. Start the console on your public server (Web UI on 9881, RPC on 9882)
frp-panel master

# 2. Generate a join token in the Nodes page and bind your target machine
frp-panel join -j <join-token> --api-url http://<master-host>:9881

# 3. Start the node daemon (or install it as a system service)
frp-panel agent
```

</div>
<div class="home-reading-col">

## Find a guide by goal

- **New to frp-panel**: Start with [What frp-panel does & prerequisites](/en/v2/getting-started/overview) and [Connect your first device](/en/v2/getting-started/quickstart)
- **Publish internal apps or ports**: Read [Publish an internal website](/en/v2/guides/services), [Forward TCP & UDP ports](/en/v2/guides/ports), or [Private STCP access](/en/v2/guides/private-access)
- **Build a private network**: Read [Connect two devices with WireGuard](/en/v2/guides/wireguard), [Connect phones & native clients](/en/v2/guides/wireguard-clients), or [Access remote LAN subnets](/en/v2/guides/subnets)
- **Run edge functions**: Read [Deploy your first Worker](/en/v2/guides/workers)
- **Reference & upgrades**: See [Configuration overview](/en/v2/configuration/overview), [CLI reference](/en/v2/reference/cli), or [Upgrade from v1](/en/v2/getting-started/migration)

</div>
</div>
