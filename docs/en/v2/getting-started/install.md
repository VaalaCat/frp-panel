# Install the Console & Nodes

Follow this page to obtain the `frp-panel` executable, prepare its configuration directory, and run the console (`master`) or managed nodes (`agent`) as system services or Docker containers.

## Prerequisites

- A Linux, macOS, or Windows host (examples below use Linux `amd64`; adjust the asset suffix for `arm64`, macOS `darwin`, or Windows `.exe`).
- `sudo` on Linux/macOS (or Administrator PowerShell on Windows) if installing a system service.

## Option 1: Binary installation (recommended)

One `frp-panel` executable contains both the console (`master`) and node daemon (`agent`).

> [!NOTE]
> This page installs the current unified executable (`master`, `agent`, and `join`). Legacy install scripts at the repository root target old standalone client/server services and do not apply here.

### 1. Download (or build) and verify subcommands

Check [GitHub Releases](https://github.com/VaalaCat/frp-panel/releases) for the build matching your OS, architecture, and target release tag:

```bash
# Example for Linux amd64 (use arm64 for ARM64, darwin for macOS)
curl -fsSL -o frp-panel \
  https://github.com/VaalaCat/frp-panel/releases/latest/download/frp-panel-linux-amd64
chmod +x frp-panel
sudo mv frp-panel /usr/local/bin/frp-panel

# Verify version and available subcommands
frp-panel version
frp-panel --help
```

Check that the `frp-panel --help` output lists `agent`, `join`, `master`, `install`, and `dial`. If your downloaded artifact does not include `agent` or `join`, verify the release tag you fetched or build directly from the current repository branch (build the frontend assets first, then the Go binary):

```bash
pnpm --dir www install && pnpm --dir www build
go build -o frp-panel ./cmd/frpp
sudo mv frp-panel /usr/local/bin/frp-panel
```

### 2. Register as a system service

The executable includes `install`, `uninstall`, `start`, `stop`, and `restart`. Always pass `master` or `agent` as the role:

```bash
# On the console server (registers systemd service: frpp-master-v02)
sudo frp-panel install master
sudo frp-panel start master
```

To set up a managed node as a system service, you can copy the console's **Install as a service** command. The CLI validates the connection settings and writes them atomically to `/etc/frpp-v02/agent.env` on Linux and macOS, or `%ProgramData%\frpp-agent-v02\.env` on Windows. The service definition stores the absolute path to this file.

For a manual systemd installation on Linux, pass the same `--state-file /etc/frpp/agent.json` to `join` and `install agent`. The `join` command writes the credentials there, and the service reads them from that file when it runs as `root`.

```bash
# Enroll once with an explicit shared state file, then register frpp-agent-v02 with that same path
sudo frp-panel join \
  --state-file /etc/frpp/agent.json \
  -j <join-token> \
  --api-url http://<master-host>:9881
sudo frp-panel install agent --state-file /etc/frpp/agent.json
sudo frp-panel start agent
```

> [!TIP]
> After creating a node under **Nodes** in the console, open its **Connection & credentials** tab and select **Install as a service**, OS, and architecture to copy a ready-to-run command with download URL, configuration, and service registration.

### 3. Default paths and ports

From highest to lowest priority, configuration comes from explicit CLI flags, process environment variables, `./.env` in the working directory, `/etc/frpp-v02/.env`, and built-in defaults. With `--env-file <path>`, the command reads only the specified environment file and reports an error if it is missing or invalid. Both `install agent` and `install master` can register an existing environment file by its absolute path.

When only `--api-url` or `AGENT_API_URL` is configured, the Agent derives a WebSocket RPC address on the same host. For example, `https://panel.example.com/prefix` maps to `wss://panel.example.com/prefix/api/v2/wsgrpc`. HTTP maps to `ws://`. When both addresses are omitted, the Agent uses the local gRPC default. The console defaults to WSS with certificate verification for HTTPS and recommends native gRPC with TLS and self-signed certificates for HTTP.

| Resource | Default path or port | Environment variable |
| --- | --- | --- |
| Environment file | `/etc/frpp-v02/.env` (recommended for service runs) | — |
| SQLite database | `/data/frpp-v02/master.db` (auto-created if writable; falls back to working dir on error) | `DB_DSN` |
| Web UI & HTTP API port | `9881` | `MASTER_API_PORT` |
| Node gRPC control port | `9882` | `MASTER_RPC_PORT` |
| Master service name | `frpp-master-v02` | — |
| Agent service name | `frpp-agent-v02` | — |

Common service management commands:

```bash
# Check status and logs (Linux systemd)
sudo systemctl status frpp-master-v02
sudo journalctl -u frpp-agent-v02 -f

# Restart or uninstall (uninstalling preserves /data/frpp-v02)
sudo frp-panel restart master
sudo frp-panel uninstall agent
```

## Option 2: Run with Docker

Before launching containers, verify that your image includes `agent` and `join`: either replace the placeholder tag below with a verified release tag, or build from the current repository checkout using `Dockerfile.standalone` (`docker build -f Dockerfile.standalone -t frp-panel:local .`) and set `IMAGE=frp-panel:local`:

```bash
# Option A: Build from the current source checkout (multi-stage frontend + Go build)
# docker build -f Dockerfile.standalone -t frp-panel:local .
# IMAGE=frp-panel:local

# Option B: Use a published tag (replace the placeholder with a verified tag containing agent)
IMAGE="vaalacat/frp-panel:REPLACE_WITH_VERIFIED_TAG"
docker run --rm "$IMAGE" --help
```

Confirm `master`, `agent`, and `join` appear in the output, then run both Master and Agent with that verified `$IMAGE`.

### Start the console (Master)

Generate a fresh random global secret rather than reusing a static example string:

```bash
APP_GLOBAL_SECRET=$(openssl rand -hex 24)
echo "Save your APP_GLOBAL_SECRET securely: $APP_GLOBAL_SECRET"

docker run -d \
  --name frpp-master-v02 \
  --restart unless-stopped \
  -p 9881:9881 \
  -p 9882:9882 \
  -v /data/frpp-v02:/data/frpp-v02 \
  -e MASTER_API_HOST=panel.example.com \
  -e MASTER_RPC_HOST=panel.example.com \
  -e APP_GLOBAL_SECRET="$APP_GLOBAL_SECRET" \
  "$IMAGE" master
```

### Start a node (Agent)

Because nodes bind forwarded ports and manage WireGuard TUN interfaces, `--network host` is recommended on Linux hosts. Pass `/dev/net/tun` and `NET_ADMIN` if using WireGuard, **and mount a persistent host directory with an explicit `--state-file`** so recreating or upgrading the container keeps the node's saved identity instead of re-enrolling a duplicate node:

```bash
sudo mkdir -p /etc/frpp-v02-agent

docker run -d \
  --name frpp-agent-v02 \
  --restart unless-stopped \
  --network host \
  --cap-add NET_ADMIN \
  --device /dev/net/tun \
  -v /etc/frpp-v02-agent:/data/agent \
  "$IMAGE" \
  agent \
  --state-file /data/agent/agent.json \
  --join-token <join-token> \
  --api-url http://<master-host>:9881 \
  --rpc-url grpc://<master-host>:9882 \
  --tls-insecure-skip-verify
```

> [!NOTE]
> **Containers without `/dev/net/tun` or `NET_ADMIN`**: Omit `--cap-add NET_ADMIN` and `--device /dev/net/tun` if you do not use WireGuard. In unprivileged containers that only need basic WireGuard peer forwarding, add `-e APP_USE_GVISOR_NET=true` (gVisor forwarding cannot route normal host or LAN subnet traffic).

### Run a node as a Kubernetes sidecar

In the console, go to **Nodes → Join node**, select **Kubernetes** and **Long-lived**, then enter a token purpose, a compatible image, and the Master API and RPC addresses reachable from the Pod. Generate and copy the YAML. Paste the container list item into `spec.template.spec.containers` in your Deployment, alongside the application container. The manifest contains the token in plain text in `FRPP_TOKEN`.

- **Fixed node:** Enter a name such as `prod-api-sidecar`, leave **Temporary node** unchecked, and use a single-replica Deployment for that logical instance. `AGENT_NAME` lets a replacement Pod reuse the node and its existing tunnel configuration without an identity volume. When Pods overlap during a rolling update, the last one to connect takes over the node identity. Do not use the same node name for replicas that should run concurrently.
- **Stateless replicas:** Leave the node name blank and check **Temporary node** to set `AGENT_EPHEMERAL` to `"true"`. Each Pod joins as a separate node. An offline node is hidden from the list after five minutes; if it has been offline for over an hour and has no attached resources, the next cleanup scan deletes it.

Revoke long-lived tokens under **Settings → API Tokens**. Nodes that have already joined are unaffected. New Pods without a saved identity can no longer join using the revoked token.

## Running behind Nginx / Caddy

To serve the console over HTTPS (such as `https://panel.example.com`), proxy requests to local port `9881` and pass WebSocket upgrade headers (used by browser terminals, live logs, and `ws`/`wss` node control):

```nginx
location / {
    proxy_pass http://127.0.0.1:9881;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
}
```

Set the matching public scheme and host in Master's `/etc/frpp-v02/.env` or container environment:

```ini
MASTER_API_SCHEME=https
MASTER_API_HOST=panel.example.com
APP_COOKIE_SECURE=true
```

If you prefer not to expose port `9882`, nodes can connect over `wss://panel.example.com/api/v2/wsgrpc` instead of `grpc://`.

## Common issues

- **Permission error creating `/data/frpp-v02/master.db`**: Your user lacks write access to `/data`. Create `/data/frpp-v02` and assign ownership (`sudo mkdir -p /data/frpp-v02 && sudo chown $USER /data/frpp-v02`), or point `DB_DSN` to a writable directory.
- **`specify master or agent as the service role`**: Always pass `master` or `agent` immediately after `install` (for example `frp-panel install agent ...`).

## Next step

Once installed, continue to [Connect your first device](/en/v2/getting-started/quickstart) to sign in and bring your first node online.
