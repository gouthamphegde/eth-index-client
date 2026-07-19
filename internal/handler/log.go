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

// HandleBlock logs the block's transaction and transfer counts.
func (l *Logger) HandleBlock(ctx context.Context, block *ethmodel.EnrichedBlock) error {
	l.logger.InfoContext(ctx, "processed block",
		"block_number", block.Number,
		"block_hash", block.Hash.Hex(),
		"transactions", len(block.Transactions),
		"transfers", len(block.Transfers),
	)
	return nil
}
