# AGENTS.md

## Cursor Cloud specific instructions

`eth-index-client` is a single Go module (Go 1.25, see `go.mod`) that builds one binary, `indexer`
(`cmd/indexer`), a real-time Ethereum blockchain indexer. There is no HTTP server, database, or
inbound port today. The `postgres`/`valkey` services in `docker-compose.yml` are scaffolding for
future work and are **not** wired into the code — you do not need them to run, test, or build.

### Standard commands (already documented)
Dev/test/build commands live in the `Makefile` and `README.md`: `make vet`, `make test`,
`make build` (outputs `./bin/indexer`), `make run`, `make fmt`, `make tidy`. `CONTRIBUTING.md`
expects `make fmt vet test` before a PR. CI (`.github/workflows/ci.yml`) runs `go mod tidy`,
`make vet`, `make test`, `make build` — it does **not** run lint.

### Running the indexer (non-obvious)
- A reachable Ethereum JSON-RPC URL is **required** via `ETH_INDEX_RPC_URL_ETHEREUM`; the binary
  exits with an error if it is unset. The registry ships Ethereum mainnet only, and the client
  verifies the node's chain ID is 1 on dial.
- No secret is provisioned in this environment. The public endpoint
  `https://ethereum-rpc.publicnode.com` works from the cloud VM (egress allowed) and is handy for a
  quick end-to-end run. Prefer a user-provided provider (Infura/Alchemy) for sustained use.
- Banner, config, and dial/connected messages print **immediately** on startup. The indexer then
  polls on a **12s** ticker (`cfg.BlockTime`); poll output (`Tip block=` and the first full-block
  fetch) appears on the **first tick**, so allow ~15s+ after connect. It runs until
  `SIGINT`/`SIGTERM`; wrap in `timeout` for non-interactive runs.
- Copy-pasteable end-to-end check:

```sh
ETH_INDEX_RPC_URL_ETHEREUM=https://ethereum-rpc.publicnode.com timeout 20s make run
```

### Lint (optional, not in Makefile/CI)
`.golangci.yml` targets golangci-lint **v2**. It is not part of the Makefile or CI. Install on
demand with `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest`, ensure
`$(go env GOPATH)/bin` is on your `PATH`, then `golangci-lint run ./...`. Note: it currently
reports pre-existing findings (unchecked `fmt.Fprint*` in `internal/banner` and a gofmt
import-grouping issue in `internal/ethrpc`).
