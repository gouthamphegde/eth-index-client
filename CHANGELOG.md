# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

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
