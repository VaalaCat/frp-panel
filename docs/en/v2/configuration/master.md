# Master Configuration

Master stores node, service, gateway, connector, WireGuard network, and Worker definitions in SQLite or MySQL, pushes desired configurations to connected nodes, aggregates status and telemetry, and serves the Web console alongside `/api/v2/*` HTTP/WS endpoints.

> [!TIP]
> Before going live, focus on two essentials: set **`MASTER_RPC_HOST` and `MASTER_API_HOST`** to addresses your nodes can reach, and **replace `APP_GLOBAL_SECRET` with a freshly generated random secret**.

## Listeners and public endpoints

| Variable | Default | Description |
| --- | --- | --- |
| `MASTER_API_PORT` | `9881` | Web console, `/api/v2/*` HTTP API, and WebSocket listener port |
| `MASTER_API_HOST` | empty | Public host/IP behind a proxy or CDN used to build node join commands |
| `MASTER_API_SCHEME` | `http` | External scheme (`http` or `https` when terminated at a TLS proxy) |
| `MASTER_RPC_HOST` | `127.0.0.1` | Reachable IP or hostname advertised to Agents for gRPC control |
| `MASTER_RPC_PORT` | `9882` | Master gRPC control port |
| `MASTER_CACHE_SIZE` | `10` | In-memory cache limit in MiB |

## Database and security

| Variable | Default | Description |
| --- | --- | --- |
| `DB_TYPE` | `sqlite3` | Database backend (`sqlite3`, `mysql`, etc.) |
| `DB_DSN` | `/data/frpp-v02/master.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)` | SQLite file path or MySQL DSN |
| `APP_GLOBAL_SECRET` | `frp-panel` | Global secret for signing sessions and deriving credentials; **always replace with a strong random value** (for example `openssl rand -hex 24`) |
| `APP_ENABLE_REGISTER` | `false` | When `false`, only the initial administrator account can register |
| `APP_COOKIE_NAME` | `frpp-v02-cookie` | Session cookie name |
| `APP_COOKIE_AGE` | `86400` | Session cookie max age in seconds |
| `APP_COOKIE_PATH` | `/` | Session cookie path |
| `APP_COOKIE_DOMAIN` | empty | Session cookie domain |
| `APP_COOKIE_SECURE` | `false` | Set `true` when serving over HTTPS |
| `APP_COOKIE_HTTP_ONLY` | `true` | Prevent browser JavaScript from reading the session cookie |
| `APP_GITHUB_PROXY_URL` | `https://ghfast.top/` | GitHub proxy prefix used by upgrade and asset downloaders |

## Log and statistics database

`DB_TYPE` and `DB_DSN` select the core database. Master writes FRP traffic and WireGuard route-change history to a separate log and statistics database. Both databases support `sqlite3`, `mysql`, and `postgres`.

| Variable | Default | Description |
| --- | --- | --- |
| `DB_LOGDB_TYPE` | empty | Inherits the core driver when only the statistics DSN is set. Uses SQLite when both settings are empty |
| `DB_LOGDB_DSN` | empty | SQLite can derive its file path. For MySQL or PostgreSQL, supply the DSN of a separate database created in advance |

When the core uses a SQLite file, Master creates the statistics file in the same directory. It replaces the core filename extension with `-log.db` and preserves the DSN query parameters. The default file is `/data/frpp-v02/master-log.db`. A MySQL or PostgreSQL core also uses that local SQLite file when both statistics settings are empty, with WAL and foreign keys enabled. In containers, mount a dedicated persistent volume for each Master's default `/data/frpp-v02` or custom SQLite directory.

The following settings put the statistics file on a dedicated volume.

```dotenv
DB_LOGDB_TYPE=sqlite3
DB_LOGDB_DSN=/data/frpp-stats/master-log.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)
```

To share statistics across multiple Masters of the same deployment, point each Master at the same pre-created MySQL or PostgreSQL statistics database. It can share a database server with the core and must have a distinct database name.

```dotenv
DB_TYPE=mysql
DB_DSN=frpp:password@tcp(db.example.com:3306)/frpp?parseTime=true
DB_LOGDB_TYPE=mysql
DB_LOGDB_DSN=frpp:password@tcp(db.example.com:3306)/frpp_log?parseTime=true
```

On upgrade from a single database, the old traffic and route-event tables stay in the core as an archive. The statistics database starts empty. Connected Agents that still hold their counters can report traffic for their last seven local calendar days. This is the reporting window, so the 30-day traffic chart will initially have gaps. Older WireGuard route events remain in the archived table.

To keep a continuous history, stop writes and copy every column from both tables offline after the statistics schema has been created and while the target tables are empty. Preserve event IDs and adjust the target auto-increment sequence. Before resuming writes, reconcile row counts, daily inbound and outbound bytes per owner, and event counts per network.

## Logging and diagnostics

| Variable | Default | Description |
| --- | --- | --- |
| `LOGGER_DEFAULT_LOGGER_LEVEL` | `info` | Core `frp-panel` log level |
| `LOGGER_FRP_LOGGER_LEVEL` | `info` | Embedded FRP log level |
| `LOGGER_HISTORY_DIR` | empty | Directory for persisted node log history |
| `LOGGER_HISTORY_MAX_MB` | `64` | Log history retention cap in MiB |
| `IS_DEBUG` | `false` | Enable verbose debug output |
| `DEBUG_PROFILER_ENABLED` | `false` | Expose Go pprof endpoint |
| `DEBUG_PROFILER_PORT` | `6961` | pprof listener port |
| `HTTP_PROXY` | empty | Outbound HTTP/HTTPS proxy |
