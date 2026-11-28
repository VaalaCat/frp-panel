# Access Remote LAN Subnets

By the end of this guide, other peers and mobile WireGuard clients in your network can reach devices on a remote home or office LAN (for example, a NAS or printer on `192.168.10.0/24`) through a single gateway node—without installing `frp-panel` on every LAN device.

## How subnet routing works and prerequisites

Subnet routing lets one node act as the gateway to the IPv4 LAN behind it. **Review these requirements carefully before starting, as not all node modes can forward host traffic:**

1. **Linux node using System TUN (not gVisor or Windows kernel)**:
   - The advertising node must be a **Linux** node running in **System TUN** mode. Interfaces forced into **Userspace network stack / gVisor forwarding** use an isolated stack and **cannot route normal host or LAN traffic to other nodes**.
   - **Windows kernel WireGuard** does not support forwarding or transit relay in this release and cannot advertise LAN subnets.
2. **`iptables` and IP forwarding when NAT is enabled**:
   - Keeping **Advertised subnet NAT (recommended)** enabled relies on `iptables` on the advertising Linux node to masquerade outbound traffic onto the LAN. If `iptables` is missing or the process lacks permissions, applying advertised routes fails with an error.
   - If you **disable** NAT, LAN targets see callers by their WireGuard virtual IP (such as `10.88.0.2`), so your LAN router or targets must have a static return route for `10.88.0.0/24` pointing back to the advertising node's LAN IP.
3. **Non-overlapping IPv4 CIDRs**:
   - Only IPv4 CIDRs are supported (one per line, such as `192.168.10.0/24`).
   - An advertised subnet cannot overlap the WireGuard **Network CIDR** or any subnet advertised by another member in the same network.

> [!WARNING]
> Do not advertise a common subnet such as `192.168.1.0/24` from two sites in the same network, and keep in mind that if the client device is currently sitting on a local LAN with the exact same CIDR, local routing takes precedence over the tunnel.

## Step 1: Prepare the Linux gateway node

On the Linux node inside the target LAN (this guide calls it `node-home`, with LAN IP `192.168.10.5` on `192.168.10.0/24`), verify `iptables` and IPv4 forwarding:

```bash
iptables --version
sysctl net.ipv4.ip_forward
```

If `iptables` is not installed, install it from your distribution packages (`apt install iptables`). If `net.ipv4.ip_forward` returns `0`, enable forwarding:

```bash
sudo sysctl -w net.ipv4.ip_forward=1
```

Persist `net.ipv4.ip_forward = 1` in `/etc/sysctl.conf` (or `/etc/sysctl.d/`) so it survives reboots. For Docker deployments, ensure the container has `NET_ADMIN` and forwarding enabled.

## Step 2: Add Advertised routes to the interface

Assuming `node-home` already belongs to your network `home-mesh` (see [Connect Two Devices with WireGuard](./wireguard)):

1. Open **Networking → `home-mesh` → Network interfaces** and edit `node-home`'s interface (`wg0`).
2. Verify that it is not restricted to **gVisor forwarding** mode.
3. Under **Advertised routes**, enter one IPv4 CIDR per line:

```text
192.168.10.0/24
```

4. Keep **Advertised subnet NAT (recommended)** enabled unless you plan to configure static return routes on your LAN router.
5. Click **Apply**. The control plane recalculates routes across the network.

> [!IMPORTANT]
> If you also have **External** members (such as phones from [Add Phones & Native WireGuard Clients](./wireguard-clients)), open each external interface after changing advertised routes, click **Generate device configuration** again, and re-import the updated profile so its `AllowedIPs` includes `192.168.10.0/24`.

## Step 3: Verify access to a LAN-only device

From another peer in the network (such as `node-public`, or your updated phone client), reach a device on `192.168.10.0/24` that does **not** run `frp-panel` (for example a NAS at `192.168.10.20`):

```bash
ping -c 4 192.168.10.20
```

Seeing consistent replies—or opening an internal web UI with `curl -i http://192.168.10.20:5000`—confirms subnet routing and NAT are active.

You can also open the network's **Overview** topology view, click a node on the graph, and check **Routes and paths** in the right-hand details panel for `192.168.10.0/24` to verify the next hop points to `node-home`.

## Troubleshooting

- **Applying routes fails or traffic does not pass**:
  1. Inspect node logs under **Operations → Debug** for `iptables` or route configuration errors.
  2. Verify the interface on `node-home` is running **System TUN**, not **gVisor forwarding**.
  3. Run `ping -c 2 192.168.10.20` directly on `node-home` to confirm the gateway node itself can reach the LAN host.
- **No replies after turning off "Advertised subnet NAT"**:
  Packets reach `192.168.10.20`, but return traffic goes to the LAN's default router instead of `node-home`. Either add a static route on your LAN router for `10.88.0.0/24` via `192.168.10.5`, or re-enable **Advertised subnet NAT (recommended)**.
- **Phone can ping `10.88.0.2` (`node-home`) but not `192.168.10.20`**:
  Your external device is still using an older profile whose `AllowedIPs` lacks `192.168.10.0/24`. Re-generate and re-import the device configuration.
