# eth-index-client

Real-time Ethereum blockchain indexer.

## Requirements

- Go 1.25+
- Postgres (required at runtime for block/transaction persistence and resume)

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
| `ETH_INDEX_START_BLOCK` | no | — | Start height when DB is empty/out of sync (else `safeHead`) |
| `ETH_INDEX_MAX_LAG` | no | `100` | Max `tip - last_indexed` gap before starting fresh |
| `ETH_INDEX_TRACE_ENABLED` | no | `false` | Reserved for call-trace enrichment |

The current built-in registry ships with **Ethereum mainnet** only. The RPC URL
variable name follows the pattern `ETH_INDEX_RPC_URL_<UPPER(CHAIN)>`. Built-in
defaults (chain id, finality depth, expected block time) live in
[`internal/config`](internal/config/config.go).

`ETH_INDEX_CURSOR_PATH` / the file cursor are **removed**. Resume progress comes
from `MAX(block_number)` in `evm_client.blocks` for the chain.

### Resume / out-of-sync behavior

On startup the indexer reads `MAX(block_number)` from `evm_client.blocks`:

- If a max exists and `tip - last <= ETH_INDEX_MAX_LAG` → resume at `last + 1`.
- Otherwise (empty table, or lag too large) → log `db out of sync` and **start
  fresh** at `ETH_INDEX_START_BLOCK` if set, else `tip - FinalityDepth`
  (`safeHead`). Blocks between `last` and the new start are **not** backfilled.

`MAX(block_number)` is gap-blind: holes below the max are not detected. After a
crash or an out-of-sync jump, verify continuity (or backfill) before relying on
the table as a complete history.

### Health endpoints

While the indexer runs it serves:

- `GET /healthz` — liveness (always 200 while the process is up)
- `GET /readyz` — readiness (Postgres ping, RPC tip fetch, indexer initialized,
  successful tick within `3 × BlockTime`)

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
