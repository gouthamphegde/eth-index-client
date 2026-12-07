# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Prometheus metrics on `GET /metrics` (`internal/metrics`): chain head,
  indexed and finalized heights, tick and per-block latency, blocks and value
  movements written, reorgs, JSON-RPC calls by method, pgxpool stats, and Go
  runtime metrics.
- Local observability stack under the `observability` compose profile:
  Prometheus (with alert rules), Grafana (provisioned "Indexer overview"
  dashboard), Loki + Alloy for container logs, and postgres-exporter.
- `Dockerfile` for the indexer, and `migrate` / `indexer` compose services.

### Changed

- `evm_client.transactions` stores logical value movements only: a native row is
  emitted when a successful transaction has `value > 0`, and registered token
  `Transfer` logs become additional rows. Zero-ETH calls with no matched token
  transfers produce no rows. `fee` is the full on-chain fee copied onto every
  row for a `tx_hash` and must be deduplicated before aggregation.

### Added

- YAML configuration loader (`internal/config`): embedded `defaults.yml`, optional
  overlay via `ETH_INDEX_CONFIG_FILE` / `./config.yml`, and `${VAR}` /
  `${VAR:-fallback}` interpolation for secrets. See `config.example.yml`.
- `chains.<name>.max_blocks_per_tick` is now configurable (default 25).

### Changed

- Chain registry and numeric tuning (`confirmations`, `finality_depth`, `max_lag`,
  `start_block`, `trace_enabled`) move from env vars into YAML. Secrets remain
  env-backed (`ETH_INDEX_RPC_URL_ETHEREUM`, `DATABASE_URL`, `ETH_INDEX_HTTP_ADDR`).

### Removed

- Env vars `ETH_INDEX_START_BLOCK`, `ETH_INDEX_MAX_LAG`, `ETH_INDEX_CONFIRMATIONS`,
  `ETH_INDEX_FINALITY_DEPTH`, and `ETH_INDEX_TRACE_ENABLED` (use YAML keys instead).

### Added (earlier)

- Persist enriched blocks and flattened transfer rows to Postgres
  (`handler.Postgres`, `store.InsertBlock` / `InsertTransactions`).
- Migration `0004`: `UNIQUE (chain_id, block_number)` on `evm_client.blocks`.
- Fail-fast at startup when schema version is below 4 (requires
  `indexer migrate up` before run).
- Standard Go project layout (`cmd/indexer`, `internal/banner`, `docs/`).
- Build tooling: `Makefile`, `.golangci.yml`, `.editorconfig`, `.gitignore`.
- GitHub Actions CI: vet, lint, test, build.
- Graceful shutdown on `SIGINT`/`SIGTERM` in `cmd/indexer`.
- `internal/config` chain registry with per-chain RPC URL env override
  (`ETH_INDEX_RPC_URL_<CHAIN>`); seeded with Ethereum mainnet.
- `internal/ethrpc` client wrapping go-ethereum's `ethclient`
  (`LatestBlockNumber`, `BlockByNumber`) with chain-id verification on dial.
- `cmd/indexer` now loads config, dials the configured chain, and polls the
  tip on the chain's expected block interval.

### Fixed

- Pin golang-migrate bookkeeping to the `public` schema so parallel
  `MigrateUp` callers (e.g. CI package tests) do not re-seed the registry.
