# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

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
