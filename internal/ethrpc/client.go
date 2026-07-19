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
	"errors"
	"fmt"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/gouthamphegde/eth-index-client/internal/config"
	"math/big"
)

// ErrChainIDMismatch is returned when the remote node reports a chain id
// that does not match the configured chain.
var ErrChainIDMismatch = errors.New("chain id mismatch")

// Client is a thin wrapper around *ethclient.Client bound to a single chain.
//
// It is safe for concurrent use by multiple goroutines (the underlying
// ethclient is itself safe).
type Client struct {
	ec *ethclient.Client
}

// New dials the JSON-RPC endpoint in cfg and verifies that the remote node
// reports the expected chain id. The returned Client must be closed.
func New(ctx context.Context, cfg config.Chain) (*Client, error) {
	if cfg.RPCURL == "" {
		return nil, fmt.Errorf("ethrpc: %s: %w", cfg.Name, config.ErrMissingRPCURL)
	}

	ec, err := ethclient.DialContext(ctx, cfg.RPCURL)
	if err != nil {
		return nil, fmt.Errorf("ethrpc: dial %s: %w", cfg.Name, err)
	}

	remote, err := ec.ChainID(ctx)
	if err != nil {
		ec.Close()
		return nil, fmt.Errorf("ethrpc: get chain id for %s: %w", cfg.Name, err)
	}
	if remote == nil || remote.Uint64() != cfg.ChainID {
		ec.Close()
		return nil, fmt.Errorf("ethrpc: %s: %w: want %d, got %s", cfg.Name, ErrChainIDMismatch, cfg.ChainID, remote)
	}

	return &Client{ec: ec}, nil
}

// Close releases the underlying RPC connection.
func (c *Client) Close() { c.ec.Close() }

// LatestBlockNumber returns the head block number reported by the node.
func (c *Client) LatestBlockNumber(ctx context.Context) (uint64, error) {
	n, err := c.ec.BlockNumber(ctx)
	if err != nil {
		return 0, fmt.Errorf("ethrpc: block number: %w", err)
	}
	return n, nil
}

// BlockByNumber fetches the block at height n with its full transaction set.
func (c *Client) BlockByNumber(ctx context.Context, n uint64) (*types.Block, error) {
	b, err := c.ec.BlockByNumber(ctx, new(big.Int).SetUint64(n))
	if err != nil {
		return nil, fmt.Errorf("ethrpc: block %d: %w", n, err)
	}
	return b, nil
}
