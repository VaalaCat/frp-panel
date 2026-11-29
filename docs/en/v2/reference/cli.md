# CLI Reference

A single `frp-panel` executable contains every subcommand for running the Master control plane (`master`), operating nodes (`agent`), enrolling hosts (`join`), dialing internal targets (`dial`), managing OS services (`install`, etc.), and self-upgrading (`upgrade`). Run `frp-panel --help` to confirm all subcommands are present in your binary.

## `master`

Launch the Master control plane (Web console, HTTP API, gRPC server, and state store):

```bash
frp-panel master
```

Configured via `MASTER_*`, `DB_*`, `APP_*`, and `LOGGER_*` environment variables or `/etc/frpp-v02/.env` (see [Master Configuration](../configuration/master) and [Configuration Overview](../configuration/overview)).

## `join`

Bind a host to Master using a Join Token and persist its identity into `--state-file` so subsequent `frp-panel agent` runs reconnect automatically:

```bash
frp-panel join -j <join-token> --api-url https://panel.example.com
```

Flags:

- `-j`, `--join-token`: Token created in **Nodes → Join node** in the Web console.
- `--api-url`: Master HTTP/HTTPS base URL.
- `--rpc-url`: Optional explicit `grpc://`, `ws://`, or `wss://` RPC endpoint.
- `--state-file`: Output identity JSON path. It defaults to `frpp/agent.json` under the current user's config directory. When manually installing a system service that runs as `root`, pass the same `/etc/frpp/agent.json` path to `join` and `install agent`.
- `--ephemeral`: Register as an ephemeral node hidden 5 minutes after going offline.

## `agent`

Run the node daemon to connect to Master and manage Gateways (FRPS), Connectors (FRPC), WireGuard, Workers, remote shell, and remote dial:

```bash
frp-panel agent
```

Flags:

- `--state-file`: Path to load or persist `agent.json`.
- `-j`, `--join-token`: Enroll automatically on startup if no identity exists yet.
- `-i`, `--id`, `-s`, `--secret`: Explicit node credentials.
- `--api-url`, `--rpc-url`: Override Master connection URLs.
- `--ephemeral`: Run as an ephemeral node.

## `dial <agentID>`

Tunnel traffic through the control plane to any TCP/UDP target reachable from an online node, via a local listening port or `stdio`:

```bash
# Local listener mode
frp-panel dial <agentID> --target 127.0.0.1:22 --listen 127.0.0.1:2222 --api https://panel.example.com --token <bearer-token>

# stdio mode (omit --listen)
frp-panel dial <agentID> --target 10.0.0.5:5432 --net tcp --api https://panel.example.com
```

Flags: `--target`, `--net`, `--listen`, `--token` (defaults to `FRPP_TOKEN`), `--api`.

## Service lifecycle

To install, remove, or control a system service, pass `master` or `agent` to `install`, `uninstall`, `start`, `stop`, or `restart`. The corresponding service names are `frpp-master-v02` and `frpp-agent-v02`.

The console's **Install as a service** command writes `AGENT_ID` and `AGENT_SECRET` to `/etc/frpp-v02/agent.env` on Linux and macOS or `%ProgramData%\frpp-agent-v02\.env` on Windows. For a manual systemd installation, run `join --state-file /etc/frpp/agent.json` to save credentials before running `install agent` as shown below.

```bash
# Extra flags after the role are baked into the service definition
sudo frp-panel install agent --state-file /etc/frpp/agent.json
sudo frp-panel start agent
sudo frp-panel restart agent
sudo frp-panel stop agent
sudo frp-panel uninstall agent
```

## `upgrade` & `version`

Replace the binary in place with optional `.bak` backup and system service restart:

```bash
sudo frp-panel upgrade \
  --download-url https://releases.example.com/frp-panel-linux-amd64 \
  --service-name frpp-agent-v02
```

Flags for `upgrade`:

- `-v`, `--version`: Target release tag (default `latest`; if pulling from GitHub Releases, verify the target tag ships the current unified `agent` build).
- `--download-url`: Direct download URL (highest priority, bypasses GitHub proxy).
- `--use-github-proxy` / `--github-proxy`: Download via a GitHub proxy prefix.
- `--http-proxy`: HTTP/HTTPS proxy (defaults to `HTTP_PROXY`).
- `--bin`: Binary path to overwrite (defaults to the running executable).
- `--no-backup`: Skip creating a `.bak` backup before replacement.
- `--service-name`: Service to restart afterward (`frpp-master-v02` or `frpp-agent-v02`); pair with `--restart-service=false` to swap the binary without restarting immediately.
- `--workdir`: Temporary directory for upgrade locks and plans.
- `frp-panel upgrade status`: Show the status of the latest background upgrade run.
- `frp-panel version`: Print version metadata.
