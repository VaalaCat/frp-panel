# Publish an Internal Website

By the end of this guide, external users can open a web service running on an internal machine through your domain—without giving that machine a public IP address.

## When to use this and prerequisites

This setup uses frp virtual-host routing for HTTP and HTTPS. One gateway listens on the public node and routes incoming requests to the matching node and port based on the request's domain name.

Before you start, make sure:

1. **At least one public node and one internal node are online** (see [Installation](../getting-started/install) and [Quickstart](../getting-started/quickstart)).
2. **Required ports are open on the public node**:
   - Tunnel port (TCP `7000` by default, where connectors reach the gateway).
   - HTTP listener port (the panel defaults to `8080` when enabled; if you use `80`/`443` or a reverse proxy, open those in your firewall and cloud security group as well).
3. **DNS points to your public node**: create an `A` record for your test domain (for example, `web.example.com`) pointing to the public node's IP (this guide uses the documentation IP `203.0.113.10`).
4. **Your local web service is running**: this example assumes the internal node has an HTTP service listening at `http://127.0.0.1:8080`.

> [!TIP]
> If you want to expose an SSH or database port without domain routing, follow [Forward TCP / UDP Ports](./ports). If only authorized machines should reach the service, follow [Private Access with STCP](./private-access).

## Step 1: Create and configure a gateway

A gateway (`frps`) runs on a public node to accept connector tunnels and public requests. Skip to Step 2 if you already have a gateway with HTTP listening enabled.

1. In the console sidebar under **Network**, open **Gateways** and click **Create gateway**.
2. Choose **Execution node** (your public node) and fill in **General**:
   - **Name**: for example, `gw-public`
   - **Tunnel connection address**: the address connectors use to reach this gateway, such as `tcp://203.0.113.10:7000` (or `tcp://gw.example.com:7000` if you use a domain for tunnel connections)
3. Enable HTTP listening under **Gateway listener** / **HTTP listener and routing**:
   - **Listen address**: keep `0.0.0.0`
   - **Listen port**: keep `7000`
   - Enable **HTTP listener port** (toggling it on defaults to `8080`)
   - Optional: set **Subdomain root** to `example.com` if you plan to allocate subdomains such as `web.example.com`; leave it blank if you use custom domains
4. Click **Create** and confirm the gateway enters a running state.

## Step 2: Create the HTTP service

1. Open **Services** in the sidebar and click **Create service**.
2. Fill in the form:
   - **Name**: for example, `home-web`
   - **Ingress gateway**: select `gw-public`
   - **Node**: select the internal node running your website
   - **Access method**: choose **Public**, then select **HTTP**
   - **Access address**: choose **Custom domain** (or **Subdomain** if your gateway sets a subdomain root) and enter `http://web.example.com:8080`
   - **Target address**: enter `http://127.0.0.1:8080` (do not include a path such as `/admin`)
3. *(Optional)* To protect the endpoint with Basic Auth, expand HTTP authentication and set **HTTP username** and **HTTP password**.
4. Click **Create**.

> [!NOTE]
> When you pick an **Ingress gateway** and a **Node**, the console automatically creates or reuses a **Connector** between them and adds the service there—you do not need to create a connector manually beforehand.

![Services list in the console](/images/v2/services/en-services.png)

*The Services page showing access URLs, target addresses, and runtime status*

## Step 3: Verify public access

From a machine outside your LAN that resolves `web.example.com`, run:

```bash
curl -i http://web.example.com:8080
```

You should receive the HTTP status (`HTTP/1.1 200 OK`) and response body served by `127.0.0.1:8080` on the internal node.

If DNS is still propagating, test the gateway directly by overriding the `Host` header:

```bash
curl -i -H "Host: web.example.com" http://203.0.113.10:8080
```

## Removing the `:8080` port or adding HTTPS

Most deployments serve sites on standard `https://web.example.com` rather than `:8080`:

1. **Place Nginx or Caddy in front of the gateway (recommended)**:
   - Keep the gateway **HTTP listener port** on `8080`.
   - Have Nginx or Caddy on the same public machine terminate TLS on `80`/`443` and reverse-proxy `web.example.com` to `http://127.0.0.1:8080` while preserving the `Host` header.
   - In the service's settings, click **Override** on **Access address** and set `https://web.example.com` so the console displays and links to the external URL without altering the gateway listener.
2. **Use the gateway's HTTPS listener directly**:
   - Enable **HTTPS listener port** on the gateway (defaults to `8443`, or set `443`) and set the service protocol to **HTTPS**.
   - Direct HTTPS passthrough requires the backend target itself to serve TLS with a valid certificate for that domain. If your local backend only speaks HTTP, use a reverse proxy on the gateway host or configure an HTTPS-to-HTTP plugin on the service.

## Troubleshooting

- **"This gateway has no HTTP listener"**: Open **Gateways → Details → Configuration**, enable **HTTP listener port** (for example `8080`), and click **Apply**.
- **"Target URLs do not support paths"**: Remove any path suffix from **Target address** (keep only scheme, host, and port, such as `http://127.0.0.1:8080`).
- **Connection timed out from `curl`**: Verify your firewall and cloud security group allow both the tunnel port (default TCP `7000`) and the gateway HTTP listener port (`8080`).
- **404 or unknown host response**: Confirm the service, its node, and the gateway are all online, and that the request `Host` header matches the service's configured domain.

## Next steps

- [Forward TCP / UDP Ports](./ports): Expose SSH, databases, game servers, or arbitrary ports.
- [Private Access with STCP](./private-access): Restrict internal ports so no public port is opened on the gateway.
- [Operations & Diagnostics](./operations): Inspect connector runtime status, logs, and remote shell.
