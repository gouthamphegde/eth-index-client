package handler

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
	"github.com/gouthamphegde/eth-index-client/internal/store"
)

// Postgres persists enriched blocks and their logical transaction rows.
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

// HandleReorg deletes the orphaned blocks and transactions above the common
// ancestor in one transaction and records the pre-deletion snapshot on the
// event, so a downstream notifier can diff it against the replayed chain.
func (p *Postgres) HandleReorg(ctx context.Context, ev *ethmodel.ReorgEvent) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("handler: begin tx for reorg above %d: %w", ev.ForkHeight, err)
	}
	defer tx.Rollback(ctx)

	blocks, txs, err := store.DeleteBlocksAbove(ctx, tx, ev.ChainID, ev.ForkHeight)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("handler: commit reorg above %d: %w", ev.ForkHeight, err)
	}

	ev.OrphanedBlocks = blocks
	ev.OrphanedTransactions = txs

	p.logger.WarnContext(ctx, "reorg reverted",
		"chain_id", ev.ChainID,
		"fork_height", ev.ForkHeight,
		"old_max", ev.OldMax,
		"orphaned_blocks", len(blocks),
		"orphaned_transactions", len(txs),
	)
	return nil
}
