# Architecture and How It Works

Understanding how **Master** and **Agent** divide responsibilities makes it much easier to plan firewall rules, multi-hop WireGuard routing, and security boundaries. For daily operation, think of **Master** as the console and configuration store, and **Agent** as the single runtime running on each managed machine.

## Core design principles

1. **One node binary for every network role**:
   Every managed machine runs `frp-panel agent` instead of separate server and client binaries. A public host can run a Gateway (`frps`) while participating in a WireGuard mesh, and an internal machine can run Connectors (`frpc`), WireGuard interfaces, and `workerd` Workers side by side.
2. **Control plane separated from data traffic**:
   - **Master** stores desired state, pushes updates, and aggregates status reports—it does **not** proxy user application data.
   - **Application traffic** flows directly between nodes: frp services flow from Connectors to Gateways, and WireGuard traffic flows peer-to-peer (or via reachable relay peers). If Master briefly restarts for maintenance, already-running tunnels and interfaces continue operating with their applied config.
3. **Scoped incremental updates**:
   Changes inside an Agent are scoped to the affected resource: stopping or editing a single service updates that proxy without tearing down sibling tunnels on the same node, while redeploying a Worker restarts only that Worker's `workerd` process.

## Component breakdown

### Control plane (Master)

- **State persistence**: Stores node identities, services, gateways, connectors, WireGuard topologies, and Worker code in SQLite (default `/data/frpp-v02/master.db` with WAL) or MySQL.
- **Identity & enrollment**: Authenticates console users (`frpp-v02-cookie`) and issues scoped, time-limited Join Tokens that only allow enrolling new nodes.
- **Status & traffic aggregation**: Collects node runtime reports, route-change events, and daily traffic totals for the console without requiring an external time-series database.

### Data plane (Agent)

- **frp Gateways & Connectors**:
  - **Gateways (FRPS)** manage ingress listeners (`TCP`, `KCP`, `QUIC`, `WS/WSS`, and `HTTP`/`HTTPS` virtual hosts) and support `platform_auth` verification for connectors.
  - **Connectors (FRPC)** maintain tunnels back to Gateways for public services and private Visitors (`STCP`, `XTCP`, `SUDP`).
- **Adaptive WireGuard networking**:
  - Managed nodes support hybrid **UDP + WebSocket (`WS`/`WSS`)** transports with mutual peer authentication.
  - When two peers cannot exchange UDP directly, the planner computes multi-hop relay paths using smoothed latency estimates (EWMA) and switch cooldown hysteresis to avoid route flapping.
  - Linux nodes default to kernel **System TUN** (`APP_USE_GVISOR_NET=false`) for direct packet forwarding and LAN subnet routing. Unprivileged containers without TUN support can switch to `APP_USE_GVISOR_NET=true` (gVisor forwarding only; does not route host/subnet traffic), while Windows nodes use the **Kernel WireGuard** backend (UDP only; no relay/subnet forwarding).
- **Worker runtime (`workerd`)**:
  - Enabled Workers run inside local `workerd` processes bound to Unix domain sockets and can be exposed externally over HTTP or TCP via a Connector and Gateway.
- **Built-in operational channels**:
  - Interactive PTY terminal, live log streaming, and on-demand `frp-panel dial` tunneling run over authenticated control connections and can each be disabled on the Agent via `AGENT_FEATURES_*` flags.
