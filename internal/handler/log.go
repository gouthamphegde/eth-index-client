// Package handler contains block handler implementations.
package handler

import (
	"context"
	"fmt"
	"io"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

// Logger writes one summary line for each enriched block.
type Logger struct {
	writer io.Writer
}

// NewLogger creates a block summary logger.
func NewLogger(writer io.Writer) *Logger {
	return &Logger{writer: writer}
}

// HandleBlock writes the block's transaction and transfer counts.
func (l *Logger) HandleBlock(_ context.Context, block *ethmodel.EnrichedBlock) error {
	if _, err := fmt.Fprintf(l.writer, "  ➜  Block %d: hash=%s txs=%d transfers=%d\n",
		block.Number, block.Hash.Hex(), len(block.Transactions), len(block.Transfers)); err != nil {
		return fmt.Errorf("write block summary: %w", err)
	}
	return nil
}
