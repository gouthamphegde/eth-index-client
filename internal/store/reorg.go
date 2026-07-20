package store

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

// BlockHashAt returns the stored block hash at height for chainID. exists is
// false when no row is present. Used by the indexer to verify that a new
// block's parent hash still links to the chain we have indexed.
func BlockHashAt(ctx context.Context, pool *pgxpool.Pool, chainID, height uint64) (common.Hash, bool, error) {
	const q = `SELECT block_hash FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`

	var hexHash string
	err := pool.QueryRow(ctx, q, chainID, height).Scan(&hexHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return common.Hash{}, false, nil
	}
	if err != nil {
		return common.Hash{}, false, fmt.Errorf("store: block hash at %d: %w", height, err)
	}
	return common.HexToHash(hexHash), true, nil
}

// DeleteBlocksAbove captures and then deletes every block and transaction
// stored above height for chainID. The snapshot is read before deletion so a
// caller can report exactly what a reorg orphaned.
//
// Transactions are deleted by block_height rather than ref_id: ref_id excludes
// the block hash (see processor.refID), so height is the only reliable key for
// purging rows that belonged to an orphaned block.
func DeleteBlocksAbove(ctx context.Context, tx pgx.Tx, chainID, height uint64) ([]ethmodel.Block, []ethmodel.Transaction, error) {
	blocks, err := blocksAbove(ctx, tx, chainID, height)
	if err != nil {
		return nil, nil, err
	}
	txs, err := transactionsAbove(ctx, tx, chainID, height)
	if err != nil {
		return nil, nil, err
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM evm_client.transactions WHERE chain_id = $1 AND block_height > $2`,
		chainID, height,
	); err != nil {
		return nil, nil, fmt.Errorf("store: delete transactions above %d: %w", height, err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM evm_client.blocks WHERE chain_id = $1 AND block_number > $2`,
		chainID, height,
	); err != nil {
		return nil, nil, fmt.Errorf("store: delete blocks above %d: %w", height, err)
	}
	return blocks, txs, nil
}

func blocksAbove(ctx context.Context, tx pgx.Tx, chainID, height uint64) ([]ethmodel.Block, error) {
	const q = `
SELECT block_number, block_hash, parent_hash, block_time, block_state, block_processing_status
FROM evm_client.blocks
WHERE chain_id = $1 AND block_number > $2
ORDER BY block_number`

	rows, err := tx.Query(ctx, q, chainID, height)
	if err != nil {
		return nil, fmt.Errorf("store: read blocks above %d: %w", height, err)
	}
	defer rows.Close()

	var blocks []ethmodel.Block
	for rows.Next() {
		var (
			b                    ethmodel.Block
			blockHash, parentHex string
		)
		if err := rows.Scan(&b.Number, &blockHash, &parentHex, &b.Time, &b.State, &b.ProcessingStatus); err != nil {
			return nil, fmt.Errorf("store: scan block above %d: %w", height, err)
		}
		b.ChainID = chainID
		b.Hash = common.HexToHash(blockHash)
		b.ParentHash = common.HexToHash(parentHex)
		blocks = append(blocks, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate blocks above %d: %w", height, err)
	}
	return blocks, nil
}

func transactionsAbove(ctx context.Context, tx pgx.Tx, chainID, height uint64) ([]ethmodel.Transaction, error) {
	const q = `
SELECT ref_id, tx_hash, from_address, to_address,
       amount::text, fee::text, token, block_hash, block_height
FROM evm_client.transactions
WHERE chain_id = $1 AND block_height > $2
ORDER BY block_height, ref_id`

	rows, err := tx.Query(ctx, q, chainID, height)
	if err != nil {
		return nil, fmt.Errorf("store: read transactions above %d: %w", height, err)
	}
	defer rows.Close()

	var txs []ethmodel.Transaction
	for rows.Next() {
		var (
			row                       ethmodel.Transaction
			txHash, fromHex, tokenHex string
			toHex                     *string
			amount, fee               string
			blockHash                 string
		)
		if err := rows.Scan(&row.RefID, &txHash, &fromHex, &toHex, &amount, &fee, &tokenHex, &blockHash, &row.BlockHeight); err != nil {
			return nil, fmt.Errorf("store: scan transaction above %d: %w", height, err)
		}
		row.ChainID = chainID
		row.TxHash = common.HexToHash(txHash)
		row.From = common.HexToAddress(fromHex)
		if toHex != nil {
			to := common.HexToAddress(*toHex)
			row.To = &to
		}
		row.Token = common.HexToAddress(tokenHex)
		row.BlockHash = common.HexToHash(blockHash)
		row.Amount = parseBigInt(amount)
		row.Fee = parseBigInt(fee)
		txs = append(txs, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate transactions above %d: %w", height, err)
	}
	return txs, nil
}

func parseBigInt(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return big.NewInt(0)
	}
	return v
}

// MarkFinalized flips block_state to finalized for every block at or below
// finalizedHeight that is not already finalized, and returns the heights that
// changed this call. The WHERE guard makes it idempotent: already-finalized
// blocks are never re-flipped, so callers can safely notify on the result.
func MarkFinalized(ctx context.Context, pool *pgxpool.Pool, chainID, finalizedHeight uint64) ([]uint64, error) {
	const q = `
UPDATE evm_client.blocks
SET block_state = $3
WHERE chain_id = $1 AND block_number <= $2 AND block_state <> $3
RETURNING block_number`

	rows, err := pool.Query(ctx, q, chainID, finalizedHeight, ethmodel.BlockStateFinalized)
	if err != nil {
		return nil, fmt.Errorf("store: mark finalized <= %d: %w", finalizedHeight, err)
	}
	defer rows.Close()

	var heights []uint64
	for rows.Next() {
		var n uint64
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("store: scan finalized height: %w", err)
		}
		heights = append(heights, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate finalized heights: %w", err)
	}
	return heights, nil
}

// ChainState binds a pool and chain id for the per-chain reads and writes the
// indexer needs beyond progress: canonical-hash lookups and finalization.
type ChainState struct {
	pool    *pgxpool.Pool
	chainID uint64
}

// NewChainState binds a pool and chain id.
func NewChainState(pool *pgxpool.Pool, chainID uint64) *ChainState {
	return &ChainState{pool: pool, chainID: chainID}
}

// BlockHashAt returns the stored block hash at height for the bound chain.
func (c *ChainState) BlockHashAt(ctx context.Context, height uint64) (common.Hash, bool, error) {
	return BlockHashAt(ctx, c.pool, c.chainID, height)
}

// MarkFinalized finalizes blocks at or below finalizedHeight for the bound chain.
func (c *ChainState) MarkFinalized(ctx context.Context, finalizedHeight uint64) ([]uint64, error) {
	return MarkFinalized(ctx, c.pool, c.chainID, finalizedHeight)
}
