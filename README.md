# eth-index-client

Real-time Ethereum blockchain indexer.

## Requirements

- Go 1.25+
- Postgres (required at runtime for block/transaction persistence and resume)

## Data model

`evm_client.transactions` stores **logical value movements**, not raw on-chain
transactions. Each row is either:

- a native ETH transfer (`token` is the zero address) when a successful
  transaction has `value > 0`, or
- a registered-token transfer decoded from receipt logs.

A token call with zero ETH therefore stores only its token row(s). Transactions
with no recognized value movement store nothing. When one on-chain transaction
yields multiple rows, each copies the full gas fee; sum fees only after
deduplicating by `(chain_id, tx_hash)`.

## Configuration

Configuration is layered (Spring Boot style):

1. Embedded defaults ([`internal/config/defaults.yml`](internal/config/defaults.yml))
2. Optional YAML overlay (`ETH_INDEX_CONFIG_FILE`, or `./config.yml` if present)
3. `${VAR}` / `${VAR:-fallback}` placeholders resolved from the process environment

Secrets (RPC URLs, database DSNs) stay in the environment; the YAML only
references them. The indexer also loads a local `.env` file when one exists
(or `ETH_INDEX_ENV_FILE`). Real environment variables take precedence over
values in env files.

```sh
cp .env.example .env
cp config.example.yml config.yml   # optional local overlay
$EDITOR .env
```

### Environment variables (secrets / path overrides)

| Variable | Required | Default | Purpose |
|----------|----------|---------|---------|
| `ETH_INDEX_RPC_URL_ETHEREUM` | yes (for run) | — | Ethereum JSON-RPC URL (chain id must be 1) |
| `DATABASE_URL` | yes (for run/migrate) | — | Postgres DSN (use `search_path=evm_client,public`) |
| `ETH_INDEX_HTTP_ADDR` | no | `:8080` | Health HTTP listen address |
| `ETH_INDEX_CONFIG_FILE` | no | `./config.yml` if present | Explicit YAML overlay path |
| `ETH_INDEX_ENV_FILE` | no | `.env` if present | Explicit env file path |

### YAML settings (non-secret tuning)

Defaults ship embedded; override via `config.yml` / `config.example.yml`:

| Key | Default | Purpose |
|-----|---------|---------|
| `active_chain` | `ethereum` | Which entry under `chains` this process indexes |
| `chains.<name>.chain_id` | `1` | EIP-155 chain id (verified on dial) |
| `chains.<name>.block_time` | `12s` | Poll cadence hint |
| `chains.<name>.finality_depth` | `64` | Finality / max reorg rewind depth |
| `chains.<name>.confirmations` | `0` | Blocks to stay behind the tip (`0` = live tip) |
| `chains.<name>.max_lag` | `100` | Max `tip - last_indexed` gap before starting fresh |
| `chains.<name>.max_blocks_per_tick` | `25` | Max new blocks processed per poll |
| `chains.<name>.trace_enabled` | `false` | Reserved for call-trace enrichment |
| `chains.<name>.start_block` | — | Start height when DB is empty/out of sync (else `tip - finality_depth`) |

The shipped defaults include **Ethereum mainnet** only. Adding another chain is a
YAML change; the binary still indexes a single `active_chain` per process.

`ETH_INDEX_CURSOR_PATH` / the file cursor are **removed**. Resume progress comes
from `MAX(block_number)` in `evm_client.blocks` for the chain.

Numeric env vars (`ETH_INDEX_START_BLOCK`, `ETH_INDEX_MAX_LAG`,
`ETH_INDEX_CONFIRMATIONS`, `ETH_INDEX_FINALITY_DEPTH`, `ETH_INDEX_TRACE_ENABLED`)
are **removed** — set the corresponding YAML keys instead.

### Tip-following and reorg handling

The indexer follows the chain **tip** so events are available with no
confirmation delay (`confirmations: 0`). Each poll it indexes up to
`target = tip - Confirmations`, writing new blocks with state `unfinalized`.

Because the tip is reorg-prone, every new block is checked for continuity: its
`parentHash` must equal the stored hash of the previous height. On a mismatch
the indexer walks back (comparing the node's canonical header hash against the
stored hash at each height) to the **common ancestor**, deletes the orphaned
blocks and their transactions, emits a reorg notification with a snapshot of
what was removed, and reprocesses the canonical chain forward. A reorg deeper
than `finality_depth` is refused with an error rather than silently
healed.

Once a block ages past `finality_depth` confirmations
(`block_number <= tip - FinalityDepth`) it is promoted to state `finalized` and
is no longer reorg-eligible.

### Resume / out-of-sync behavior

On startup the indexer reads `MAX(block_number)` from `evm_client.blocks`:

- If a max exists and `tip - last <= max_lag` → resume at `last + 1`
  (a reorg that happened while stopped is detected on the first block).
- Otherwise (empty table, or lag too large) → log `db out of sync` and **start
  fresh** at `start_block` if set, else `tip - finality_depth`
  (`safeHead`). `confirmations` only controls steady-state tip-following; the
  fresh-start height keeps a confirmation buffer so the first blocks have
  ancestors. Blocks between `last` and the new start are **not** backfilled.

`MAX(block_number)` is gap-blind: holes below the max are not detected. After a
crash or an out-of-sync jump, verify continuity (or backfill) before relying on
the table as a complete history.

### Health endpoints

While the indexer runs it serves:

- `GET /healthz` — liveness (always 200 while the process is up)
- `GET /readyz` — readiness (Postgres ping, RPC tip fetch, indexer initialized,
  successful tick within `3 × BlockTime`)
- `GET /metrics` — Prometheus metrics (see [Observability](#observability))

## Database

The indexer is backed by Postgres. A local instance is provided by
[`docker-compose.yml`](docker-compose.yml).

```sh
docker compose up -d postgres
make migrate-up        # apply all pending migrations
make migrate-version   # print current schema version
make migrate-down      # roll back exactly one migration
```

`DATABASE_URL` is required by both the indexer and the migrate subcommand —
the binary fails fast at startup if it is unset. For local development, keep it
in `.env`.

The `search_path=evm_client,public` query parameter routes user objects into
our dedicated `evm_client` schema (created by migration `0001`) while still
letting `schema_migrations` and `pg_catalog` resolve from `public`.

Migrations live in [`migrations/`](migrations) as numbered SQL files
(`NNNN_name.up.sql` / `NNNN_name.down.sql`) and are embedded into the
binary at build time, so the deployed indexer can run its own migrations
without shipping the SQL files alongside it.

## Run

```sh
make run
# or
go run ./cmd/indexer
```

Press `Ctrl-C` to stop; the process handles `SIGINT`/`SIGTERM` and shuts down
cleanly.

```sh
curl -s localhost:8080/healthz
curl -s localhost:8080/readyz
```

## Observability

The indexer exposes Prometheus metrics on `GET /metrics` (same port as the
health probes). A ready-made local stack lives in
[`observability/`](observability) and runs under a compose profile:

```sh
export ETH_INDEX_RPC_URL_ETHEREUM=https://your-node.example/v3/your-key
docker compose --profile observability up -d --build
```

| Service | URL | What it does |
|---|---|---|
| Grafana | http://localhost:3000 | Dashboards; opens on **eth-index-client: Indexer overview**. Anonymous view access; `admin` / `admin` to edit (`GRAFANA_ADMIN_PASSWORD` overrides) |
| Prometheus | http://localhost:9090 | Scrapes the indexer and postgres-exporter every 5s; evaluates alert rules |
| Loki + Alloy | (via Grafana) | Alloy tails the indexer container's JSON logs into Loki, with `level` as a label. Alloy's pipeline UI: http://localhost:12345 |
| postgres-exporter | (internal) | Postgres internals: database size, per-table row inserts |
| indexer | http://localhost:8080 | Built from the [`Dockerfile`](Dockerfile); `migrate` runs first as a one-shot |

Plain `docker compose up` still starts only Postgres and Valkey. Ports are bound
to `127.0.0.1`. Stop with `docker compose --profile observability down`
(add `-v` to drop the stored metrics, logs and database).

### Metrics

All indexer series are prefixed `eth_index_`:

| Metric | Type | Meaning |
|---|---|---|
| `chain_head_block` | gauge | Latest block the RPC node reports |
| `indexed_block` | gauge | Highest block committed to Postgres |
| `finalized_block` | gauge | Finality line (`head - finality_depth`) |
| `last_successful_tick_timestamp_seconds` | gauge | Unix time of the last poll without error |
| `ticks_total{result}` | counter | Polls, `ok` or `error` |
| `tick_duration_seconds` | histogram | One poll: read head, fetch + persist blocks, finalize |
| `blocks_processed_total` | counter | Blocks committed (blocks replayed after a reorg count again) |
| `value_movements_total{asset}` | counter | Logical rows written, `native` or `token` |
| `block_value_movements` | histogram | Rows per block |
| `block_fetch_duration_seconds` | histogram | Fetch + decode one block from RPC |
| `block_persist_duration_seconds` | histogram | Write one block and its rows to Postgres |
| `blocks_finalized_total` | counter | Blocks promoted to `finalized` |
| `reorgs_total`, `reorg_depth_blocks` | counter, histogram | Reorgs rewound and how many blocks each orphaned |
| `rpc_requests_total{method,result}` | counter | JSON-RPC calls by method, `ok` or `error` |
| `rpc_request_duration_seconds{method}` | histogram | JSON-RPC latency by method |
| `db_pool_*` | gauge, counter | pgxpool connections (acquired, idle, max) and acquire waits |
| `build_info{version,chain,chain_id}` | gauge | Always 1; identifies the running binary |

Go runtime and process metrics (`go_*`, `process_*`) are included too. Lag is
derived in queries as `eth_index_chain_head_block - eth_index_indexed_block`.

### Alerts

[`observability/prometheus/alerts.yml`](observability/prometheus/alerts.yml)
defines `IndexerDown`, `IndexerStalled` (no good tick for 60s),
`IndexerLagging` (>10 blocks behind for 5m), `RPCErrorRateHigh` (>5% for 5m)
and `ReorgDetected`. They show in Prometheus and Grafana; no Alertmanager is
wired, so nothing is sent anywhere.

## CLI

```sh
./bin/indexer version   # print binary version (from git describe at build time)
./bin/indexer chains    # list registered chains: "<name> <chainID>" per line
```

## VPS Deployment

For a VPS, prefer a service manager owned env file over manually exporting
variables in a shell. A typical systemd setup looks like this:

```ini
# /etc/eth-index-client/indexer.env
ETH_INDEX_RPC_URL_ETHEREUM=https://your-node.example/v3/your-key
DATABASE_URL=postgres://user:password@127.0.0.1:5432/evm_client?sslmode=disable&search_path=evm_client,public
ETH_INDEX_HTTP_ADDR=:8080
# Optional: ETH_INDEX_CONFIG_FILE=/etc/eth-index-client/config.yml
```

```ini
# /etc/systemd/system/eth-index-client.service
[Unit]
Description=Ethereum index client
After=network-online.target postgresql.service
Wants=network-online.target

[Service]
Type=simple
User=eth-index
WorkingDirectory=/opt/eth-index-client
EnvironmentFile=/etc/eth-index-client/indexer.env
ExecStart=/opt/eth-index-client/bin/indexer
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
```

Then run migrations once during deploy:

```sh
sudo systemctl daemon-reload
sudo -u eth-index env ETH_INDEX_ENV_FILE=/etc/eth-index-client/indexer.env /opt/eth-index-client/bin/indexer migrate up
sudo systemctl enable --now eth-index-client
```

Keep `/etc/eth-index-client/indexer.env` readable only by root and the service
user because RPC URLs and database URLs usually contain secrets.

If the process was down long enough that `tip - last_indexed > max_lag`,
it will start fresh at `safeHead` (or `start_block`). To backfill the
skipped range, run a one-off with `start_block` set to the first missing
height (and ensure `max_lag` covers the remaining gap), or insert/repair rows
manually before restarting.

## Build

```sh
make build          # produces ./bin/indexer
./bin/indexer
```

The version string is injected at link time from `git describe`. Override with
`make build VERSION=v0.1.0`.

## Develop

```sh
make fmt            # gofmt -s -w .
make vet            # go vet ./...
make test           # go test -race -count=1 ./...
make tidy           # go mod tidy
```

## Layout

```
cmd/
  indexer/          # main package, thin entrypoint + subcommand dispatch
internal/
  banner/           # startup banner rendering
  config/           # YAML defaults + overlay loader (${VAR} interpolation)
  ethrpc/           # go-ethereum ethclient wrapper
  handler/          # block sinks (Postgres writer, logger)
  health/           # /healthz, /readyz (+ /metrics) HTTP server
  indexer/          # poll loop + resume logic
  metrics/          # Prometheus collectors (indexer, RPC, DB pool)
  processor/        # block enrichment
  store/            # pgxpool, migrations, progress, inserts
migrations/         # numbered SQL migrations (embedded into the binary)
observability/      # Prometheus, Grafana, Loki/Alloy config for the compose profile
docs/               # design notes, chat transcripts, product docs
.github/workflows/  # CI
```

`cmd/` holds binary entrypoints. `internal/` holds packages that are private to
this module (the Go toolchain enforces this). Anything intended to be importable
by other modules would live at the module root or under a top-level package
directory; we don't have any such packages yet.

## Contributing

See [`CONTRIBUTING.md`](CONTRIBUTING.md).
