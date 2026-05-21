# Go curriculum for ETH indexer

A just-in-time, hybrid Go curriculum tailored for a Java/Spring Boot backend engineer. Each phase pairs a short concept lesson with a small drill and a concrete milestone in the `eth-index-client` project, so syntax and idioms are learned exactly when needed.

## How to use this curriculum

- Each phase is structured as **Concept (~20-30 min read) → Drill (~30-60 min mini-exercise in a scratch file) → Apply (build a milestone in `eth-index-client`)**.
- Phases 0 and 1 are the only "upfront" phases; everything else is unlocked by the project as you go.
- Keep a `scratch/` folder inside the repo (gitignored) for drills so you can `go run scratch/foo.go` quickly.
- After each phase, run `gofmt`, `go vet`, and `golangci-lint run` so the toolchain becomes muscle memory.

## Java/Spring Boot → Go mental model (read first, 15 min)

Quick translation table to anchor everything that follows:

- Maven/Gradle → `go mod` (single binary toolchain, no separate build file).
- Package + class → `package` + file-level functions/types; **no classes**, methods are functions with a receiver.
- `public`/`private` → capitalization (`Foo` exported, `foo` unexported). No `protected`.
- Interfaces are **implicitly implemented** (structural). No `implements` keyword.
- Generics exist (since 1.18) but used sparingly; prefer interfaces.
- Exceptions → multi-value returns with an `error`; `panic` is rare and reserved for unrecoverable bugs.
- `Optional<T>` → zero values + the `ok` idiom (`v, ok := m[k]`); pointers when nil-ability is meaningful.
- Streams/`CompletableFuture` → goroutines + channels + `context.Context` (no thread pool to configure; the runtime schedules).
- Spring DI → constructor functions (`NewIndexer(...)`) and explicit wiring in `main`. No annotations, no reflection magic.
- JPA/Hibernate → `database/sql` + a driver (e.g. `pgx`), or `sqlc`/`sqlx`. No ORM idiomatic by default.
- Spring MVC controllers → `net/http` handlers, often via `chi`/`echo`. Middlewares are just `func(http.Handler) http.Handler`.
- Lombok/getters → just exported struct fields; getters only when behavior is non-trivial.
- Checked exceptions → not a thing; wrap errors with `fmt.Errorf("...: %w", err)` and inspect with `errors.Is`/`errors.As`.

## Phase 0 — Tooling bootstrap (1-2 hours, do this once)

Concept: Go toolchain and project layout.

- Install Go 1.25 (already on `go 1.25.0` per [go.mod](go.mod)) and add a `.tool-versions` or note in README.
- Learn the commands: `go run`, `go build`, `go test ./...`, `go mod tidy`, `go vet`, `go fmt ./...`.
- Install `golangci-lint` and add `.golangci.yml` with the default linters (errcheck, govet, staticcheck, revive).
- Read the ["Standard Go Project Layout"](https://github.com/golang-standards/project-layout) just enough to know it exists, then choose a **simpler** layout for this project:

```text
eth-index-client/
  cmd/indexer/main.go        # thin entrypoint
  internal/rpc/              # JSON-RPC client
  internal/indexer/          # core indexing loop
  internal/store/            # persistence
  internal/api/              # HTTP API
  internal/config/           # config loading
  pkg/                       # only if you intend to expose libs externally
```

Drill: Move the existing `printLogo`/`main` from [main.go](main.go) into `cmd/indexer/main.go` and make `go run ./cmd/indexer` work end-to-end. This forces you to learn module paths and packages without changing behavior.

Apply: Commit the layout move. From here on, the milestones add subpackages under `internal/`.

## Phase 1 — Core syntax sprint (3-4 hours, the only big upfront block)

Concept: Do the [Tour of Go](https://go.dev/tour/) but skip "Welcome" and "Concurrency" for now. You only need:

- Basics: variables, `:=` vs `=`, types, `iota`, constants.
- Composite types: arrays vs slices (and slice internals: ptr/len/cap), maps, structs.
- Functions: multiple returns, named returns, variadic, first-class functions, closures.
- Methods and interfaces (value vs pointer receivers — the #1 gotcha for Java devs).
- Error handling: `error` interface, sentinel errors, `errors.Is/As`, `fmt.Errorf` with `%w`.
- `defer`, `panic`, `recover` (know they exist; use `defer` for cleanup, avoid the other two).

Drill (do all four in `scratch/` as separate files):

1. Implement a `Stack[T any]` using generics with `Push`, `Pop`, `Peek`.
2. Define an `interface Notifier { Notify(msg string) error }` and two implementations (`ConsoleNotifier`, `NoopNotifier`); write a function that takes the interface.
3. Write a `safeDivide(a, b float64) (float64, error)` returning a wrapped error when `b == 0`; call it from `main` and demonstrate `errors.Is`.
4. Parse a small JSON blob into a struct using `encoding/json` with struct tags (`json:"field_name"`).

Apply: Define your first real types in `internal/config/config.go` — a `Config` struct loaded from env vars or a YAML file (use `github.com/kelseyhightower/envconfig` or `viper` — `envconfig` is simpler). Wire it into `cmd/indexer/main.go`.

## Phase 2 — JSON-RPC client (Concepts: HTTP, JSON, contexts, interfaces)

Goal: Talk to an Ethereum node yourself before reaching for `go-ethereum`. This teaches the stdlib idioms you will see everywhere.

Concept lessons:

- `net/http`: `http.Client`, timeouts, custom transports.
- `encoding/json`: marshal/unmarshal, `json.RawMessage`, custom `MarshalJSON`/`UnmarshalJSON`.
- `context.Context`: cancellation, deadlines, propagation as the **first** function argument.
- Interface design: define small interfaces at the **consumer**, not the producer.

Drill: Build a tiny `JSONRPCClient` in `internal/rpc/client.go`:

```go
type Client interface {
    Call(ctx context.Context, method string, params []any, out any) error
}
```

Call `eth_blockNumber` against a free RPC endpoint (Alchemy/Infura free tier, or a public endpoint) and print the latest block.

Apply: Replace the placeholder `// Initialize and start the indexer` comment at the bottom of [main.go](main.go) with a real call: connect via RPC, log the chain ID and head block number, exit cleanly.

## Phase 3 — Concurrent block fetcher (Concepts: goroutines, channels, `select`, `sync`, `context`)

This is the Go superpower you do not have in vanilla Java; spend real time here.

Concept lessons:

- Goroutines vs threads: cheap, scheduled by the runtime, started with `go f()`.
- Channels: unbuffered vs buffered, directional types (`chan<- T`, `<-chan T`), closing semantics.
- `select` for multiplexing and cancellation; never select on a single channel for no reason.
- `sync.WaitGroup`, `sync.Mutex`, `sync.Once`, `sync/atomic` — use channels first, mutexes when sharing state.
- `context.WithCancel`/`WithTimeout` for graceful shutdown.
- Patterns: worker pool, fan-out/fan-in, pipeline, rate limiting with `golang.org/x/time/rate`.

Drill: In `scratch/`, build a pipeline `producer -> N workers -> aggregator` that squares numbers concurrently and stops cleanly on `ctx.Done()`.

```mermaid
flowchart LR
    Head["Chain Head Poller"] -->|block numbers| Queue[("buffered channel")]
    Queue --> W1["Worker 1: fetch block + receipts"]
    Queue --> W2["Worker 2"]
    Queue --> W3["Worker N"]
    W1 --> Sink["Decoder + Store"]
    W2 --> Sink
    W3 --> Sink
    Ctx["context.Context"] -.cancel.-> Head
    Ctx -.cancel.-> W1
    Ctx -.cancel.-> Sink
```

Apply: Build `internal/indexer/fetcher.go` that, given a start block and a concurrency level, fetches blocks in parallel via your RPC client and emits them on an ordered channel. Add graceful shutdown on `SIGINT` using `signal.NotifyContext`.

## Phase 4 — Event decoding with `go-ethereum` (Concepts: external deps, reflection-lite, byte slices)

Concept lessons:

- `go get github.com/ethereum/go-ethereum` and how `go mod` resolves versions.
- Byte slices, hex encoding (`common.Hex2Bytes`, `hexutil`).
- The `accounts/abi` package for decoding logs.
- `ethclient.Client` vs your hand-rolled RPC (use `ethclient` from here on; keep your hand-rolled one as a learning artifact).

Drill: Decode `Transfer(address,address,uint256)` logs for a single ERC-20 contract over the last 100 blocks and print sender/receiver/amount.

Apply: Add `internal/indexer/decoder.go` that turns raw logs into a domain `Event` struct (your own type), so the rest of the system is decoupled from `go-ethereum` types.

## Phase 5 — Persistence (Concepts: `database/sql`, contexts in DB calls, transactions, migrations)

Concept lessons:

- `database/sql` + `pgx` driver (or `pgx` native — recommended; faster and richer).
- Prepared statements, `QueryRowContext`, `ExecContext`, `Tx`.
- Migrations with `golang-migrate` or `goose`.
- Repository pattern via interfaces; the indexer depends on `store.EventWriter`, not on Postgres directly.

Drill: Write a `store.PostgresStore` with `SaveBlock(ctx, b Block) error` and `LastIndexedBlock(ctx) (uint64, error)`, plus a fake `MemoryStore` for tests.

Apply: Wire the fetcher → decoder → store pipeline; persist blocks and decoded events. Add a `migrations/` dir.

## Phase 6 — HTTP API (Concepts: routing, middleware, JSON responses, graceful shutdown)

Concept lessons:

- `net/http` and why you usually still want a router: `chi` (small, idiomatic) or `echo`/`gin`.
- Middleware as `func(http.Handler) http.Handler`; build one for request logging and one for `context.WithTimeout`.
- `http.Server.Shutdown(ctx)` for graceful shutdown — pair with the same `signal.NotifyContext` from Phase 3.
- JSON responses, error envelopes, validation (`go-playground/validator`).

Drill: Stand up `GET /healthz` and `GET /blocks/{number}` returning JSON.

Apply: Add `internal/api/server.go`; run the API and the indexer concurrently from `main.go` using an `errgroup.Group` (`golang.org/x/sync/errgroup`).

## Phase 7 — Reliability + observability (Concepts: retries, structured logging, metrics, reorgs)

Concept lessons:

- Retries with exponential backoff: `github.com/cenkalti/backoff/v4` or hand-rolled with `time.Ticker`.
- Structured logging with `log/slog` (stdlib, since 1.21). Spring devs: this is your SLF4J + Logback combined and standardized.
- Metrics with `prometheus/client_golang`.
- Chain reorgs: track parent hash, roll back N blocks if mismatch; this is the hardest part conceptually, not syntactically.

Apply: Add retries around RPC calls, slog throughout, a `/metrics` endpoint, and a small reorg handler.

## Phase 8 — Testing and quality (Concepts: table-driven tests, mocks, race detector, benchmarks)

Concept lessons:

- `testing` package, table-driven tests, subtests with `t.Run`.
- Mocks: prefer hand-written fakes that satisfy your interfaces; reach for `mockery`/`gomock` only when painful.
- `httptest.Server` for RPC tests; `pgxmock` or `testcontainers-go` for DB tests.
- `go test -race ./...` — run this often; it will catch the concurrency bugs you write in Phase 3.
- Benchmarks with `func BenchmarkX(b *testing.B)` and `go test -bench=.`.

Apply: Add tests for the RPC client (using `httptest`), the decoder (pure unit tests), and an integration test that runs the full pipeline against a fake RPC + in-memory store.

## Resources (in priority order)

- Tour of Go — https://go.dev/tour/
- Effective Go — https://go.dev/doc/effective_go (read after Phase 1, again after Phase 3)
- "100 Go Mistakes and How to Avoid Them" by Teiva Harsanyi — best book for Java-background devs
- Go by Example — https://gobyexample.com (great syntax cheatsheet)
- `go-ethereum` book of examples — https://goethereumbook.org
- Dave Cheney's blog — especially the posts on errors, context, and package design
- Standard library docs — `pkg.go.dev/std`; the Go stdlib is small enough to actually skim

## Anti-patterns to unlearn from Java/Spring

- Do not create `Service`/`Manager`/`Impl` suffixes by default; name types after what they are (`Indexer`, `BlockFetcher`).
- Do not build large interfaces upfront. Define them where they are consumed, keep them 1-3 methods.
- Do not reach for reflection or code generation early; explicit boring code is the idiom.
- Do not wrap every error with extra context just because — wrap when crossing a layer boundary.
- Do not use init() for setup; wire things explicitly in `main`.
- Do not put everything in `pkg/`; use `internal/` so the compiler enforces module boundaries.

## Phase checklist

- [ ] Phase 0: Tooling bootstrap + restructure repo into `cmd/internal` layout; add `golangci-lint` config
- [ ] Phase 1: Tour of Go (focused) + 4 syntax drills + first real `Config` struct
- [ ] Phase 2: Hand-rolled JSON-RPC client; replace placeholder in `main.go` to log chain ID + head block
- [ ] Phase 3: Concurrency drills + concurrent block fetcher with graceful shutdown via context
- [ ] Phase 4: Adopt `go-ethereum`, ABI-decode ERC-20 Transfer logs into a domain `Event` type
- [ ] Phase 5: Postgres persistence with `pgx`, migrations, store interface + memory fake
- [ ] Phase 6: HTTP API with `chi`, run API + indexer concurrently via `errgroup`, graceful shutdown
- [ ] Phase 7: Retries with backoff, `slog` structured logging, Prometheus metrics, basic reorg handling
- [ ] Phase 8: Table-driven tests, `httptest`, race detector in CI, benchmarks on hot paths
