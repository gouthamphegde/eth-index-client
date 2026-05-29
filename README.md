# eth-index-client

Real-time Ethereum blockchain indexer.

> Status: early scaffolding. The `indexer` binary currently prints a banner and a

## Requirements

- Go 1.25+

## Configuration

The indexer reads the JSON-RPC endpoint for each chain from an environment
variable. The current built-in registry ships with **Ethereum mainnet** only;
you must export an RPC URL before running:

```sh
export ETH_INDEX_RPC_URL_ETHEREUM=https://your-node.example/v3/<key>
```

The variable name follows the pattern `ETH_INDEX_RPC_URL_<UPPER(CHAIN)>`.
Built-in defaults (chain id, finality depth, expected block time) live in
[`internal/config`](internal/config/config.go).

## Run

```sh
make run
# or
go run ./cmd/indexer
```

Press `Ctrl-C` to stop; the process handles `SIGINT`/`SIGTERM` and shuts down
cleanly.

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
  indexer/          # main package, thin entrypoint
internal/
  banner/           # startup banner rendering
  config/           # per-chain config registry + env override
  ethrpc/           # go-ethereum ethclient wrapper
docs/               # design notes, chat transcripts, product docs
.github/workflows/  # CI
```

`cmd/` holds binary entrypoints. `internal/` holds packages that are private to
this module (the Go toolchain enforces this). Anything intended to be importable
by other modules would live at the module root or under a top-level package
directory; we don't have any such packages yet.

## Contributing

See [`CONTRIBUTING.md`](CONTRIBUTING.md).
