# Connect Your First Device

By the end of this page, you will have a running `frp-panel` console, an administrator account, and your first machine showing as **Online** under **Nodes**.

## Prerequisites

1. `frp-panel` installed on your console host and target node (see [Install the console & nodes](/en/v2/getting-started/install)).
2. Firewall / security group ports TCP `9881` (Web UI) and TCP `9882` (gRPC control) reachable on the console host.
3. At least one host to enroll (you can start with the console host itself, another machine behind NAT, or both).

## Step 1: Start the console and register an admin

On your console host, create `/etc/frpp-v02` and `/data/frpp-v02`, grant your current user ownership of the new `/data/frpp-v02` directory if running `frp-panel master` directly without `root` (or configure `DB_DSN` / run it as a system service via [Install](/en/v2/getting-started/install)), and write a freshly generated secret (`203.0.113.10` is a documentation IP—replace it with your server IP or domain):

```bash
sudo mkdir -p /etc/frpp-v02 /data/frpp-v02
sudo chown "$USER" /data/frpp-v02
APP_GLOBAL_SECRET=$(openssl rand -hex 24)
cat <<EOF | sudo tee /etc/frpp-v02/.env
MASTER_API_HOST=203.0.113.10
MASTER_RPC_HOST=203.0.113.10
APP_GLOBAL_SECRET=${APP_GLOBAL_SECRET}
EOF
```

Start the console in the foreground to watch startup logs (switch to `sudo frp-panel install master && sudo frp-panel start master` from [Install](/en/v2/getting-started/install) once verified):

```bash
frp-panel master
```

Open `http://203.0.113.10:9881` in your browser:

1. Open the registration page and create the initial administrator account with your own strong password (`APP_ENABLE_REGISTER` defaults to `false`, which still permits creating the very first user when no accounts exist).
2. Sign in to reach **Overview**, and confirm the **Node connection addresses** section displays the expected `API` and `RPC` URLs.

## Step 2: Generate a join command

In the left sidebar, open **Network → Nodes**:

1. Click **Join node** in the top-right corner.
2. Check the dialog settings:
   - **Operating system**: choose your target machine's OS (`Linux`, `macOS`, or `Windows`).
   - **Master API URL** and **Master RPC URL**: confirm the target host can reach them (for example `http://203.0.113.10:9881` and `grpc://203.0.113.10:9882`, or `wss://panel.example.com/api/v2/wsgrpc` behind HTTPS without opening `9882`).
   - **Binary file path**: change to `frp-panel` if placed in your `PATH` (or keep `.\frp-panel.exe` / full path on Windows).
3. Click **Generate join command** and copy the `-j <join-token>` and URLs—or use **Nodes → Create node → Connection & credentials → Install as a service** if you prefer a complete service setup script.

> [!TIP]
> Creating a named node upfront under **Nodes → Create node** lets you pick **Install as a service** on its **Connection & credentials** tab so the console outputs a single consistent command for service installation.

## Step 3: Enroll and start the node

Choose **either** foreground testing (Option A) **or** a system service (Option B). Keep the `agent.json` identity path consistent across `join` and `agent`:

### Option A: Test in the foreground as your current user

```bash
# 1. Register this host and save credentials in your user config directory (frpp/agent.json)
frp-panel join \
  -j <your-join-token> \
  --api-url http://203.0.113.10:9881 \
  --rpc-url grpc://203.0.113.10:9882 \
  --tls-insecure-skip-verify

# 2. Start the node daemon (subsequent foreground runs only need this line)
frp-panel agent
```

### Option B: Run as a background system service (recommended for servers)

The command generated under **Nodes → Connection & credentials → Install as a service** writes `AGENT_ID` and `AGENT_SECRET` to `/etc/frpp-v02/agent.env` on Linux and macOS or `%ProgramData%\frpp-agent-v02\.env` on Windows.

> [!IMPORTANT]
> For a manual systemd installation, pass the same `--state-file /etc/frpp/agent.json` to `join` and `install agent`. If you omit `--state-file`, `join` writes to `~/.config/frpp/agent.json` for the user running it, and the service running as `root` reads `/root/.config/frpp/agent.json` by default.

```bash
# Write credentials to the same file the system service will read
sudo frp-panel join \
  --state-file /etc/frpp/agent.json \
  -j <your-join-token> \
  --api-url http://203.0.113.10:9881 \
  --rpc-url grpc://203.0.113.10:9882 \
  --tls-insecure-skip-verify

sudo frp-panel install agent --state-file /etc/frpp/agent.json
sudo frp-panel start agent
```

## Verify it worked

1. Terminal output (or `sudo journalctl -u frpp-agent-v02 -f`) reports a connected session to Master without repeated retry errors.
2. In **Network → Nodes**, the machine appears with a green **Online** status badge.
3. Click the node name to view **Node details**: program version, runtime platform, connection source address, and control request latency.

## Common issues

- **Cannot reach `grpc://...:9882`**: Open TCP `9882` in your firewall/security group, or switch the RPC URL to `ws://<host>:9881/api/v2/wsgrpc` (`wss://.../api/v2/wsgrpc` behind HTTPS) to tunnel RPC over the HTTP port.
- **`agent id and secret are required` after installing the service**: This usually happens when you run `join` as a regular user and then install the service without `--state-file`, leaving the service running as `root` unable to find that user's `~/.config/frpp/agent.json`. Follow Option B above and pass the same `--state-file /etc/frpp/agent.json` to `join` and `install agent`.
- **`saved agent belongs to a different Master`**: An older `agent.json` at that path points to another Master. Delete it if no longer needed, or pass a distinct `--state-file` path.

## Choose what to do next

With your first node online (for public port forwarding or websites, connect your public gateway host as a node as well), follow the guide for your task:

- **Expose a local website or port publicly** → [Publish an internal website](/en/v2/guides/services) · [Forward TCP & UDP ports](/en/v2/guides/ports)
- **Link machines in a private network** → [Connect two devices with WireGuard](/en/v2/guides/wireguard)
- **Deploy a JavaScript function** → [Deploy your first Worker](/en/v2/guides/workers)
