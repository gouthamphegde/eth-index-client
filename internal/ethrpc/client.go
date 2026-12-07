// Package ethrpc wraps go-ethereum's ethclient with the small surface the
// indexer actually consumes.
//
// The package name avoids a collision with the stdlib net/rpc package and
// makes the intent (Ethereum JSON-RPC) unambiguous at the call site.
//
// Consumers that need to abstract over the client should declare their own
// small interface where they consume it, per the project's Go style.
package ethrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"

	"github.com/gouthamphegde/eth-index-client/internal/config"
)

// ErrChainIDMismatch is returned when the remote node reports a chain id
// that does not match the configured chain.
var ErrChainIDMismatch = errors.New("chain id mismatch")

// Client is a thin wrapper around *ethclient.Client bound to a single chain.
//
// It is safe for concurrent use by multiple goroutines (the underlying
// ethclient is itself safe).
type Client struct {
	ec       *ethclient.Client
	rpc      *rpc.Client
	chainID  uint64
	observer Observer
}

// Observer is told about every JSON-RPC call the client makes after dialing:
// the JSON-RPC method name, how long the call took, and its error (nil on
// success). It must be safe for concurrent use.
type Observer func(method string, elapsed time.Duration, err error)

// Option configures optional Client behavior.
type Option func(*Client)

// WithObserver installs an Observer, typically a metrics recorder.
func WithObserver(o Observer) Option {
	return func(c *Client) { c.observer = o }
}

// observe reports one call to the observer, if any. Use it as
// defer c.observe(method, time.Now(), &err).
func (c *Client) observe(method string, start time.Time, err *error) {
	if c.observer != nil {
		c.observer(method, time.Since(start), *err)
	}
}

// New dials the JSON-RPC endpoint in cfg and verifies that the remote node
// reports the expected chain id. The returned Client must be closed.
func New(ctx context.Context, cfg config.Chain, opts ...Option) (*Client, error) {
	if cfg.RPCURL == "" {
		return nil, fmt.Errorf("ethrpc: %s: %w", cfg.Name, config.ErrMissingRPCURL)
	}

	raw, err := rpc.DialContext(ctx, cfg.RPCURL)
	if err != nil {
		return nil, fmt.Errorf("ethrpc: dial %s: %w", cfg.Name, err)
	}
	ec := ethclient.NewClient(raw)

	remote, err := ec.ChainID(ctx)
	if err != nil {
		ec.Close()
		return nil, fmt.Errorf("ethrpc: get chain id for %s: %w", cfg.Name, err)
	}
	if remote == nil || remote.Uint64() != cfg.ChainID {
		ec.Close()
		return nil, fmt.Errorf("ethrpc: %s: %w: want %d, got %s", cfg.Name, ErrChainIDMismatch, cfg.ChainID, remote)
	}

	c := &Client{ec: ec, rpc: raw, chainID: cfg.ChainID}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

// Close releases the underlying RPC connection.
func (c *Client) Close() { c.ec.Close() }

// ChainID returns the chain id this client was configured for.
func (c *Client) ChainID() uint64 { return c.chainID }

// LatestBlockNumber returns the head block number reported by the node.
func (c *Client) LatestBlockNumber(ctx context.Context) (_ uint64, err error) {
	defer c.observe("eth_blockNumber", time.Now(), &err)
	n, err := c.ec.BlockNumber(ctx)
	if err != nil {
		return 0, fmt.Errorf("ethrpc: block number: %w", err)
	}
	return n, nil
}

// BlockByNumber fetches the block at height n with its full transaction set.
func (c *Client) BlockByNumber(ctx context.Context, n uint64) (_ *types.Block, err error) {
	defer c.observe("eth_getBlockByNumber", time.Now(), &err)
	b, err := c.ec.BlockByNumber(ctx, new(big.Int).SetUint64(n))
	if err != nil {
		return nil, fmt.Errorf("ethrpc: block %d: %w", n, err)
	}
	return b, nil
}

// HeaderByNumber fetches only the header at height n. It is cheaper than
// BlockByNumber and is used for the reorg walk-back, where only the block
// hash at a height is needed to find the common ancestor.
func (c *Client) HeaderByNumber(ctx context.Context, n uint64) (_ *types.Header, err error) {
	defer c.observe("eth_getHeaderByNumber", time.Now(), &err)
	h, err := c.ec.HeaderByNumber(ctx, new(big.Int).SetUint64(n))
	if err != nil {
		return nil, fmt.Errorf("ethrpc: header %d: %w", n, err)
	}
	return h, nil
}

// BlockReceipts fetches all transaction receipts for block n.
func (c *Client) BlockReceipts(ctx context.Context, n uint64) (_ []*types.Receipt, err error) {
	defer c.observe("eth_getBlockReceipts", time.Now(), &err)
	receipts, err := c.ec.BlockReceipts(ctx, rpc.BlockNumberOrHashWithNumber(rpc.BlockNumber(n)))
	if err != nil {
		return nil, fmt.Errorf("ethrpc: receipts for block %d: %w", n, err)
	}
	return receipts, nil
}

// TraceBlock fetches callTracer output for every transaction in block n.
func (c *Client) TraceBlock(ctx context.Context, n uint64) (_ []json.RawMessage, err error) {
	defer c.observe("debug_traceBlockByNumber", time.Now(), &err)
	var traces []json.RawMessage
	options := map[string]string{"tracer": "callTracer"}
	if err := c.rpc.CallContext(ctx, &traces, "debug_traceBlockByNumber", rpc.BlockNumber(n), options); err != nil {
		return nil, fmt.Errorf("ethrpc: trace block %d: %w", n, err)
	}
	return traces, nil
}
