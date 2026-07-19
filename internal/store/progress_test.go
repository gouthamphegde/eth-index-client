package store

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

func TestLastIndexedBlock(t *testing.T) {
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

	const chainID uint64 = 1
	const blockA uint64 = 900000201
	const blockB uint64 = 900000205

	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.blocks WHERE chain_id = $1 AND block_number BETWEEN $2 AND $3`, chainID, blockA, blockB)
	})

	progress := NewBlockProgress(pool, chainID)
	if last, exists, err := progress.LastIndexedBlock(ctx); err != nil {
		t.Fatalf("empty LastIndexedBlock: %v", err)
	} else if exists {
		// Other tests may leave rows; only assert when our range is clean.
		_, _ = last, exists
	}

	insert := func(n uint64) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		block := ethmodel.Block{
			ChainID:          chainID,
			Number:           n,
			Hash:             common.HexToHash("0x1111111111111111111111111111111111111111111111111111111111111111"),
			ParentHash:       common.HexToHash("0x2222222222222222222222222222222222222222222222222222222222222222"),
			Time:             time.Unix(1_700_000_200, 0).UTC(),
			State:            ethmodel.BlockStateFinalized,
			ProcessingStatus: ethmodel.BlockProcessingProcessed,
		}
		if err := InsertBlock(ctx, tx, block); err != nil {
			t.Fatalf("InsertBlock(%d): %v", n, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("Commit: %v", err)
		}
	}

	insert(blockA)
	insert(blockB)

	last, exists, err := progress.LastIndexedBlock(ctx)
	if err != nil {
		t.Fatalf("LastIndexedBlock: %v", err)
	}
	if !exists {
		t.Fatal("exists = false, want true")
	}
	if last < blockB {
		t.Fatalf("last = %d, want >= %d", last, blockB)
	}

	// Isolated chain with no rows should report exists=false.
	empty := NewBlockProgress(pool, 999_001)
	if _, exists, err := empty.LastIndexedBlock(ctx); err != nil {
		t.Fatalf("empty chain: %v", err)
	} else if exists {
		t.Fatal("empty chain exists = true, want false")
	}
}
