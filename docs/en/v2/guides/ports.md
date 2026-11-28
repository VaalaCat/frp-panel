# Forward TCP / UDP Ports

By the end of this guide, you can reach an internal port—such as SSH on port `22` or a custom UDP service—through a dedicated port on your public gateway node.

## When to use this and prerequisites

- **TCP forwarding**: works for SSH (`22`), databases (`3306`, `5432`), RDP (`3389`), and any custom TCP protocol.
- **UDP forwarding**: works for DNS (`53`), syslog, game or voice servers, and unmanaged UDP protocols.

Before you begin, ensure:

1. A gateway is running on your public node (this guide uses `gw-public` at `203.0.113.10`, accepting tunnels on TCP `7000`).
2. Your target service is listening on the internal node (this example uses SSH at `127.0.0.1:22`).
3. Your public node's firewall and cloud security group allow the public port you plan to expose (TCP `2222` in this example).

> [!WARNING]
> Any port opened publicly on a gateway is reachable from the internet. Enforce key authentication, strong passwords, or firewall rules on sensitive services like SSH and databases. If only your own devices need access, prefer [Private Access with STCP](./private-access) or [Connect Two Devices with WireGuard](./wireguard).

## Step 1: Check gateway allowed service ports (if restricted)

By default, a new gateway places no restriction on which TCP/UDP ports services can bind. If you previously configured **Service ports** (`allowPorts`) on the gateway, verify that your target port (such as `2222` or a range like `20000-20100`) is included under **Gateways → Details → Configuration**, and click **Apply** if you update it.

## Step 2: Create a TCP service (SSH example)

1. In the console sidebar, open **Services** and click **Create service**.
2. Enter the general details:
   - **Name**: for example, `lab-ssh`
   - **Ingress gateway**: select `gw-public`
   - **Node**: select the internal node running SSH
3. Configure the protocol and endpoints:
   - **Access method**: choose **Public**, then select **TCP**
   - **Access address**: enter `tcp://203.0.113.10:2222` (or `tcp://ssh.example.com:2222`)
   - **Target address**: enter `tcp://127.0.0.1:22`
     - You can also target another host on that node's LAN (for example `tcp://192.168.10.20:22`) as long as the node can reach it.
4. Click **Create**.

## Step 3: Verify SSH connectivity

From an external machine, connect through the gateway port:

```bash
ssh -p 2222 <your-user>@203.0.113.10
```

Seeing the host key fingerprint prompt or signing in confirms the TCP tunnel is forwarding end to end.

To check TCP reachability without logging in:

```bash
nc -vz 203.0.113.10 2222
```

Expected output reports an open connection (for example, `Connection to 203.0.113.10 2222 port [tcp/*] succeeded!`).

## UDP differences

Creating a UDP service follows the same flow—select **UDP** as the protocol (for example, **Access address** `udp://203.0.113.10:5353` and **Target address** `udp://127.0.0.1:5353`)—with three differences to keep in mind:

1. **Open UDP in firewalls**: Cloud security groups and host firewalls often allow TCP only by default. Explicitly allow UDP on the exposed port (`5353/udp`).
2. **Test with real protocol traffic**: UDP is connectionless, so simple port scans may be inconclusive. Verify with an application-level request, such as `dig @203.0.113.10 -p 5353 example.com` for DNS.
3. **No service plugins**: UDP services forward directly to **Target address** and do not support service plugins such as `http_proxy`, `socks5`, or `static_file`.

## Troubleshooting

- **Port already in use**: Another process on the gateway host—or another service on the same gateway—already binds port `2222`. Pick an unused port such as `2223`.
- **Port rejected by gateway policy**: Check **Service ports** under **Gateways → Details → Configuration** and add the port or range you need.
- **Connection opens and immediately closes (`Connection reset by peer`)**: The target application on the internal node is not listening on the configured **Target address** or refuses local connections. Confirm the listener on the internal node (`ss -tulnp | grep 22` on Linux).
- **Timeouts from external clients**: Double-check host firewalls (`ufw`, `firewalld`, `nftables`) and cloud security groups for the exposed port and matching protocol (`TCP` or `UDP`).
