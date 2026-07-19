package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// LastIndexedBlock returns the highest block_number stored for chainID.
// exists is false when no rows are present (MAX returns NULL).
//
// This is gap-blind: holes below MAX are not detected. Resume at MAX+1 assumes
// the indexed range is contiguous; operators must verify continuity after crashes
// or after an out-of-sync jump to safeHead.
func LastIndexedBlock(ctx context.Context, pool *pgxpool.Pool, chainID uint64) (uint64, bool, error) {
	const q = `SELECT MAX(block_number) FROM evm_client.blocks WHERE chain_id = $1`

	var last *int64
	if err := pool.QueryRow(ctx, q, chainID).Scan(&last); err != nil {
		return 0, false, fmt.Errorf("store: last indexed block: %w", err)
	}
	if last == nil {
		return 0, false, nil
	}
	if *last < 0 {
		return 0, false, fmt.Errorf("store: last indexed block: negative block_number %d", *last)
	}
	return uint64(*last), true, nil
}

// BlockProgress derives indexer resume progress from persisted blocks.
type BlockProgress struct {
	pool    *pgxpool.Pool
	chainID uint64
}

// NewBlockProgress binds a pool and chain ID for progress reads.
func NewBlockProgress(pool *pgxpool.Pool, chainID uint64) *BlockProgress {
	return &BlockProgress{pool: pool, chainID: chainID}
}

// LastIndexedBlock returns the highest persisted block for the bound chain.
func (p *BlockProgress) LastIndexedBlock(ctx context.Context) (uint64, bool, error) {
	return LastIndexedBlock(ctx, p.pool, p.chainID)
}
