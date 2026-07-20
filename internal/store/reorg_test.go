package store

import (
	"context"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/google/uuid"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

func TestReorgRewindAndFinalize(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()

	if err := MigrateUp(dsn); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	pool, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	const chainID uint64 = 909
	const base uint64 = 900001000

	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.transactions WHERE chain_id = $1`, chainID)
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.blocks WHERE chain_id = $1`, chainID)
	})

	seed := func(n uint64) common.Hash {
		var h common.Hash
		h[0] = byte(n)
		h[1] = byte(n >> 8)
		return h
	}
	insert := func(n uint64, state string) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		block := ethmodel.Block{
			ChainID:          chainID,
			Number:           n,
			Hash:             seed(n),
			ParentHash:       seed(n - 1),
			Time:             time.Unix(1_700_000_000, 0).UTC(),
			State:            state,
			ProcessingStatus: ethmodel.BlockProcessingProcessed,
		}
		to := common.HexToAddress("0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
		row := ethmodel.Transaction{
			RefID:       uuid.New(),
			TxHash:      common.BigToHash(new(big.Int).SetUint64(n)),
			From:        common.HexToAddress("0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
			To:          &to,
			Amount:      big.NewInt(int64(n)),
			Fee:         big.NewInt(21_000),
			Token:       common.Address{},
			BlockHash:   seed(n),
			BlockHeight: n,
			ChainID:     chainID,
		}
		if err := InsertBlock(ctx, tx, block); err != nil {
			t.Fatalf("InsertBlock(%d): %v", n, err)
		}
		if err := InsertTransactions(ctx, tx, []ethmodel.Transaction{row}); err != nil {
			t.Fatalf("InsertTransactions(%d): %v", n, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("Commit(%d): %v", n, err)
		}
	}

	for n := base; n <= base+4; n++ {
		insert(n, ethmodel.BlockStateUnfinalized)
	}

	// BlockHashAt reflects what we stored.
	got, exists, err := BlockHashAt(ctx, pool, chainID, base+2)
	if err != nil {
		t.Fatalf("BlockHashAt: %v", err)
	}
	if !exists || got != seed(base+2) {
		t.Fatalf("BlockHashAt(%d) = %s exists=%v, want %s", base+2, got.Hex(), exists, seed(base+2).Hex())
	}
	if _, exists, _ := BlockHashAt(ctx, pool, chainID, base+99); exists {
		t.Fatal("BlockHashAt for absent height exists = true, want false")
	}

	// Upsert: rewriting a height with a new hash replaces the row.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin upsert: %v", err)
	}
	newHash := common.HexToHash("0xdeadbeef00000000000000000000000000000000000000000000000000000000")
	if err := InsertBlock(ctx, tx, ethmodel.Block{
		ChainID: chainID, Number: base + 2, Hash: newHash, ParentHash: seed(base + 1),
		Time: time.Unix(1_700_000_050, 0).UTC(), State: ethmodel.BlockStateUnfinalized,
		ProcessingStatus: ethmodel.BlockProcessingProcessed,
	}); err != nil {
		t.Fatalf("InsertBlock upsert: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("Commit upsert: %v", err)
	}
	if got, _, _ := BlockHashAt(ctx, pool, chainID, base+2); got != newHash {
		t.Fatalf("after upsert BlockHashAt(%d) = %s, want %s", base+2, got.Hex(), newHash.Hex())
	}

	// DeleteBlocksAbove captures the orphaned snapshot then deletes it.
	dtx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin delete: %v", err)
	}
	blocks, txs, err := DeleteBlocksAbove(ctx, dtx, chainID, base+1)
	if err != nil {
		t.Fatalf("DeleteBlocksAbove: %v", err)
	}
	if err := dtx.Commit(ctx); err != nil {
		t.Fatalf("Commit delete: %v", err)
	}
	// Heights base+2, base+3, base+4 orphaned.
	if len(blocks) != 3 || len(txs) != 3 {
		t.Fatalf("orphaned snapshot = %d blocks / %d txs, want 3/3", len(blocks), len(txs))
	}
	if blocks[0].Number != base+2 {
		t.Errorf("first orphaned block = %d, want %d", blocks[0].Number, base+2)
	}
	if blocks[0].Hash != newHash {
		t.Errorf("orphan snapshot hash = %s, want upserted %s", blocks[0].Hash.Hex(), newHash.Hex())
	}
	var remaining int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.blocks WHERE chain_id = $1 AND block_number > $2`,
		chainID, base+1,
	).Scan(&remaining); err != nil {
		t.Fatalf("count remaining: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("blocks above fork = %d, want 0", remaining)
	}
	var remainingTx int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.transactions WHERE chain_id = $1 AND block_height > $2`,
		chainID, base+1,
	).Scan(&remainingTx); err != nil {
		t.Fatalf("count remaining txs: %v", err)
	}
	if remainingTx != 0 {
		t.Fatalf("transactions above fork = %d, want 0", remainingTx)
	}

	// MarkFinalized promotes aged blocks once and is idempotent.
	heights, err := MarkFinalized(ctx, pool, chainID, base+1)
	if err != nil {
		t.Fatalf("MarkFinalized: %v", err)
	}
	if len(heights) != 2 {
		t.Fatalf("finalized heights = %v, want 2 (base, base+1)", heights)
	}
	again, err := MarkFinalized(ctx, pool, chainID, base+1)
	if err != nil {
		t.Fatalf("MarkFinalized again: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("second MarkFinalized = %v, want empty (idempotent)", again)
	}
	var state string
	if err := pool.QueryRow(ctx,
		`SELECT block_state FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`,
		chainID, base,
	).Scan(&state); err != nil {
		t.Fatalf("scan state: %v", err)
	}
	if state != ethmodel.BlockStateFinalized {
		t.Fatalf("block_state = %q, want %q", state, ethmodel.BlockStateFinalized)
	}
}
