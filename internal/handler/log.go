// Package handler contains block handler implementations.
package handler

import (
	"context"
	"log/slog"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

// Logger records one structured summary for each enriched block.
type Logger struct {
	logger *slog.Logger
}

// NewLogger creates a block summary logger.
func NewLogger(logger *slog.Logger) *Logger {
	return &Logger{logger: logger}
}

// HandleBlock logs the block's transaction count.
func (l *Logger) HandleBlock(ctx context.Context, block *ethmodel.EnrichedBlock) error {
	l.logger.InfoContext(ctx, "processed block",
		"block_number", block.Block.Number,
		"block_hash", block.Block.Hash.Hex(),
		"transactions", len(block.Transactions),
	)
	return nil
}

// HandleReorg logs the orphaned range. It does not persist anything (there is
// no store), so the snapshot on the event is left untouched.
func (l *Logger) HandleReorg(ctx context.Context, ev *ethmodel.ReorgEvent) error {
	l.logger.WarnContext(ctx, "reorg reverted",
		"chain_id", ev.ChainID,
		"fork_height", ev.ForkHeight,
		"old_max", ev.OldMax,
	)
	return nil
}
