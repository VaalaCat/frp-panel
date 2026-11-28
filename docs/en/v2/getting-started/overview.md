# What frp-panel Does & Prerequisites

After reading this page, you will know whether `frp-panel` fits your use case, which guide to open first, and what you need ready before installing.

## What you can do with frp-panel

`frp-panel` brings three networking and edge capabilities into one web console, powered by a single `frp-panel` executable across your machines:

1. **Publish internal services publicly or privately (frp)**
   - Expose web apps, NAS UIs, SSH, databases, or custom TCP/UDP ports sitting behind home or office NAT through a reachable gateway node.
   - When you do not want to open a public port on the gateway, use STCP private access so only authorized visitor nodes can connect on localhost.
   - Start here: [Publish an internal website](/en/v2/guides/services) · [Forward TCP / UDP ports](/en/v2/guides/ports) · [Private access with STCP](/en/v2/guides/private-access)
2. **Connect devices into a private virtual network (WireGuard)**
   - Link hosts across cloud providers, home labs, and offices over private virtual IPs without mapping individual ports.
   - Export standard WireGuard profiles for phones and laptops, relay through reachable peers when strict NAT blocks direct UDP, or expose an entire LAN subnet behind a Linux node.
   - Start here: [Connect two devices with WireGuard](/en/v2/guides/wireguard) · [Add phones & native clients](/en/v2/guides/wireguard-clients) · [Access remote LAN subnets](/en/v2/guides/subnets)
3. **Run lightweight JavaScript Workers on your nodes (`workerd`)**
   - Write standard `fetch` handlers in the console, deploy them to managed nodes, and expose them over HTTP or TCP through a gateway.
   - Start here: [Deploy your first Worker](/en/v2/guides/workers)

## When it fits—and important boundaries

- **Good fit**: You want a single web console to manage port forwarding, WireGuard meshes, and remote diagnostics across your machines. All components can run entirely on a private LAN for internal testing or private overlays; when exposing services to the public internet or relaying between NATed hosts, you only need at least one host reachable from those networks.
- **Keep these per-feature boundaries in mind**:
  - **STCP private access**: The visitor machine also runs `frp-panel agent` with a visitor listener. For phones or machines where you only want the official WireGuard app, use [Add phones & native clients](/en/v2/guides/wireguard-clients) instead.
  - **WireGuard relaying and subnet routing**: Relaying transit traffic and advertising LAN subnets are supported on **Linux nodes (System TUN)**. Windows nodes participate as peers using the official WireGuard kernel driver (UDP only, no relay or subnet forwarding), and macOS nodes cannot use the kernel backend.
  - **Console `workerd` installation**: One-click `workerd` downloads target **Linux (`amd64` / `arm64`)**. Other environments need a manually installed `workerd` executable.

## Two terms you will see everywhere

- **Console (`master`)**: The central control server running the Web UI, database, and configuration distribution.
- **Node (`agent`)**: The unified daemon running on each managed machine—whether public-facing or behind NAT. Once connected, you assign roles to nodes in the console (gateway, connector, WireGuard peer, or Worker host).

## Prerequisites

| Item | Requirement | Notes |
| --- | --- | --- |
| Host for `master` | 1 host reachable by your browser and nodes (Linux recommended) | Works on a LAN for private testing; needs a reachable public IP for internet-facing gateways |
| Control ports | TCP `9881` (Web UI / HTTP API) and `9882` (gRPC control) | Behind an HTTPS reverse proxy, you can expose `80`/`443` only and connect nodes over WebSocket |
| Managed devices | Machines to expose, link, or host Workers | Only need outbound connectivity to `master`; no public IP required |
| Domain (HTTP/HTTPS only) | 1 domain you control (examples use `example.com`) | Point DNS records to your gateway IP; TCP/UDP/WireGuard work with IPs alone |

## Next steps

1. Obtain the binary or start the container in [Install the console & nodes](/en/v2/getting-started/install).
2. Bring your first node online in [Connect your first device](/en/v2/getting-started/quickstart).
