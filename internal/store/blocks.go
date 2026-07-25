package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/jackc/pgx/v5"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

// InsertBlock writes one block row, upserting on (chain_id, block_number).
//
// DO UPDATE (rather than DO NOTHING) is required now that the indexer follows
// the tip: a reorg can replace the block at a height with a different hash, and
// the row must reflect the canonical chain. Reprocessing the same content is
// harmless (the row is rewritten with identical values).
func InsertBlock(ctx context.Context, tx pgx.Tx, b ethmodel.Block) error {
	const q = `
INSERT INTO evm_client.blocks (
    chain_id, block_number, block_hash, parent_hash,
    block_time, block_state, block_processing_status
) VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (chain_id, block_number) DO UPDATE SET
    block_hash = EXCLUDED.block_hash,
    parent_hash = EXCLUDED.parent_hash,
    block_time = EXCLUDED.block_time,
    block_state = EXCLUDED.block_state,
    block_processing_status = EXCLUDED.block_processing_status`

	_, err := tx.Exec(ctx, q,
		b.ChainID,
		b.Number,
		strings.ToLower(b.Hash.Hex()),
		strings.ToLower(b.ParentHash.Hex()),
		b.Time,
		b.State,
		b.ProcessingStatus,
	)
	if err != nil {
		return fmt.Errorf("store: insert block %d: %w", b.Number, err)
	}
	return nil
}

// InsertTransactions batch-inserts logical transfer rows.
// Empty slices are a no-op so blocks with no matched value movements still succeed.
//
// Rows are keyed by deterministic ref_id. ON CONFLICT updates mutable location
// columns (block_hash, block_height) so a partial failure between reorg delete
// and replay cannot leave a row pointing at an orphaned block. Orphaned rows
// after a reorg are normally cleaned up by DeleteBlocksAbove (by block_height).
func InsertTransactions(ctx context.Context, tx pgx.Tx, rows []ethmodel.Transaction) error {
	if len(rows) == 0 {
		return nil
	}

	const q = `
INSERT INTO evm_client.transactions (
    ref_id, tx_hash, from_address, to_address,
    amount, fee, token, block_hash, block_height, chain_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (ref_id) DO UPDATE SET
    tx_hash = EXCLUDED.tx_hash,
    from_address = EXCLUDED.from_address,
    to_address = EXCLUDED.to_address,
    amount = EXCLUDED.amount,
    fee = EXCLUDED.fee,
    token = EXCLUDED.token,
    block_hash = EXCLUDED.block_hash,
    block_height = EXCLUDED.block_height,
    chain_id = EXCLUDED.chain_id`

	batch := &pgx.Batch{}
	for _, row := range rows {
		var toAddr any
		if row.To != nil {
			toAddr = addressHex(*row.To)
		}
		amount := "0"
		if row.Amount != nil {
			amount = row.Amount.String()
		}
		fee := "0"
		if row.Fee != nil {
			fee = row.Fee.String()
		}
		batch.Queue(q,
			row.RefID,
			strings.ToLower(row.TxHash.Hex()),
			addressHex(row.From),
			toAddr,
			amount,
			fee,
			addressHex(row.Token),
			strings.ToLower(row.BlockHash.Hex()),
			row.BlockHeight,
			row.ChainID,
		)
	}

	br := tx.SendBatch(ctx, batch)
	defer br.Close()

	for i := 0; i < len(rows); i++ {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("store: insert transaction %s: %w", rows[i].RefID, err)
		}
	}
	return nil
}

func addressHex(addr common.Address) string {
	return strings.ToLower(addr.Hex())
}
