# Upgrading from v1 & Database Migration

If you currently run legacy **v1 (`v0.1.x`)** with separate `server` and `client` deployments, this page guides you through migrating existing tunnels and node records safely into the unified **`agent`** deployment model using the in-browser SQLite converter below.

Current builds isolate default ports (`9881`/`9882`), config directory (`/etc/frpp-v02/.env`), database path (`/data/frpp-v02/master.db`), session cookie (`frpp-v02-cookie`), and systemd units (`frpp-master-v02` / `frpp-agent-v02`) from `v1`. Because nothing collides on control-plane files or ports, the recommended upgrade path is **install side-by-side → migrate `master.db` in your browser → enroll nodes → retire `v1`**.

## Recover from an accidental upgrade to v2

If v2 Master detects a v1 (`v0.1.x`) database, it stops startup and leaves the original database untouched. To continue upgrading, convert a copy of the SQLite database with the tool below and start v2 with the downloaded file. To restore v1, keep the original volume and database configuration and follow the steps for your deployment:

- **Docker**: Pin the image to `vaalacat/frp-panel:v0.1.37` and recreate the container. With Compose, update `image` and run `docker compose up -d`.
- **systemd**: Restore the v0.1.37 binary and run `systemctl restart <service-name>` using the original Master unit name. For a user unit, use `systemctl --user restart <service-name>`.
- **Manual installation**: Restore the v0.1.37 binary and restart Master with its original configuration.

## Step-by-step parallel upgrade

1. **Keep your running v1 setup untouched**: Copy a backup of your existing `v1` `master.db` instead of modifying the live file.
2. **Convert the database locally**: Use the browser tool below. It runs `sql.js` inside WebAssembly **entirely on your device**—nothing is uploaded over the network.
3. **Deploy the new Master alongside `v1` (or on a new host)**:
   - Install the current binary or Docker image following [Installation](./install).
   - It listens on `9881` (Web/API) and `9882` (gRPC), uses `/etc/frpp-v02/.env`, `/data/frpp-v02/master.db`, and systemd unit `frpp-master-v02`.
   - Place the converted `master.db` at `/data/frpp-v02/master.db` before starting `frpp-master-v02`.
4. **Enroll nodes as `agent` instances**:
   - Sign into the new console at `http://<host>:9881` to review migrated tunnels and records.
   - Install and enroll `frpp-agent-v02` on each machine following [Installation](./install) and [Quickstart](./quickstart).
5. **Retire v1 after traffic verification**: Stop and uninstall legacy `frpp-master`, `frpp-server`, and `frpp-client` units.

> [!WARNING]
> **Coexisting on the same host**: `v1` control-plane endpoints (`9000`/`9001`, `/api/v1/*`) do not conflict with `9881`/`9882` and `/api/v2/*`. Just make sure old and new tunnels do not bind the exact same public service port (such as `:8080` or `:2222`) simultaneously during cutover.

## In-browser SQLite migration tool

Select a copy of your legacy `master.db` to inspect record counts, review compatibility warnings, and download a converted SQLite database:

<SQLiteMigration locale="en" />
