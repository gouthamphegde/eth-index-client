# Go Project Setup Review

This review is written for a first Go application that is still in early
scaffolding. Overall, the repository is off to a good start: the entrypoint is
under `cmd/`, reusable code is under `internal/`, dependencies are modest, tests
use the standard library, migrations are embedded, and the Makefile gives a
clear day-to-day workflow.

The recommendations below focus on decisions that are easier to fix before the
project has production data, more binaries, or multiple contributors.

## High-Priority Fixes

### 1. Wire linting into the actual workflow

You have `.golangci.yml`, and `.PHONY` lists `lint`, but the Makefile does not
define a `lint` target and CI never runs `golangci-lint`. This is easy to miss
because the README and changelog imply linting is part of the project discipline.

Suggested changes:

- Add a `lint` target to `Makefile`.
- Add a CI step that installs or runs `golangci-lint`.
- Add `make lint` to `CONTRIBUTING.md`.
- Prefer a pinned action such as `golangci/golangci-lint-action` in CI instead
  of depending on whatever happens to be installed locally.

This should be fixed soon because linting rules lose value if they are optional
or undocumented.

### 2. Fix formatting before the habit spreads

`gofmt -l .` currently reports `internal/ethrpc/client.go`. `go test -race` and
`go vet` pass, but Go projects generally treat `gofmt` as non-negotiable.

Suggested changes:

- Run `gofmt -w internal/ethrpc/client.go`.
- Add a CI formatting check, for example `test -z "$(gofmt -l .)"`.
- Consider changing `make fmt` to use `gofmt` plus `goimports` if imports will
  be edited frequently.

### 3. Make CI fail when `go mod tidy` changes files

CI currently runs `go mod tidy` as an "Install dependencies" step. That command
can modify `go.mod` or `go.sum`, but CI will still continue unless you
explicitly check for a diff.

Suggested changes:

- Use `go mod download` when you only want to download dependencies.
- Add a separate check like `go mod tidy && git diff --exit-code go.mod go.sum`
  to prove module files are already tidy.

This avoids subtle "works in CI but leaves local cleanup for later" behavior.

### 4. Strengthen the first database migration before real data lands

The first migration creates `blocks`, but it does not yet encode the invariants
an indexer will rely on. Once real data exists, adding or correcting these
constraints becomes more painful.

Suggested changes:

- Add a unique constraint on `(chain_id, block_number)`.
- Add a unique constraint on `(chain_id, block_hash)` if you expect one row per
  canonical or observed block hash.
- Add indexes for the lookup paths you already know you will use, likely
  `(chain_id, block_number)` and possibly `(chain_id, block_state,
  block_processing_status)`.
- Use `TIMESTAMPTZ` instead of `TIMESTAMP` unless you deliberately want a
  timezone-free value.
- Consider `TEXT` for hashes/status strings, or stronger types such as
  `CHAR(66)` for `0x`-prefixed hashes and enums/check constraints for status
  fields.
- Decide now whether `BIGSERIAL` is useful. For block data, a composite natural
  key often matters more than a surrogate `id`.

The most important part is not the exact schema shape; it is capturing the
uniqueness and time semantics before inserts begin.

### 5. Be careful with migration rollback semantics

`migrate down` rolls back exactly one migration, which is a good default.
However, the initial down migration drops the whole `evm_client` schema with
`RESTRICT`. That is safe in the sense that it refuses to drop a non-empty schema,
but it can also make the first rollback fail after later migrations add objects.

Suggested changes:

- Keep "down one step" as the default.
- For each future migration, ensure the down file removes only the objects that
  migration created.
- Add a local smoke test or documented checklist that applies all migrations and
  rolls them back on an empty database.
- Avoid using destructive down migrations in production automation unless you
  have a deliberate operational process.

## Medium-Priority Improvements

### 6. Add tests around `internal/store`

The store package has important behavior but no tests yet. The current code is
small, so this is not alarming, but migration and DSN handling bugs are annoying
to debug later.

Suggested tests:

- `pgxMigrateDSN` rewrites `postgres://` and `postgresql://` to `pgx5://`.
- Empty DSNs return `ErrEmptyDSN`.
- Migration version behavior on a clean database.
- Optional integration tests for `MigrateUp` and `MigrateDown` using Postgres.

For database integration tests, keep them opt-in at first, for example behind an
env var such as `ETH_INDEX_TEST_DATABASE_URL`, so regular unit tests stay fast.

### 7. Keep centralizing runtime configuration

The first cleanup is now in place: env-file loading and `DATABASE_URL` reading
live in `internal/config`, and the binary supports both local `.env` files and
an explicit `ETH_INDEX_ENV_FILE` path for server deployments. Keep this direction
as new settings appear; otherwise config will become scattered once you add log
levels, batch sizes, backfill ranges, cache settings, metrics, or multiple
chains.

Suggested direction:

- Introduce an `AppConfig` or similar type before configuration spreads across
  packages.
- Keep environment parsing near the config package.
- Continue passing concrete config values into packages instead of letting deep
  packages read environment variables directly.

### 8. Replace ad hoc CLI parsing before commands grow

The current `os.Args` switch is appropriate for two migration commands and a
default run mode. Once you add flags such as `--chain`, `--from-block`,
`--log-level`, or `--once`, hand-rolled parsing will become noisy.

Suggested direction:

- Use the standard library `flag` package first.
- Only add a CLI framework if command nesting, help text, or flag ergonomics
  become painful.

### 9. Decide whether Valkey is real infrastructure

`docker-compose.yml` starts Valkey, but the application does not use it yet.
That can confuse future readers about the architecture.

Suggested changes:

- Remove Valkey until it is used, or
- Add a short comment in `docker-compose.yml` or README explaining the planned
  use, such as caching, queues, or distributed locks.

Do not keep infrastructure around only because it might be useful later.

### 10. Avoid leaking sensitive RPC URLs in logs

`cmd/indexer` currently prints the configured RPC URL before dialing. Many
Ethereum RPC URLs contain API keys.

Suggested changes:

- Log the chain name and host only, or redact credentials/path tokens.
- Treat environment-derived URLs as secrets by default.

This matters before the app is deployed into CI, hosted logs, or shared
terminals.

## Nice-To-Have Cleanup

### 11. Make Docker Compose names project-specific

The Postgres service uses `container_name: postgres`, which can conflict with
other local projects. The Valkey container name is already project-specific.

Suggested change:

- Rename it to something like `eth-index-postgres`, or remove explicit
  `container_name` and let Compose namespace it.

### 12. Keep `.env.example` current

`.env.example` now exists and documents the required local settings. Keep it in
sync whenever a new required env var is added, and keep real `.env` files out of
git because they contain RPC and database secrets.

### 13. Revisit `docs/` being ignored

`.gitignore` currently ignores `docs/`, while the README mentions `docs/` as
part of the layout. If design notes are meant to be shared with future
contributors, do not ignore the whole directory.

Suggested options:

- Track `docs/` and ignore only generated/private files inside it, or
- Remove `docs/` from the README layout until it is meant to be committed.

### 14. Add release/build metadata later

The Makefile already injects `version` from `git describe`, which is a good
start. Later, consider adding `commit`, `buildDate`, or `dirty` metadata if this
binary is deployed anywhere you will need to debug.

This is not urgent while the app is local-only.

## Things That Look Good

- `cmd/indexer` is a good place for the binary entrypoint.
- `internal/` is the right default for private application packages.
- The code mostly avoids premature interfaces and follows Go's preference for
  concrete types.
- `context.Context` is used for network and database calls.
- Errors are generally wrapped with useful context.
- The RPC client verifies the remote chain ID on startup.
- Tests are simple and use the standard `testing` package.
- `go test -race -count=1 ./...` passes.
- `go vet ./...` passes.
- Embedded migrations make the binary easier to deploy.

## Suggested Next Order

1. Run `gofmt` and add a CI formatting check.
2. Add a real `lint` target and wire `golangci-lint` into CI.
3. Tighten the initial migration before inserting data.
4. Stop logging full RPC URLs.
5. Add `.env.example`.
6. Add store unit tests and optional migration integration tests.
7. Centralize app configuration when the next runtime setting appears.

