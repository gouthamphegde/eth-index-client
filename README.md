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

The indexer reads configuration from the process environment and also loads a
local `.env` file when one exists in the working directory. Set
`ETH_INDEX_ENV_FILE=/path/to/file` to load a different env file instead. Real
environment variables take precedence over values in env files, which keeps
local development convenient while still working cleanly under CI or systemd.

```sh
cp .env.example .env
$EDITOR .env
```

| Variable | Required | Default | Purpose |
|----------|----------|---------|---------|
| `ETH_INDEX_RPC_URL_ETHEREUM` | yes | — | Ethereum JSON-RPC URL (chain id must be 1) |
| `DATABASE_URL` | yes | — | Postgres DSN (use `search_path=evm_client,public`) |
| `ETH_INDEX_HTTP_ADDR` | no | `:8080` | Health HTTP listen address |
| `ETH_INDEX_START_BLOCK` | no | — | Start height when DB is empty/out of sync (else `tip - FinalityDepth`) |
| `ETH_INDEX_MAX_LAG` | no | `100` | Max `tip - last_indexed` gap before starting fresh |
| `ETH_INDEX_CONFIRMATIONS` | no | `0` | Blocks to stay behind the tip. `0` follows the live tip |
| `ETH_INDEX_FINALITY_DEPTH` | no | `64` | Confirmations after which a block is marked finalized; also caps reorg rewind depth |
| `ETH_INDEX_TRACE_ENABLED` | no | `false` | Reserved for call-trace enrichment |
| `ETH_INDEX_OBSERVABILITY_ENABLED` | no | `false` | Export metrics, traces, and logs over OTLP/HTTP |

The current built-in registry ships with **Ethereum mainnet** only. The RPC URL
variable name follows the pattern `ETH_INDEX_RPC_URL_<UPPER(CHAIN)>`. Built-in
defaults (chain id, finality depth, expected block time) live in
[`internal/config`](internal/config/config.go).

`ETH_INDEX_CURSOR_PATH` / the file cursor are **removed**. Resume progress comes
from `MAX(block_number)` in `evm_client.blocks` for the chain.

### Tip-following and reorg handling

The indexer follows the chain **tip** so events are available with no
confirmation delay (`ETH_INDEX_CONFIRMATIONS=0`). Each poll it indexes up to
`target = tip - Confirmations`, writing new blocks with state `unfinalized`.

Because the tip is reorg-prone, every new block is checked for continuity: its
`parentHash` must equal the stored hash of the previous height. On a mismatch
the indexer walks back (comparing the node's canonical header hash against the
stored hash at each height) to the **common ancestor**, deletes the orphaned
blocks and their transactions, emits a reorg notification with a snapshot of
what was removed, and reprocesses the canonical chain forward. A reorg deeper
than `ETH_INDEX_FINALITY_DEPTH` is refused with an error rather than silently
healed.

Once a block ages past `ETH_INDEX_FINALITY_DEPTH` confirmations
(`block_number <= tip - FinalityDepth`) it is promoted to state `finalized` and
is no longer reorg-eligible.

### Resume / out-of-sync behavior

On startup the indexer reads `MAX(block_number)` from `evm_client.blocks`:

- If a max exists and `tip - last <= ETH_INDEX_MAX_LAG` → resume at `last + 1`
  (a reorg that happened while stopped is detected on the first block).
- Otherwise (empty table, or lag too large) → log `db out of sync` and **start
  fresh** at `ETH_INDEX_START_BLOCK` if set, else `tip - FinalityDepth`
  (`safeHead`). `Confirmations` only controls steady-state tip-following; the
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

### Grafana Cloud observability

The indexer can export OpenTelemetry metrics, traces, and logs directly to the
Grafana Cloud OTLP gateway. Export is opt-in, so local development and existing
deployments do not attempt network calls unless explicitly enabled.

Create a Grafana Cloud access policy token with MetricsPublisher,
TracesPublisher, and LogsPublisher scopes. Copy the OTLP endpoint and instance
ID from **Connections → OpenTelemetry**, then set:

```sh
ETH_INDEX_OBSERVABILITY_ENABLED=true
OTEL_EXPORTER_OTLP_ENDPOINT=https://otlp-gateway-prod-<region>.grafana.net/otlp
# base64 is the RFC 7617 value of "<instance-id>:<access-policy-token>"
OTEL_EXPORTER_OTLP_HEADERS=Authorization=Basic%20$(printf '%s' '<instance-id>:<access-policy-token>' | base64 -w0)
OTEL_RESOURCE_ATTRIBUTES=deployment.environment.name=production,service.instance.id=indexer-01
```

Keep the access policy token in a service-manager secret or protected env file,
not in source control. The endpoint and header variables are standard
OpenTelemetry settings. Logs continue to be written as JSON to stdout as well
as being exported; do not also ingest the same stdout stream into Loki unless
duplicate log entries are intentional.

The exported resource is identified by `service.name=eth-index-client`,
`service.version`, `eth.chain.name`, and `eth.chain.id`. Use
`OTEL_RESOURCE_ATTRIBUTES` for deployment- and instance-specific dimensions.
Application metrics include:

| Metric | Purpose |
|--------|---------|
| `eth_indexer.chain.tip` | Latest height reported by the RPC node |
| `eth_indexer.block.last_indexed` | Latest committed block |
| `eth_indexer.block.lag` | Tip-to-indexed distance |
| `eth_indexer.tick.count` / `eth_indexer.tick.duration` | Poll health and latency |
| `eth_indexer.block.processed.count` / `eth_indexer.block.processing.duration` | Block throughput and latency |
| `eth_indexer.transaction.processed.count` | Committed logical value movements |
| `eth_indexer.block.finalized.count` | Finalization throughput |
| `eth_indexer.reorg.count` / `eth_indexer.reorg.depth` | Reorganization frequency and depth |
| `eth_indexer.error.count` | Tick failures classified as transient, chain gap, or deep reorg |

Metrics use only bounded chain, status, and error-type dimensions. Block
numbers, hashes, and transaction counts are attached to logs and traces instead
of metric labels. Each tick creates an `indexer.tick` span and each attempted
block creates an `indexer.process_block` child span. JSON stdout logs within
those spans contain `trace_id` and `span_id`, and OTLP logs carry native trace
correlation for one-click navigation in Grafana.

Useful starting alerts are sustained `eth_indexer.block.lag` above the expected
confirmation offset, any increase in `eth_indexer.error.count` with
`error.type` of `chain_gap` or `deep_reorg`, and absence of
`eth_indexer.tick.count` for three block intervals. Grafana's Prometheus
translation replaces dots with underscores and adds the usual counter and
histogram suffixes when writing PromQL.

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
# Optional: ETH_INDEX_MAX_LAG=100
# Optional: ETH_INDEX_START_BLOCK=...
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

If the process was down long enough that `tip - last_indexed > ETH_INDEX_MAX_LAG`,
it will start fresh at `safeHead` (or `ETH_INDEX_START_BLOCK`). To backfill the
skipped range, run a one-off with `ETH_INDEX_START_BLOCK` set to the first missing
height (and ensure MaxLag covers the remaining gap), or insert/repair rows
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
  config/           # per-chain config registry + env override
  ethrpc/           # go-ethereum ethclient wrapper
  handler/          # block sinks (Postgres writer, logger)
  health/           # /healthz and /readyz HTTP probes
  indexer/          # poll loop + resume logic
  processor/        # block enrichment
  store/            # pgxpool, migrations, progress, inserts
migrations/         # numbered SQL migrations (embedded into the binary)
docs/               # design notes, chat transcripts, product docs
.github/workflows/  # CI
```

`cmd/` holds binary entrypoints. `internal/` holds packages that are private to
this module (the Go toolchain enforces this). Anything intended to be importable
by other modules would live at the module root or under a top-level package
directory; we don't have any such packages yet.

## Contributing

See [`CONTRIBUTING.md`](CONTRIBUTING.md).
