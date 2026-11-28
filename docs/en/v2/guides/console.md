# Console Tour

Use this page as a quick map of the console sidebar so you always know where to configure services, WireGuard networks, Workers, diagnostics, and global preferences.

## Overview page

Signing into the Master web UI opens **Overview**, showing online nodes, gateways, connectors, services, and current topology health.

![Console overview in light theme](/images/v2/overview/en-light.png)

*The Overview dashboard and main sidebar navigation*

## Sidebar reference

### Top level

- **Overview**: Check global node/service counts and spot disconnected nodes or stale runtime reports at a glance.

### Network

Everything related to node enrollment, tunneling, and WireGuard networking lives here:

- **Nodes**:
  - View enrolled machines, program versions, OS/architecture, control latency, and connection status.
  - Generate time-limited **Join node** commands, service installation commands, or `.env` configuration.
  - Inspect a node's **Instances**, **Connection & credentials**, **Node settings** (disable/enable all workloads or delete the node), and **Visitors** tabs, or trigger **Remote upgrade**.
- **Gateways**:
  - Configure the ingress servers (`frps`) running on reachable nodes—tunnel listen ports, HTTP/HTTPS listener ports, **Subdomain root**, authentication, and allowed **Service ports**; see [Publish an Internal Website](./services).
- **Services**:
  - The primary place to publish websites, SSH/TCP/UDP ports, or private STCP/XTCP/SUDP targets. Choosing a gateway and node automatically creates or reuses a connector; see [Publish an Internal Website](./services), [Forward TCP / UDP Ports](./ports), and [Private Access with STCP](./private-access).
- **Connectors**:
  - Inspect tunnel instances (`frpc`) linking nodes to gateways, manage their services or **Visitors**, and view external/custom configurations.
- **Networking**:
  - Create WireGuard networks (network CIDR, network ACL rules, routing policy), add **Managed** or **External** interfaces, manage connections, inspect topology, review **Routes and paths**, and run **Connectivity diagnostics**; see [Connect Two Devices with WireGuard](./wireguard), [Add Phones & Native WireGuard Clients](./wireguard-clients), and [Access Remote LAN Subnets](./subnets).

### Applications

- **Worker**:
  - Edit JavaScript functions, install `workerd` on Linux nodes, deploy/redeploy across selected nodes, and publish HTTP or TCP ingress services; see [Deploy Your First Worker](./workers).

### Operations

- **Debug**:
  - Stream and search live **Logs** per node (filter by package, follow/pause, load earlier history, or download buffered logs).
  - Open an interactive remote shell (**Terminal**) directly on a managed node without needing an exposed SSH port; see [Operations, Upgrades, and Diagnostics](./operations).

### Settings

- **Account settings**: Update your console password and account preferences.
- **Connection and downloads**: Set default Master API/RPC URLs and binary/Docker download preferences used when generating **Join node** commands.
- **Appearance**: Switch between light, dark, and system themes.

<details>
<summary>Dark theme and mobile console views</summary>

![Console overview in dark theme](/images/v2/overview/en-dark.png)

*Dark theme, configurable under Settings → Appearance*

![Console mobile layout](/images/v2/overview/en-mobile.png)

*Responsive layout for checking node status and debugging from a mobile browser*

</details>
