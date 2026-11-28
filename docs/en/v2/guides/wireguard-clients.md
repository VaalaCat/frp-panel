# Add Phones & Native WireGuard Clients

By the end of this guide, you can add an iPhone, Android device, tablet, or unmanaged laptop as an **external** member of your WireGuard network and import a standard configuration file or QR code into the official WireGuard app.

## How external members work and prerequisites

Phones and native WireGuard clients do not run `frp-panel agent`, so you register them as **External** interfaces in the console:

- An external member has no listening endpoint of its own and connects through a managed **Access node**.
- **Critical requirements**: the managed interface chosen as the **Access node** must satisfy both checks:
  1. Have at least one **`udp://` access endpoint** configured (native WireGuard apps speak standard UDP WireGuard only and cannot connect over WS/WSS endpoints);
  2. Be **online with runtime forwarding/relay capability**—use a **Linux node**; Windows kernel-mode nodes and non-gVisor macOS nodes lack relay forwarding support and cannot act as an access node for external clients.

Before you start, confirm:

1. You already created a network (see [Connect Two Devices with WireGuard](./wireguard), such as `home-mesh` with CIDR `10.88.0.0/24`).
2. At least one online relay-capable managed interface (Linux recommended) has a reachable `udp://` access endpoint (for example, `node-public / wg0` with `udp://203.0.113.10:51820`).
3. The official **WireGuard** client is installed on your phone, laptop, or router (`iOS`, `Android`, desktop `wg-quick`, or `RouterOS`).

## Step 1: Create an external interface

1. Open **Networking → `home-mesh` → Network interfaces** and click **Create interface**.
2. Switch **Type** to **External** and fill in:
   - **Display name**: a recognizable label such as `iphone-work`
   - **Interface address**: leave blank to allocate an IP from the network automatically (for example `10.88.0.3/32`), or specify one manually
   - **Access node**: choose the managed interface that publishes a `udp://` endpoint (such as `node-public / wg0`)
   - **Key mode**: keep **Panel generated key** so the console can build a complete `.conf` file and QR code. *(If you choose **Existing public key**, you keep the private key yourself and fill it into your client manually.)*
   - *(Optional)* **DNS servers**: comma-separated DNS IPs if you want clients to use custom DNS; leave blank for normal virtual IP access.
3. Click **Create**.

## Step 2: Export and import the configuration

1. Open the details page for `iphone-work`.
2. Click **Generate device configuration**. After acknowledging that the bundle contains a private key, the dialog shows:
   - Standard `[Interface]` and `[Peer]` text with your keys, `AllowedIPs`, and `Endpoint`;
   - A QR code for mobile apps;
   - A **Download** button for the `.conf` file.
3. Import into your client:
   - **iOS / Android**: open the official WireGuard app → tap `+` → **Create from QR code**, scan the QR code, and toggle the tunnel on.
   - **Desktop / `wg-quick`**: download the `.conf` file and import it into WireGuard for macOS/Windows or load it with `wg-quick up`.
   - **RouterOS**: copy the `[Interface]` and `[Peer]` fields into your router configuration.

> [!IMPORTANT]
> Because external clients do not connect to the control plane, configuration updates are not pushed automatically. Whenever network settings, the access node's endpoint, or advertised routes change, return to the interface details and click **Generate device configuration** again to update your device.

## Step 3: Verify connectivity

With the tunnel enabled on your phone or laptop:

1. Reach a virtual IP inside the network (such as opening `http://10.88.0.2:8080` or pinging `10.88.0.2`).
2. In the console, open `iphone-work`'s **Interface details** and inspect **Access node observation**: you should see **Access node → device TX**, **Device → access node RX** byte counts, and a recent handshake time reported by the access node.

> [!TIP]
> The exported `AllowedIPs` automatically covers both the network CIDR and any **Advertised routes** declared by other members, so an external client can reach remote LAN subnets as well once subnet routing is configured (see [Access Remote LAN Subnets](./subnets)).

## Key rotation and revoking access

If a device is lost or its configuration leaks, revoke it in the console instead of only deleting the profile on the device:

- **Rotate keys**: For external interfaces created with **Panel generated key**, click **Rotate key** on the interface details page. The old `.conf` stops working immediately; generate and install a new configuration if the device still needs access. *(Records created with **Existing public key** cannot rotate keys in the panel—delete and recreate the record instead.)*
- **Remove access permanently**: Delete the external interface from **Network interfaces**. Its peer authorization is removed from the access node and routes are recalculated.
