# Product

## What we're building

An **Ethereum event notification system**. Users define what on-chain activity
they care about, and we watch the chain in real time and notify them the moment
a matching event happens.

The system starts on **Ethereum mainnet**, with a planned extension to L2s
(e.g. Base, Arbitrum, Optimism) using the same rule and notification model.

Think of it as "alerts for the blockchain": instead of manually watching
addresses in a block explorer, a user writes a rule once and we deliver the
event to them via webhook or email as it happens.

## Why

Watching the chain for specific activity today means either running your own
indexer, polling an RPC provider on a loop, or paying attention to a block
explorer by hand. That is expensive, error-prone, and doesn't scale to "tell me
the instant X happens." We already do the hard part — reliable, resumable block
and transaction indexing — so exposing user-defined rules on top of it turns raw
indexing into a product people can use directly.

## Who it's for

- Traders / treasuries wanting alerts on large transfers to or from their wallets.
- Protocol / ops teams monitoring specific contract addresses.
- Developers who want a webhook feed for on-chain events without building their
  own indexer.

## Where we are today

The **block and transaction processing** layer is built and running:

- A real-time indexer (`cmd/indexer`) that polls the chain, enriches blocks, and
  persists blocks and transactions to Postgres.
- Resume / out-of-sync handling driven by `MAX(block_number)` (see `README.md`).
- Health endpoints (`/healthz`, `/readyz`) and a token registry.

This is the foundation the notification product is built on: a dependable stream
of indexed on-chain data.

## What we're building next

### 1. Rule / event API

Expose endpoints so users can save custom rules describing the events they care
about. Examples of rules we want to support:

- Transfer of **more than 5 USDC** from address A.
- Transfer of **any ETH** from address A to address B.
- **All transactions** on address C.

Rules are composable filters over indexed data: chain, event type (native
transfer, ERC-20 transfer, any transaction touching an address), address
(from / to / either), token, and threshold/amount conditions.

### 2. Rule engine

As blocks are processed, a rule engine evaluates each transaction/event against
the set of active user rules. When an event matches a rule, we:

- **Store** the match (for history, replay, and de-duplication), and
- **Notify** the user through their configured channel.

The engine must run inline with (or immediately downstream of) block processing
so alerts are timely, and be efficient enough to evaluate many rules per block.

### 3. Notifications

Deliver matched events to users via:

- **Webhooks** (HTTP POST to a user-supplied URL), and
- **Email**.

Delivery should be reliable (retries, at-least-once) and observable.

### 4. User auth

Accounts, authentication, and authorization so rules, delivery channels, and
notification history are scoped per user.

### 5. UI

A web interface for users to sign up, create and manage rules, configure
webhook/email destinations, and review the history of triggered events.

## Roadmap (order of work)

1. **Done** — block & transaction indexing (foundation).
2. Rule/event storage + CRUD API.
3. Rule engine wired into block processing (match → store).
4. Notification delivery (webhook, then email).
5. User auth.
6. UI.
7. L2 support (extend the chain registry and rule model to additional networks).

## Non-goals (for now)

- Full historical backfill / analytics product — we focus on real-time alerts.
- Chains beyond Ethereum mainnet until the L2 extension phase.
- On-chain execution / automation — we notify, we don't act on the user's behalf.
