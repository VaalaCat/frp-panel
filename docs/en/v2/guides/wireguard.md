# Connect Two Devices with WireGuard

By the end of this guide, two machines on different networks (such as a cloud server and a home or office host) will get virtual IPs on the same subnet—such as `10.88.0.1` and `10.88.0.2`—and be able to `ping` or SSH to each other directly without setting up individual frp port forwards.

## When to use this and prerequisites

- **Best for**: direct device-to-device connectivity between servers, workstations, and home labs using private virtual IPs. If at least one node has a publicly reachable UDP or WebSocket endpoint, other nodes behind NAT can automatically tunnel and relay through it.
- **Prerequisites**:
  1. Both nodes are enrolled and online in the console (see [Installation](../getting-started/install) and [Quickstart](../getting-started/quickstart)).
  2. Appropriate OS permissions to create a tunnel interface: on Linux, run `frp-panel agent` as `root` (or in a container with `NET_ADMIN` capability and `/dev/net/tun`); on Windows, install the official **WireGuard for Windows** client, run the agent service with administrator rights, and select **Kernel WireGuard** (UDP only; relay forwarding is not supported on Windows).
  3. At least one node has a reachable address—this guide assumes `node-public` at `203.0.113.10` with UDP port `51820` allowed in its firewall and cloud security group.

> [!TIP]
> To publish a web app to anyone with a browser, use [Publish an Internal Website](./services). To connect a phone or native WireGuard app without running `frp-panel agent`, continue to [Add Phones & Native WireGuard Clients](./wireguard-clients).

## Step 1: Create a WireGuard network

1. In the console sidebar under **Networking**, open **Networking** and click **Create network**.
2. Enter:
   - **Name**: for example, `home-mesh`
   - **Network CIDR**: a private IPv4 subnet that does not overlap your existing LANs, such as `10.88.0.0/24`
3. Click **Create** and open the new network's detail page.

## Step 2: Add the first interface (with an access endpoint)

Add your reachable public node (`node-public`) first so other peers can connect to it.

1. On the network's **Network interfaces** tab, click **Create interface**.
2. Keep **Type** set to **Managed**, fill in the base fields, and click **Create**:
   - **Node**: select `node-public`
   - **Interface name**: leave `wg0` (pick another name such as `wg1` if this node joins a second network)
   - **Interface address**: leave blank to allocate an IP automatically from the network (for example `10.88.0.1/32`), or assign one explicitly
   - **UDP listen port**: keep `51820`
   - **WireGuard implementation**: keep **Userspace WireGuard** on Linux/macOS (supports UDP and WS/WSS); choose **Kernel WireGuard** (UDP only) on Windows
3. After the interface is created, click it in the list to open **Interface details**, go to **Access endpoints**, and click **Add endpoint** to enter the reachable address for this node, such as:
   - `udp://203.0.113.10:51820`
   - When using **Userspace WireGuard**, you can also add `ws://203.0.113.10:51820` or a reverse-proxied `wss://wg.example.com:443` if UDP is blocked on remote networks

## Step 3: Add the second interface

Now join your second device (for example `node-home`) to the same network:

1. On the **Network interfaces** tab, click **Create interface** again with **Type** set to **Managed**.
2. Select **Node** `node-home`, leave **Interface name** as `wg0`, and leave **Interface address** blank for automatic allocation (for example `10.88.0.2/32`).
3. If `node-home` sits behind NAT with no public IP, leave **Access endpoints** empty—as long as `node-public` publishes a reachable endpoint, the network creates a reciprocal link between them.
4. Click **Create**.

![WireGuard mesh topology view](/images/v2/wireguard/en-mesh.png)

*The network topology view displays members, virtual IPs, and active paths*

## Step 4: Verify the tunnel and connectivity

1. Open the network's **Connections** tab. Interfaces with access endpoints generate automatic links; you can also use **Create connection** if you want to define explicit links or backup paths.
2. Within a few seconds, open each interface's **Details → Runtime** and check that the status is **Running**, peers report a **Last handshake** timestamp, and TX/RX counters increment.
3. From `node-home`, ping `node-public`'s assigned virtual IP (for example `10.88.0.1`):

```bash
ping -c 4 10.88.0.1
```

You should see replies with `0% packet loss`. Test the reverse direction from `node-public` to `10.88.0.2` as well. You can now reach services over the mesh IPs, such as `ssh user@10.88.0.2`.

![Network connections and transport details](/images/v2/wireguard/en-connections.png)

*The Connections tab shows actual transports and handshake status*

## Troubleshooting

- **"No handshake yet" or `ping` times out**:
  1. Confirm `51820/udp` (or your configured WS/WSS port) is open in both the OS firewall and cloud security group of `node-public`.
  2. Check that the **Access endpoint** host and port are reachable from `node-home`.
  3. If `node-public` or `node-home` runs inside Docker, confirm the container has `NET_ADMIN`, `/dev/net/tun`, and the UDP port mapped.
- **Two nodes both behind NAT**: As long as a third online node in the same network has a reachable access endpoint and runs on a relay-capable Linux host, routing calculates a multi-hop path through that relay automatically. (Windows kernel mode does not relay transit traffic.)
- **Built-in path check**: Use **Connectivity diagnostics** on the network page to choose a source node, destination node, and optional TCP port to inspect the expected hop-by-hop path, and watch **Route events** for topology changes.

## Next steps

- [Add Phones & Native WireGuard Clients](./wireguard-clients): Generate standard WireGuard `.conf` files and QR codes for iOS, Android, and desktop apps.
- [Access Remote LAN Subnets](./subnets): Route traffic to an entire office or home LAN behind a gateway node.
