# AGENTS.md

## Cursor Cloud specific instructions

`eth-index-client` is a single Go module (Go 1.25, see `go.mod`) that builds one binary, `indexer`
(`cmd/indexer`), a real-time Ethereum blockchain indexer. It requires Postgres (`DATABASE_URL`) for
block/transaction persistence and the token registry. A small health HTTP server listens on
`:8080` by default (`ETH_INDEX_HTTP_ADDR`) with `GET /healthz` (liveness) and `GET /readyz`
(readiness), plus `GET /metrics` (Prometheus). The `valkey` service in `docker-compose.yml` is scaffolding and is **not** wired into
the code.

### Standard commands (already documented)
Dev/test/build commands live in the `Makefile` and `README.md`: `make vet`, `make test`,
`make build` (outputs `./bin/indexer`), `make run`, `make fmt`, `make tidy`. `CONTRIBUTING.md`
expects `make fmt vet test` before a PR. CI (`.github/workflows/ci.yml`) runs `go mod tidy`,
`make vet`, `make test`, `make build` — it does **not** run lint.

### Running the indexer (non-obvious)
- Configuration is YAML-first: embedded [`internal/config/defaults.yml`](internal/config/defaults.yml),
  optional overlay via `ETH_INDEX_CONFIG_FILE` or `./config.yml`, then `${VAR}` placeholders from
  the environment (and optional `.env` / `ETH_INDEX_ENV_FILE`).
- A reachable Ethereum JSON-RPC URL is **required** via `ETH_INDEX_RPC_URL_ETHEREUM` (referenced
  from the YAML); the binary exits with an error if it resolves empty. Defaults ship Ethereum
  mainnet only (`active_chain: ethereum`, chain ID 1); the client verifies the node's chain ID on dial.
- `DATABASE_URL` is required. Resume progress is derived from `MAX(block_number)` in
  `evm_client.blocks` (no file cursor). If the DB is empty or more than
  `max_lag` (default 100, YAML) blocks behind tip, the indexer logs
  `db out of sync` and starts fresh at `tip - finality_depth` (or
  YAML `start_block`). That jump intentionally skips the lag gap; use
  `start_block` / a backfill if those blocks are needed.
- The indexer follows the chain **tip** in steady state
  (`confirmations` default `0`), writing blocks as `unfinalized`. It
  detects reorgs by parent-hash linkage, rewinds to the common ancestor
  (deleting orphaned blocks/transactions and emitting a reorg event), then
  reprocesses the canonical chain. Blocks aged past `finality_depth`
  (default 64) are promoted to `finalized`. A reorg deeper than the finality
  depth, or a gap in the stored parent chain, is fatal (process exits) so
  operators can intervene.
- No secret is provisioned in this environment. The public endpoint
  `https://ethereum-rpc.publicnode.com` works from the cloud VM (egress allowed) and is handy for a
  quick end-to-end run. Prefer a user-provided provider (Infura/Alchemy) for sustained use.
- Banner, config, and dial/connected messages print **immediately** on startup. The indexer then
  polls on a **12s** ticker (`cfg.BlockTime`); poll output appears on the **first tick**, so allow
  ~15s+ after connect. It runs until `SIGINT`/`SIGTERM`; wrap in `timeout` for non-interactive runs.
- Copy-pasteable end-to-end check:

```sh
ETH_INDEX_RPC_URL_ETHEREUM=https://ethereum-rpc.publicnode.com timeout 20s make run
```

### Observability stack (non-obvious)
- `docker compose --profile observability up -d --build` adds migrate, indexer, Prometheus,
  Grafana (`:3000`), Loki, Alloy and postgres-exporter; plain `docker compose up` is unchanged.
  The indexer container needs `ETH_INDEX_RPC_URL_ETHEREUM` in the shell or `.env`.
- The Grafana dashboard JSON (`observability/grafana/dashboards/eth-index.json`) is provisioned
  from disk; edits made in the UI are lost on restart unless exported back to that file.
- In cloud sessions Docker is installed but `dockerd` is not running (start it), Docker Hub may
  rate-limit pulls (`mirror.gcr.io/...` works, then `docker tag`), and image builds can't verify
  TLS through the session's proxy, so `go mod download` in the Dockerfile fails there. It works on
  a normal machine and in CI.

### Lint (optional, not in Makefile/CI)
`.golangci.yml` targets golangci-lint **v2**. It is not part of the Makefile or CI. Install on
demand with `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest`, ensure
`$(go env GOPATH)/bin` is on your `PATH`, then `golangci-lint run ./...`. Note: it currently
reports pre-existing findings (unchecked `fmt.Fprint*` in `internal/banner` and a gofmt
import-grouping issue in `internal/ethrpc`).
