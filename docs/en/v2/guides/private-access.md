# Private Access with STCP

By the end of this guide, an internal port (such as an admin panel or SSH) stays closed on your public gateway, and only authorized machines running `frp-panel` with a matching **Visitor** and secret key can reach it on localhost (for example `127.0.0.1:9000`).

## Why STCP and prerequisites

Unlike public TCP forwarding, **STCP (Secret TCP)** does not open a public listener port on the gateway for your target service:

- The **provider node** registers the private service with the gateway through its connector.
- Each **visitor machine** runs `frp-panel agent` with a connector pointing to the **same gateway** and a visitor configured with the matching service name and **Secret key**, exposing a local loopback port on the visitor machine.

Before you begin, prepare:

1. **A public node running a gateway** (for example, `gw-public`, accepting tunnel traffic on TCP `7000`).
2. **Two online managed nodes**:
   - **Provider node** (for example, `node-home`) running the private target service (this guide uses `tcp://127.0.0.1:8080`).
   - **Visitor node** (for example, `node-laptop`), the machine you connect from, enrolled in the same console.
3. A shared **Secret key** (for example, `my-stcp-secret-2026`; use a strong random string in real deployments).

> [!NOTE]
> If you want access from phones or laptops without running `frp-panel agent` on them, use [Add Phones & Native WireGuard Clients](./wireguard-clients) instead. Keep in mind that **STCP always relays traffic through the gateway**; XTCP attempts peer-to-peer NAT traversal, though success depends on both networks' NAT types.

## Step 1: Create an STCP service on the provider node

1. Open **Services** in the console sidebar and click **Create service**.
2. Fill in the service fields:
   - **Name**: for example, `private-admin` (the visitor will reference this exact name)
   - **Ingress gateway**: select `gw-public`
   - **Node**: select `node-home`
   - **Access method**: choose **Private**, then select **STCP**
   - **Target address**: enter `tcp://127.0.0.1:8080`
   - **Secret key**: enter `my-stcp-secret-2026`
3. Click **Create**. Notice that no public **Access address** is generated and the gateway does not open a public port for this service.

## Step 2: Add a visitor on the client node

Configure the visitor on the **connector that binds your visitor node `node-laptop` to `gw-public`**, entering the exact service name and secret key manually:

1. In the sidebar under **Network**, open **Connectors** and look for a connector linking `node-laptop` to `gw-public`:
   - If none exists yet, click **Create connector**, choose **Node** `node-laptop` and **Ingress gateway** `gw-public`, create it, and open its details page. *(Do not add the visitor from the provider service detail page—that attaches the visitor to `node-home` rather than `node-laptop`.)*
2. On the connector's details page under **Services & visitors**, click **Add visitor** and fill in all fields explicitly:
   - **Name**: for example, `visit-private-admin`
   - **Protocol**: `stcp`
   - **Target private service**: `private-admin` (must match the service **Name** from Step 1)
   - **Secret key**: enter `my-stcp-secret-2026` manually to match Step 1 (the visitor form leaves the secret key empty)
   - **Local listen address**: `127.0.0.1`
   - **Local listen port**: `9000`
3. Save the visitor. The console updates the connector configuration and pushes it to `node-laptop`.

## Step 3: Verify access on the visitor machine

On the machine running `node-laptop`, connect to the local listener `127.0.0.1:9000`:

- For an HTTP backend:

```bash
curl -i http://127.0.0.1:9000
```

You should see the HTTP response from `127.0.0.1:8080` on `node-home` (`HTTP/1.1 200 OK`), while probing port `8080` or `9000` on the public gateway returns connection refused.

- If the target service was SSH (`tcp://127.0.0.1:22`), connect with:

```bash
ssh -p 9000 <user>@127.0.0.1
```

## Constraints and troubleshooting

- **Both connectors must share one gateway**: the provider connector and the visitor connector must connect to the exact same gateway so the gateway can pair them.
- **Exact name and key match**: if you rename the private service or change its **Secret key**, update every corresponding visitor as well.
- **STCP vs. XTCP vs. SUDP**:
  - **STCP**: relays encrypted TCP traffic through the gateway; most reliable across strict NATs.
  - **XTCP**: attempts direct peer-to-peer NAT traversal; may fail behind symmetric NATs.
  - **SUDP**: private UDP forwarding using the same visitor/secret-key model.
- **No response on `127.0.0.1:9000`**: open **Nodes → `node-laptop` → Overview** (or the connector's details page) to confirm the visitor's connector is running, then open **Operations → Debug** to inspect node logs for authentication or gateway connection errors.
