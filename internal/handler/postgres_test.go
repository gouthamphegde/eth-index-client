package handler

import (
	"context"
	"io"
	"log/slog"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/google/uuid"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
	"github.com/gouthamphegde/eth-index-client/internal/store"
)

func TestPostgresHandleBlock(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()

	if err := store.MigrateUp(dsn); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	pool, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewPostgres(pool, logger)

	blockHash := common.HexToHash("0x1111111111111111111111111111111111111111111111111111111111111111")
	parentHash := common.HexToHash("0x2222222222222222222222222222222222222222222222222222222222222222")
	txHash := common.HexToHash("0x3333333333333333333333333333333333333333333333333333333333333333")
	from := common.HexToAddress("0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	to := common.HexToAddress("0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	token := common.HexToAddress("0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48")
	nativeRef := uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeee1")
	tokenRef := uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeee2")

	const chainID uint64 = 1
	const blockNumber uint64 = 900000001

	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.transactions WHERE chain_id = $1 AND block_height = $2`, chainID, blockNumber)
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`, chainID, blockNumber)
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.transactions WHERE chain_id = $1 AND block_height = $2`, chainID, blockNumber+1)
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`, chainID, blockNumber+1)
	})

	enriched := &ethmodel.EnrichedBlock{
		Block: ethmodel.Block{
			ChainID:          chainID,
			Number:           blockNumber,
			Hash:             blockHash,
			ParentHash:       parentHash,
			Time:             time.Unix(1_700_000_000, 0).UTC(),
			State:            ethmodel.BlockStateFinalized,
			ProcessingStatus: ethmodel.BlockProcessingPending,
		},
		Transactions: []ethmodel.Transaction{
			{
				RefID:       nativeRef,
				TxHash:      txHash,
				From:        from,
				To:          &to,
				Amount:      big.NewInt(1_000_000_000_000_000_000),
				Fee:         big.NewInt(21_000),
				Token:       common.Address{},
				BlockHash:   blockHash,
				BlockHeight: blockNumber,
				ChainID:     chainID,
			},
			{
				RefID:       tokenRef,
				TxHash:      txHash,
				From:        from,
				To:          &to,
				Amount:      big.NewInt(5_000_000),
				Fee:         big.NewInt(21_000),
				Token:       token,
				BlockHash:   blockHash,
				BlockHeight: blockNumber,
				ChainID:     chainID,
			},
		},
	}

	if err := h.HandleBlock(ctx, enriched); err != nil {
		t.Fatalf("HandleBlock: %v", err)
	}

	var blockCount, txCount int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`,
		chainID, blockNumber,
	).Scan(&blockCount); err != nil {
		t.Fatalf("count blocks: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.transactions WHERE chain_id = $1 AND block_height = $2`,
		chainID, blockNumber,
	).Scan(&txCount); err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	if blockCount != 1 {
		t.Fatalf("blocks count = %d, want 1", blockCount)
	}
	if txCount != 2 {
		t.Fatalf("transactions count = %d, want 2", txCount)
	}

	var fromAddr, tokenAddr, amount, status string
	if err := pool.QueryRow(ctx,
		`SELECT from_address, token, amount::text FROM evm_client.transactions WHERE ref_id = $1`,
		nativeRef,
	).Scan(&fromAddr, &tokenAddr, &amount); err != nil {
		t.Fatalf("scan native row: %v", err)
	}
	if fromAddr != strings.ToLower(from.Hex()) {
		t.Fatalf("from_address = %q, want lowercase", fromAddr)
	}
	if tokenAddr != "0x0000000000000000000000000000000000000000" {
		t.Fatalf("native token = %q, want zero address", tokenAddr)
	}
	if amount != "1000000000000000000" {
		t.Fatalf("amount = %q, want 1000000000000000000", amount)
	}
	if err := pool.QueryRow(ctx,
		`SELECT block_processing_status FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`,
		chainID, blockNumber,
	).Scan(&status); err != nil {
		t.Fatalf("scan status: %v", err)
	}
	if status != ethmodel.BlockProcessingProcessed {
		t.Fatalf("status = %q, want %q", status, ethmodel.BlockProcessingProcessed)
	}

	if err := h.HandleBlock(ctx, enriched); err != nil {
		t.Fatalf("HandleBlock idempotent: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`,
		chainID, blockNumber,
	).Scan(&blockCount); err != nil {
		t.Fatalf("recount blocks: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.transactions WHERE chain_id = $1 AND block_height = $2`,
		chainID, blockNumber,
	).Scan(&txCount); err != nil {
		t.Fatalf("recount transactions: %v", err)
	}
	if blockCount != 1 || txCount != 2 {
		t.Fatalf("after reprocess: blocks=%d txs=%d, want 1/2", blockCount, txCount)
	}

	emptyBlock := &ethmodel.EnrichedBlock{
		Block: ethmodel.Block{
			ChainID:          chainID,
			Number:           blockNumber + 1,
			Hash:             common.HexToHash("0x4444444444444444444444444444444444444444444444444444444444444444"),
			ParentHash:       blockHash,
			Time:             time.Unix(1_700_000_012, 0).UTC(),
			State:            ethmodel.BlockStateFinalized,
			ProcessingStatus: ethmodel.BlockProcessingPending,
		},
		Transactions: nil,
	}
	if err := h.HandleBlock(ctx, emptyBlock); err != nil {
		t.Fatalf("HandleBlock empty: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`,
		chainID, blockNumber+1,
	).Scan(&blockCount); err != nil {
		t.Fatalf("count empty block: %v", err)
	}
	if blockCount != 1 {
		t.Fatalf("empty block count = %d, want 1", blockCount)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.transactions WHERE chain_id = $1 AND block_height = $2`,
		chainID, blockNumber+1,
	).Scan(&txCount); err != nil {
		t.Fatalf("count empty txs: %v", err)
	}
	if txCount != 0 {
		t.Fatalf("empty block txs = %d, want 0", txCount)
	}
}

func TestPostgresHandleReorg(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()

	if err := store.MigrateUp(dsn); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	pool, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewPostgres(pool, logger)

	const chainID uint64 = 1
	const forkHeight uint64 = 900000050
	const orphanA = forkHeight + 1
	const orphanB = forkHeight + 2

	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.transactions WHERE chain_id = $1 AND block_height BETWEEN $2 AND $3`, chainID, forkHeight, orphanB)
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.blocks WHERE chain_id = $1 AND block_number BETWEEN $2 AND $3`, chainID, forkHeight, orphanB)
	})

	seed := func(n uint64) common.Hash {
		var hash common.Hash
		hash[0] = byte(n)
		return hash
	}
	to := common.HexToAddress("0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	insert := func(n uint64) {
		t.Helper()
		enriched := &ethmodel.EnrichedBlock{
			Block: ethmodel.Block{
				ChainID: chainID, Number: n, Hash: seed(n), ParentHash: seed(n - 1),
				Time: time.Unix(1_700_000_000, 0).UTC(), State: ethmodel.BlockStateUnfinalized,
				ProcessingStatus: ethmodel.BlockProcessingPending,
			},
			Transactions: []ethmodel.Transaction{{
				RefID: uuid.New(), TxHash: common.BigToHash(big.NewInt(int64(n))),
				From: common.HexToAddress("0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
				To:   &to, Amount: big.NewInt(int64(n)), Fee: big.NewInt(21_000),
				Token: common.Address{}, BlockHash: seed(n), BlockHeight: n, ChainID: chainID,
			}},
		}
		if err := h.HandleBlock(ctx, enriched); err != nil {
			t.Fatalf("HandleBlock(%d): %v", n, err)
		}
	}
	insert(forkHeight)
	insert(orphanA)
	insert(orphanB)

	ev := &ethmodel.ReorgEvent{ChainID: chainID, ForkHeight: forkHeight, OldMax: orphanB}
	if err := h.HandleReorg(ctx, ev); err != nil {
		t.Fatalf("HandleReorg: %v", err)
	}

	if len(ev.OrphanedBlocks) != 2 {
		t.Fatalf("OrphanedBlocks = %d, want 2", len(ev.OrphanedBlocks))
	}
	if ev.OrphanedBlocks[0].Number != orphanA || ev.OrphanedBlocks[1].Number != orphanB {
		t.Fatalf("OrphanedBlocks numbers = %d,%d want %d,%d",
			ev.OrphanedBlocks[0].Number, ev.OrphanedBlocks[1].Number, orphanA, orphanB)
	}
	if len(ev.OrphanedTransactions) != 2 {
		t.Fatalf("OrphanedTransactions = %d, want 2", len(ev.OrphanedTransactions))
	}

	var remainingBlocks, remainingTxs int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.blocks WHERE chain_id = $1 AND block_number > $2`,
		chainID, forkHeight,
	).Scan(&remainingBlocks); err != nil {
		t.Fatalf("count blocks: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.transactions WHERE chain_id = $1 AND block_height > $2`,
		chainID, forkHeight,
	).Scan(&remainingTxs); err != nil {
		t.Fatalf("count txs: %v", err)
	}
	if remainingBlocks != 0 || remainingTxs != 0 {
		t.Fatalf("after reorg: blocks=%d txs=%d above fork, want 0/0", remainingBlocks, remainingTxs)
	}

	var kept int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`,
		chainID, forkHeight,
	).Scan(&kept); err != nil {
		t.Fatalf("count fork block: %v", err)
	}
	if kept != 1 {
		t.Fatalf("fork block kept = %d, want 1", kept)
	}
}
