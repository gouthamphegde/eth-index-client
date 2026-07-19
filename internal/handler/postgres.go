package handler

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
	"github.com/gouthamphegde/eth-index-client/internal/store"
)

// Postgres persists enriched blocks and their flattened transactions.
type Postgres struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

// NewPostgres creates a Postgres block handler.
func NewPostgres(pool *pgxpool.Pool, logger *slog.Logger) *Postgres {
	return &Postgres{pool: pool, logger: logger}
}

// HandleBlock writes the block and its transactions in one database transaction.
func (p *Postgres) HandleBlock(ctx context.Context, block *ethmodel.EnrichedBlock) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("handler: begin tx for block %d: %w", block.Block.Number, err)
	}
	defer tx.Rollback(ctx)

	block.Block.ProcessingStatus = ethmodel.BlockProcessingProcessed
	if err := store.InsertBlock(ctx, tx, block.Block); err != nil {
		return err
	}
	if err := store.InsertTransactions(ctx, tx, block.Transactions); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("handler: commit block %d: %w", block.Block.Number, err)
	}

	p.logger.InfoContext(ctx, "processed block",
		"block_number", block.Block.Number,
		"block_hash", block.Block.Hash.Hex(),
		"transactions", len(block.Transactions),
	)
	return nil
}
