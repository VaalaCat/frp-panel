# Agent Configuration

Every managed machine—whether it acts as a public gateway, an internal tunnel connector, a WireGuard peer, or a Worker host—runs `frp-panel agent`.

> [!TIP]
> For typical setups, enroll nodes using the console-generated **Join node** or **Install as a service** commands rather than populating every variable manually. Adjust the flags below when deploying in restricted containers, hardening sensitive hosts, or overriding `workerd` paths.

## Identity and transport

The console's **Install as a service** command writes `AGENT_ID` and `AGENT_SECRET` to the Agent environment file at `/etc/frpp-v02/agent.env` on Linux and macOS, or `%ProgramData%\frpp-agent-v02\.env` on Windows. For a manual systemd installation, pass the same `--state-file /etc/frpp/agent.json` to `join` and `install agent`.

| Variable / CLI Flag | Default | Description |
| --- | --- | --- |
| `AGENT_ID` / `--id` (`-i`) | empty | Unique Agent ID (automatically saved by `frp-panel join`) |
| `AGENT_SECRET` / `--secret` (`-s`) | empty | Agent authentication secret |
| `AGENT_API_URL` / `--api-url` | empty | Master HTTP/HTTPS URL |
| `AGENT_RPC_URL` / `--rpc-url` | empty | Master RPC URL (`grpc://`, `ws://`, or `wss://`) |
| `AGENT_TLS_RPC` | `true` | Enable TLS for the gRPC control connection |
| `AGENT_TLS_INSECURE_SKIP_VERIFY` | `false` | Skip TLS certificate verification on RPC |
| `AGENT_EPHEMERAL` / `--ephemeral` | `false` | Hide temporary Agents automatically after 5 minutes offline |
| `--join-token` (`-j`) | empty | Token created in the console to auto-enroll on startup |
| `AGENT_STATE_FILE` / `--state-file` | `frpp/agent.json` under the user's config directory (`~/.config/frpp/agent.json` on most Linux systems) | Persisted identity JSON path. Use `/etc/frpp/agent.json` for manual system service installations |

## Feature flags

Lock down sensitive control-plane capabilities individually on untrusted or multi-tenant hosts:

| Variable | Default | Description |
| --- | --- | --- |
| `AGENT_FEATURES_ENABLE_FUNCTIONS` | `true` | Allow running edge `workerd` JavaScript functions |
| `AGENT_FEATURES_ENABLE_REMOTE_SHELL` | `true` | Allow interactive browser PTY sessions under Operations → Debug |
| `AGENT_FEATURES_ENABLE_REMOTE_DIAL` | `true` | Allow remote dialing via `frp-panel dial` |

## WireGuard TUN mode

| Variable | Default | Description |
| --- | --- | --- |
| `APP_USE_GVISOR_NET` | `false` | `false` uses kernel System TUN; set `true` in unprivileged containers without `/dev/net/tun` or `NET_ADMIN` (gVisor cannot route normal host or LAN subnet traffic) |

## Workerd runtime

| Variable | Default | Description |
| --- | --- | --- |
| `AGENT_WORKER_WORKERD_BINARY_PATH` | empty | Explicit path to a preinstalled `workerd` executable |
| `AGENT_WORKER_WORKERD_WORK_DIR` | `/tmp/frpp-v02/agent/workerd` | Worker scratch directory |
| `AGENT_WORKER_WORKERD_DOWNLOAD_URL_USE_PROXY` | `true` | Apply proxy settings when downloading `workerd` |
| `AGENT_WORKER_WORKERD_DOWNLOAD_URL_LINUX_ARM64` | v1.20250505.0 arm64 asset | Override URL for Linux ARM64 |
| `AGENT_WORKER_WORKERD_DOWNLOAD_URL_LINUX_X86_64` | v1.20250505.0 x86_64 asset | Override URL for Linux x86_64 |
