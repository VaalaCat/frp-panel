# Operations, Upgrades, and Diagnostics

Use **Operations → Debug**, node management actions in the console, and the `frp-panel dial` / `upgrade` commands to inspect live behavior, roll out updates, and troubleshoot connectivity.

## Live logs and interactive terminal (Debug)

Open **Debug** under **Operations** in the sidebar and choose an online node:

1. **Logs**:
   - Stream logs in real time (**Following**) or **Pause scrolling**, filter by **Log package**, search text, **Load earlier logs**, or click **Download all buffered logs**.
2. **Terminal**:
   - Opens an interactive remote shell (PTY) to the node over the authenticated control channel—helpful for checking `ss -tulnp`, firewall rules, or configuration files without exposing SSH publicly.
   - To disable remote shell access on sensitive machines, set `AGENT_FEATURES_ENABLE_REMOTE_SHELL=false` in the node's environment and restart the agent (default is `true`).

![Console Debug page showing live logs and remote shell](/images/v2/operations/en-debug.png)

*Operations → Debug combines per-node live log filtering with an interactive remote terminal*

## Reach remote internal targets with `frp-panel dial`

When you want to verify connectivity from an online node to an internal target—or quickly bridge a single internal port to your workstation without creating a permanent gateway service—use `frp-panel dial`:

```bash
# Connect stdio through the node to an internal TCP target
frp-panel dial <node-id> \
  --api https://panel.example.com \
  --token <your-api-token> \
  --target 192.168.10.20:80

# Or open a temporary local listener forwarded through that node
frp-panel dial <node-id> \
  --api https://panel.example.com \
  --token <your-api-token> \
  --target 127.0.0.1:5432 \
  --listen 127.0.0.1:15432
```

- Set `AGENT_FEATURES_ENABLE_REMOTE_DIAL=false` on a node to disable remote dialing (default is `true`).
- See [CLI Reference](../reference/cli) for all `dial` flags (such as `--net` and TLS options).

## Upgrading nodes

### Option 1: Remote upgrade from the console (binary / service installs)

In **Nodes**:

1. Click **Remote upgrade** on a single online node, or select up to 100 online nodes and click **Bulk upgrade**.
2. Configure **Download source**:
   - **GitHub release**: enter the target release tag, optionally enabling **Use GitHub proxy** / **GitHub proxy URL** or **HTTP proxy URL**.
   - **Direct download URL**: provide a complete `http://` or `https://` executable URL.
3. Configure **Service and backup**:
   - **Service name**: enter `frpp-agent-v02` if the node was installed as a system service with `frp-panel install agent`; leave empty if it runs without system service management.
   - Keep **Back up the old executable** and **Restart the service after replacement** enabled unless you plan to restart manually.
4. Click **Dispatch upgrade**. Restarting the agent service briefly interrupts the control connection and hosted workloads on that node. Verify the updated **Program version** in node details after it reconnects.

> [!WARNING]
> **Container deployments**: Do not use Remote upgrade for Docker, Compose, or Kubernetes deployments—update the container image through your container platform instead.

### Option 2: Upgrade on the node CLI

Run `frp-panel upgrade` directly on the machine (works for both Master and Agent binaries):

```bash
# Check available flags
frp-panel upgrade --help

# Example: replace binary from a direct URL and restart frpp-agent-v02
sudo frp-panel upgrade \
  --download-url https://releases.example.com/frp-panel-linux-amd64 \
  --service-name frpp-agent-v02
```

Inspect the result of the latest background upgrade task with `frp-panel upgrade status`.

## Disabling workloads, checking sync state, and removing a node

Under **Nodes → Node details**:

- **Workload control (Node settings → Disable / Enable node workloads)**:
  Stops every hosted workload on that node (connectors, gateways, WireGuard interfaces, and Workers) while keeping control connectivity alive so you can still inspect logs and open the remote shell. Re-enabling node workloads does not automatically start individual services or instances that were stopped separately.
- **Instances & runtime state**:
  Check **Instances** to compare target configuration versions against the node's latest applied report timestamps.
- **Delete node**:
  Revokes the node's credentials in the panel and disconnects it, without uninstalling files on the host machine. To remove the system service on the host itself, run:

```bash
sudo frp-panel uninstall agent
```

Then remove its saved `agent.json` identity file (or custom `--state-file` path) if you want a clean slate.
