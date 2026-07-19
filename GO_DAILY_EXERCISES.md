# Go daily exercises — learn by improving this repo

Small, real tasks you can do in **10–20 minutes a day**. Every exercise is an
actual improvement the codebase needs, not a throwaway toy. You learn a Go topic
*and* the repo gets better.

This complements [`GO_CURRICULUM.md`](docs/GO_CURRICULUM.md): that doc teaches concepts
top-down; this one is bottom-up, grounded in the code that already exists. Do them
in order — later ones lean on habits from earlier ones.

> Concurrency and channels are deliberately **not** here. They belong with next
> week's rule engine + notifier work. See [Next week](#next-week-when-you-build-the-rule-engine).

## How to work each day

1. Read the file(s) listed before you touch anything.
2. Make the change. Keep it tiny; resist scope creep.
3. Run the loop until it's clean:

```sh
make fmt vet test
```

4. When an exercise says "add a test", write the test **first** if you can, watch
   it fail, then make it pass. That failing-then-passing moment is the whole point.
5. Commit each exercise on its own (`git commit`), so you can look back at your progress.

Rule of thumb from the repo's own style (`.cursor/rules/go-style.mdc`): check every
error, wrap it with `fmt.Errorf("...: %w", err)` when crossing a layer, keep
interfaces small, prefer the standard library.

---

## The `context.Context` mental model (read this once)

You said context isn't clicking yet. Here's the whole idea in five points:

1. **`context.Context` is a cancellation signal that flows down your call stack.**
   It answers one question repeatedly: "should I still be doing this work?"
2. **It's always the first argument**, named `ctx`. You pass the *same* ctx down,
   or you *derive* a child from it. You never store it in a struct.
3. **You derive children** with `context.WithTimeout` / `context.WithCancel`. A child
   is cancelled when its parent is cancelled *or* its own timeout fires — whichever
   comes first. This is how a deadline "propagates".
4. **Every derive returns a `cancel` func you must call**, normally `defer cancel()`.
   Not calling it leaks a timer/goroutine. `go vet` will nag you about this.
5. **Two ways to observe cancellation:**
   - Blocking code selects on `<-ctx.Done()`.
   - Between steps of sequential code, you check `ctx.Err()` — non-nil means "stop".

Look at where this already happens in the repo before your first context exercise:

- `cmd/indexer/main.go` builds the **root** context from OS signals:
  `signal.NotifyContext(context.Background(), SIGINT, SIGTERM)`. Ctrl-C cancels it.
- `internal/indexer/indexer.go` `Run` selects on `<-ctx.Done()` to exit the loop.
- `internal/cursor/cursor.go` `Last`/`Set` start with `if err := ctx.Err(); err != nil`
  — the "check between steps" pattern.

Once you've seen those three, the exercises below make you *write* it.

---

## Week 1 — warm-ups, context, config, tests

### Exercise 1 — `indexer version` subcommand (~10 min)

**Topic:** `os.Args`, `switch` dispatch, exported package vars.
**Why it's needed:** the build injects a version string (`main.version`, set via
ldflags) but it's only visible buried in run logs. Ops needs `indexer version`.

- File: `cmd/indexer/main.go`.
- Find the `switch` in `main` that dispatches on `args[0]`. Add a `case "version":`
  that prints `version` and returns.
- Notice the existing pattern: `run` and `runMigrate` return `error`; follow it.

**Done when:**

```sh
go run ./cmd/indexer version   # prints v0.0.0-dev (or your git version)
```

### Exercise 2 — `indexer chains` subcommand (~10 min)

**Topic:** iterating a slice with `range`, using an existing exported func.
**Why it's needed:** `config.Chains()` exists and returns the registered chains
sorted, but nothing calls it. Users have no way to discover what's supported.

- Files: `cmd/indexer/main.go`, read `internal/config/config.go` (`Chains`).
- Add a `case "chains":` that ranges over `config.Chains()` and prints each name.

**Done when:** `go run ./cmd/indexer chains` prints `ethereum`.

**Stretch:** also print the `ChainID` for each by calling `config.Lookup(name)`.

### Exercise 3 — context warm-up in a scratch file (~15 min)

**Topic:** `context.WithTimeout`, `defer cancel()`, `<-ctx.Done()`, `ctx.Err()`.
**Why:** build the muscle before touching real code. Nothing to keep afterwards.

- Make a gitignored `scratch/ctx.go` (add `scratch/` to `.gitignore` if needed).
- Write a `main` that:
  1. Creates `ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)` and `defer cancel()`.
  2. Runs `select { case <-time.After(1*time.Second): fmt.Println("work done") case <-ctx.Done(): fmt.Println("cancelled:", ctx.Err()) }`.
- Run it. It should print the cancellation branch with `context deadline exceeded`.
- Now change the timeout to `2 * time.Second` and watch the other branch win.

**Done when:** you can explain, out loud, why 100ms prints "cancelled" and 2s prints
"work done". That's the whole model.

### Exercise 4 — per-tick deadline in the indexer (~20 min)

**Topic:** deriving a child context, `defer cancel()`, threading ctx through I/O.
**Why it's needed:** `Indexer.tick` calls the node and DB with no time bound. If a
node hangs, a tick hangs forever and the poll loop stalls silently.

- File: `internal/indexer/indexer.go`.
- Add a field to `Options`, e.g. `TickTimeout time.Duration`.
- At the top of `tick`, if `TickTimeout > 0`, derive a child:

```go
if i.options.TickTimeout > 0 {
    var cancel context.CancelFunc
    ctx, cancel = context.WithTimeout(ctx, i.options.TickTimeout)
    defer cancel()
}
```

- Everything in `tick` already takes `ctx`, so the deadline now propagates to the
  node fetch, the processor, the handler, and the cursor write for free. That "for
  free" is the payoff of passing ctx everywhere.
- Wire a sensible default in `cmd/indexer/main.go` (e.g. `cfg.BlockTime`).

**Done when:** `make test` passes. The existing indexer tests pass `Options` without
`TickTimeout`, so a zero value must keep today's behavior — verify that's true.

**Stretch:** add a test that injects a fake head reader which blocks until `ctx.Done()`,
set a 10ms `TickTimeout`, and assert `tick` returns a deadline error quickly.

### Exercise 5 — configurable `MaxBlocksPerTick` via env (~20 min)

**Topic:** `strconv.ParseUint`, env override pattern, table-driven tests, wiring.
**Why it's needed:** `MaxBlocksPerTick: 25` is hardcoded in `cmd/indexer/main.go`.
Catch-up speed should be tunable without a rebuild.

- Files: `internal/config/config.go`, `internal/config/config_test.go`, `cmd/indexer/main.go`.
- Copy the exact pattern already used for `startBlockEnv` in `Load` (env const,
  `strings.TrimSpace(os.Getenv(...))`, `strconv.ParseUint(raw, 10, 64)`, wrap errors
  with `%w`). Add a `MaxBlocksPerTick uint64` field to `Chain`.
- Add a row to the `TestLoadProcessingOptions` table (or a new test) proving a valid
  value parses and an invalid one errors.
- In `main.go`, replace the literal `25` with `cfg.MaxBlocksPerTick` (fall back to 25
  when unset, matching what `indexer.New` already does).

**Done when:** `ETH_INDEX_MAX_BLOCKS_PER_TICK=5 go run ./cmd/indexer` uses 5, and
`make test` passes.

### Exercise 6 — validate config with `errors.Join` (~20 min)

**Topic:** sentinel errors, `errors.Join`, `errors.Is`.
**Why it's needed:** `Load` validates URLs but not numeric invariants. A
`FinalityDepth` of 0 or an absurd `MaxBlocksPerTick` should fail fast at startup,
and the caller should see *all* problems at once, not one at a time.

- File: `internal/config/config.go`.
- Add a `Validate() error` method on `Chain` that collects problems and returns
  `errors.Join(problems...)` (nil when the slice is empty).
- Define sentinels next to `ErrUnknownChain`, e.g. `ErrInvalidFinalityDepth`.
- Call `Validate` at the end of `Load`.
- Add a test asserting `errors.Is(err, ErrInvalidFinalityDepth)` for a bad value.

**Done when:** a deliberately bad config surfaces every issue in one error string,
and `errors.Is` finds each sentinel inside the joined error.

---

## Week 1.5 — observability and persistence

### Exercise 7 — edge-case test for the decoder (~15 min)

**Topic:** table-driven tests, reading real decode logic, `*types.Log` fixtures.
**Why it's needed:** `internal/decode/transfers.go` silently skips malformed logs
(wrong topic count, wrong data length). That behavior is load-bearing and deserves
a test pinning it down.

- Files: read `internal/decode/transfers.go` and `internal/decode/transfers_test.go`.
- Add a case to the existing table: an ERC-20 `Transfer` log with only 2 topics (or
  `Data` not 32 bytes) must produce **no** transfer. Reuse the fixture style already
  in the test file.

**Done when:** the new case passes and, if you break `decodeTransfer`'s length check,
it fails. Verify by temporarily loosening the check.

### Exercise 8 — cumulative transaction counter in the Postgres handler (~15 min)

**Topic:** struct fields as state, pointer receivers.
**Why it's needed:** each block logs its own tx count, but there's no running total,
so you can't eyeball throughput. Add a cumulative counter to the log line.

- File: `internal/handler/postgres.go`.
- Add a field to `Postgres` (e.g. `totalTxs uint64`), increment it by
  `len(block.Transactions)` after a successful commit, and add `"total_transactions"`
  to the existing `InfoContext` log call.
- **Teaching note, don't skip:** this is safe *today* only because the indexer runs
  one block at a time in a single goroutine. Add a one-line comment saying so. Next
  week, when work goes concurrent, this field becomes a data race — you'll fix it
  with `sync/atomic`, and you'll understand *why* firsthand.

**Done when:** `make test` passes and the field increments (assert it in a test if
you want the practice).

### Exercise 9 — `indexer status` subcommand (~25 min, the long one)

**Topic:** `pgx` `QueryRow` + `Scan`, DB calls take `ctx`, subcommand wiring.
**Why it's needed:** there's no way to ask "how far have I indexed and how much have
I stored?" without opening `psql`. This is a genuinely useful ops command.

- Files: read `internal/store/blocks.go` and `internal/store/store.go`; add a new
  store function; add a `case "status":` in `cmd/indexer/main.go`.
- Add `func LastIndexedBlock(ctx context.Context, pool *pgxpool.Pool) (uint64, bool, error)`
  running `SELECT max(block_number) FROM evm_client.blocks`. `max` over an empty
  table returns SQL NULL, so scan into a `*uint64` (or `sql.NullInt64`) to detect
  "no rows yet" — a good lesson in Go's nullable handling.
- Wire a `status` subcommand that opens the pool (mirror how `run` does it), calls
  your function, and prints the result. Because every DB call takes `ctx`, thread the
  signal context through — reinforcing the context habit.

**Done when:** with the DB up and some blocks indexed,
`go run ./cmd/indexer status` prints the latest indexed block. On an empty DB it
prints a clean "none indexed yet" instead of crashing on NULL.

---

## Week 1 capstone — the open `TODO(#8)` (~2–3 short sessions)

**Topic:** `errors.Is`/`errors.As`, error classification, backoff with `context`.
**Why it's needed:** it's a real `TODO` in `internal/indexer/indexer.go` `Run`:

```go
// TODO(#8): distinguish transient vs permanent tick errors; backoff or fatal exit.
```

Right now every tick error is logged and the loop blindly waits for the next tick.
A permanent error (bad config, schema mismatch) should stop the process; a transient
one (network blip) should retry with backoff.

Break it into sessions:

1. **Define the taxonomy.** Add sentinel/typed errors that mark "fatal". Decide which
   existing errors are permanent (e.g. schema-version failures) vs transient (RPC/DB
   timeouts). Write it down in a comment first.
2. **Classify in `Run`.** After `tick` returns an error, use `errors.Is`/`errors.As`
   to decide: return the error (fatal) or fall through to retry (transient).
3. **Add backoff.** On repeated transient errors, sleep with a growing delay — but the
   sleep must be cancellable: `select { case <-ctx.Done(): return nil; case <-time.After(delay): }`.
   That's the same `select`-on-`ctx.Done()` shape from Exercise 3, now for real.

**Done when:** a simulated permanent error (via a fake) stops `Run`; a simulated
transient error retries and then succeeds. This is your bridge into next week: robust
loops that respect cancellation are exactly what the rule engine and notifier need.

---

## Next week — when you build the rule engine + notifier

That's where concurrency earns its place, because you'll have independent things
happening at once: indexing blocks, evaluating rules, and delivering notifications.
Topics to pick up then (see `GO_CURRICULUM.md` Phases 3 and 6 for depth):

- **Goroutines + channels** to hand matched events from the indexer to a rule
  evaluator without blocking indexing.
- **`select`** to fan work out and to respect `ctx.Done()` everywhere (you'll already
  be fluent in this from Exercises 3, 4, and the capstone).
- **`sync/atomic` / `sync.Mutex`** to fix the counter from Exercise 8 once multiple
  goroutines touch shared state.
- **`errgroup.Group`** (`golang.org/x/sync/errgroup`) to run indexer + notifier
  concurrently and shut both down cleanly when one fails.

By then, `context` will be second nature, so concurrency is "just" adding goroutines
and channels on top of habits you already have.

---

## Progress checklist

- [ ] Ex 1 — `indexer version` subcommand
- [ ] Ex 2 — `indexer chains` subcommand
- [ ] Ex 3 — context scratch warm-up
- [ ] Ex 4 — per-tick deadline
- [ ] Ex 5 — configurable `MaxBlocksPerTick`
- [ ] Ex 6 — config validation with `errors.Join`
- [ ] Ex 7 — decoder edge-case test
- [ ] Ex 8 — cumulative tx counter
- [ ] Ex 9 — `indexer status` subcommand
- [ ] Capstone — resolve `TODO(#8)` transient vs permanent + backoff
