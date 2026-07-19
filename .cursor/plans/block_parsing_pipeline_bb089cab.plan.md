---
name: Block parsing pipeline
overview: "Add a block-parsing pipeline that, for each block, extracts direct ETH transfers from transactions, decodes ERC-20 Transfer events from logs filtered to a DB-seeded watched-contract set, and (behind a feature flag) debug-traces transactions whose `to` is a contract to capture internal ETH transfers. Scope is parse-only: results are decoded into Go structs and logged, not persisted."
todos:
  - id: migration
    content: Add 0002_watched_contracts up/down migration (evm_client.watched_contracts) seeding USDC/USDT, and a store.WatchedContracts query in internal/store/contracts.go
    status: pending
  - id: ethrpc
    content: Extend ethrpc.Client with FilterLogs, IsContract (CodeAt), and TraceTransaction (debug_traceTransaction callTracer via raw rpc client) in client.go + new trace.go
    status: pending
  - id: parse-pkg
    content: "Create internal/parse package: result types, Client/ContractProvider interfaces, Parser.ParseBlock orchestrator"
    status: pending
  - id: erc20-decode
    content: Add erc20.go with Transfer topic constant and ERC-20 log decoder (3-topic logs only)
    status: pending
  - id: config-flag
    content: Add TraceEnabled() reading ETH_INDEX_TRACE_ENABLED to config and document it in .env.example
    status: pending
  - id: wire-poll
    content: "Wire parser into cmd/indexer poll loop: load watched contracts, parse tip block, log transfer/trace counts"
    status: pending
  - id: verify
    content: Run make fmt, make vet, make test and fix issues
    status: pending
isProject: false
---

## Block parsing pipeline

Scope confirmed: parsing/extraction only (RPC fetch + decode into Go structs, logged in the poll loop). No persistence of parsed transactions/transfers/traces yet. The only DB work is a new migration for the watched-contract list plus a read query, since contracts of interest live in a DB table queried while processing each block (cacheable later).

### Data flow

```mermaid
flowchart TD
  poll["poll loop (cmd/indexer)"] --> pb["parse.ParseBlock(ctx, n)"]
  pb --> blk["ethrpc.BlockByNumber → eth_getBlockByNumber"]
  blk --> direct["decode direct ETH transfers (tx.Value > 0)"]
  pb --> watched["store.WatchedContracts(ctx, chainID)"]
  watched --> logs["ethrpc.FilterLogs (addresses + Transfer topic0) → eth_getLogs"]
  logs --> erc20["decode ERC-20 Transfer events"]
  pb --> flag{"trace enabled?"}
  flag -->|yes| code["ethrpc.IsContract(to) → eth_getCode"]
  code -->|contract| trace["ethrpc.TraceTransaction → debug_traceTransaction (callTracer)"]
  trace --> internal["flatten call frames → internal ETH transfers"]
  direct --> out["ParsedBlock"]
  erc20 --> out
  internal --> out
  flag -->|no| out
```

### 1. Watched-contracts table (migration + read)

- Add `migrations/0002_watched_contracts.up.sql` / `.down.sql` following the embedded pattern in [migrations/embed.go](migrations/embed.go) and the `evm_client` schema convention in [migrations/0001_init.up.sql](migrations/0001_init.up.sql). Table `evm_client.watched_contracts`: `chain_id BIGINT`, `address CHAR(42)` (lowercased `0x` form), `symbol TEXT`, `decimals SMALLINT`, `kind TEXT` (e.g. `erc20`), `enabled BOOLEAN DEFAULT true`, unique `(chain_id, address)`. Seed USDC (`0xa0b8...c2606eb48`) and USDT (`0xdac1...7831ec7`) for chain_id 1. Down file drops only this table.
- Add `internal/store/contracts.go`: a `WatchedContract` struct (`Address common.Address`, `Symbol`, `Decimals`, `Kind`) and `func WatchedContracts(ctx, pool *pgxpool.Pool, chainID uint64) ([]WatchedContract, error)` selecting `enabled` rows. Keep `store` returning concrete types per the package doc in [internal/store/store.go](internal/store/store.go).

### 2. ethrpc additions

Extend [internal/ethrpc/client.go](internal/ethrpc/client.go). Keep a handle to the raw RPC client (via the existing `ec.Client()`) for tracing.

- `FilterLogs(ctx, addrs []common.Address, block uint64, topics [][]common.Hash) ([]types.Log, error)` wrapping `ec.FilterLogs` with an `ethereum.FilterQuery` whose `FromBlock`/`ToBlock` are both the block number.
- `IsContract(ctx, addr common.Address, block uint64) (bool, error)` wrapping `ec.CodeAt`, returning `len(code) > 0`.
- New file `internal/ethrpc/trace.go`: a `CallFrame` struct (`Type, From, To string`, `Value *hexutil.Big`, `Input hexutil.Bytes`, `Calls []CallFrame`) and `TraceTransaction(ctx, hash common.Hash) (*CallFrame, error)` calling `rc.CallContext(ctx, &out, "debug_traceTransaction", hash, map[string]any{"tracer": "callTracer"})`.

### 3. Parsing package `internal/parse`

New package with the orchestrator and decoders; defines its own small consumer interfaces per [.cursor/rules/go-style.mdc](.cursor/rules/go-style.mdc).

- `parse.go`: result types `EthTransfer` (from, to, value, txHash, txIndex), `TokenTransfer` (contract, symbol, decimals, from, to, amount, txHash, logIndex), `InternalTransfer` (from, to, value, txHash, depth), and `ParsedBlock` aggregating them plus block number/hash. Define a `Client` interface (the `BlockByNumber`/`FilterLogs`/`IsContract`/`TraceTransaction` subset) and a `ContractProvider` interface (`WatchedContracts(ctx, chainID)`); `*ethrpc.Client` and the store query satisfy them.
- `Parser` struct holding the client, contract provider, chainID, and a `TraceEnabled bool`. `ParseBlock(ctx, n)`:
  1. `BlockByNumber(n)`, then for each tx with `tx.Value() > 0` record an `EthTransfer`; recover `from` with `ec.TransactionSender` (no extra RPC — sender is cached from the block fetch).
  2. Load watched contracts, call `FilterLogs` with their addresses + `topics[0] = {transferTopic}` for block `n`, decode each log.
  3. If `TraceEnabled`, for each tx where `tx.To() != nil && IsContract(tx.To())`, call `TraceTransaction` and flatten frames with `value > 0` into `InternalTransfer`s.
- `erc20.go`: `transferTopic = crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))` and a decoder that accepts 3-topic logs (ERC-20), reading `from`/`to` from `topics[1]`/`topics[2]` and `amount` from `data` (ignore 4-topic ERC-721 Transfers). Attach `symbol`/`decimals` from the watched-contract map.

### 4. Trace feature flag (config)

Extend [internal/config/config.go](internal/config/config.go) with `TraceEnabled() bool` reading `ETH_INDEX_TRACE_ENABLED` (parsed via `strconv.ParseBool`, default false), and document it in [.env.example](.env.example). This keeps env parsing in `config` per the setup recommendations.

### 5. Wire into the poll loop

Update [cmd/indexer/main.go](cmd/indexer/main.go): pass the `*pgxpool.Pool` and trace flag into `poll`, build a `parse.Parser`, and on each tick call `ParseBlock` for the tip, logging counts (`txs=… ethTransfers=… tokenTransfers=… internalTransfers=…`). Replace the current one-shot `firstTick` `BlockByNumber` demo. No new rows are written for parsed data (out of scope).

### Notes / decisions

- ERC-20 only for now (token set is ERC-20); ERC-721/1155 decoding is deferred.
- Per-block `WatchedContracts` and `IsContract` calls are intentionally uncached; a cache is a later step as you noted.
- `make migrate-up` must be run to create/seed `watched_contracts` before the log filter returns anything.
- After edits, run `make fmt`, `make vet`, `make test`.