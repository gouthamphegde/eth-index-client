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

func TestInsertBlockAndTransactions(t *testing.T) {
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
	const blockNumber uint64 = 900000101
	blockHash := common.HexToHash("0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	parentHash := common.HexToHash("0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	txHash := common.HexToHash("0xcccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc")
	from := common.HexToAddress("0xAaAaAaAaAaAaAaAaAaAaAaAaAaAaAaAaAaAaAaAa")
	to := common.HexToAddress("0xBbBbBbBbBbBbBbBbBbBbBbBbBbBbBbBbBbBbBbBb")
	token := common.HexToAddress("0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48")
	nativeRef := uuid.MustParse("bbbbbbbb-cccc-dddd-eeee-ffffffffffff")
	tokenRef := uuid.MustParse("cccccccc-dddd-eeee-ffff-aaaaaaaaaaaa")
	contractCreateRef := uuid.MustParse("dddddddd-eeee-ffff-aaaa-bbbbbbbbbbbb")

	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.transactions WHERE chain_id = $1 AND block_height BETWEEN $2 AND $3`, chainID, blockNumber, blockNumber+1)
		_, _ = pool.Exec(ctx, `DELETE FROM evm_client.blocks WHERE chain_id = $1 AND block_number BETWEEN $2 AND $3`, chainID, blockNumber, blockNumber+1)
	})

	block := ethmodel.Block{
		ChainID:          chainID,
		Number:           blockNumber,
		Hash:             blockHash,
		ParentHash:       parentHash,
		Time:             time.Unix(1_700_000_100, 0).UTC(),
		State:            ethmodel.BlockStateFinalized,
		ProcessingStatus: ethmodel.BlockProcessingProcessed,
	}
	rows := []ethmodel.Transaction{
		{
			RefID:       nativeRef,
			TxHash:      txHash,
			From:        from,
			To:          &to,
			Amount:      big.NewInt(42),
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
			Amount:      big.NewInt(1_000_000),
			Fee:         big.NewInt(21_000),
			Token:       token,
			BlockHash:   blockHash,
			BlockHeight: blockNumber,
			ChainID:     chainID,
		},
		{
			RefID:       contractCreateRef,
			TxHash:      common.HexToHash("0xdddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"),
			From:        from,
			To:          nil,
			Amount:      big.NewInt(0),
			Fee:         big.NewInt(100),
			Token:       common.Address{},
			BlockHash:   blockHash,
			BlockHeight: blockNumber,
			ChainID:     chainID,
		},
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := InsertBlock(ctx, tx, block); err != nil {
		t.Fatalf("InsertBlock: %v", err)
	}
	if err := InsertTransactions(ctx, tx, rows); err != nil {
		t.Fatalf("InsertTransactions: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	var fromAddr, tokenAddr string
	var toAddr *string
	if err := pool.QueryRow(ctx,
		`SELECT from_address, to_address, token FROM evm_client.transactions WHERE ref_id = $1`,
		nativeRef,
	).Scan(&fromAddr, &toAddr, &tokenAddr); err != nil {
		t.Fatalf("scan native: %v", err)
	}
	if fromAddr != strings.ToLower(from.Hex()) {
		t.Fatalf("from_address = %q, want lowercase", fromAddr)
	}
	if toAddr == nil || *toAddr != strings.ToLower(to.Hex()) {
		t.Fatalf("to_address = %v, want lowercase %s", toAddr, strings.ToLower(to.Hex()))
	}
	if tokenAddr != "0x0000000000000000000000000000000000000000" {
		t.Fatalf("native token = %q", tokenAddr)
	}

	if err := pool.QueryRow(ctx,
		`SELECT token FROM evm_client.transactions WHERE ref_id = $1`,
		tokenRef,
	).Scan(&tokenAddr); err != nil {
		t.Fatalf("scan token: %v", err)
	}
	if tokenAddr != strings.ToLower(token.Hex()) {
		t.Fatalf("token = %q, want lowercase", tokenAddr)
	}

	var nullTo *string
	if err := pool.QueryRow(ctx,
		`SELECT to_address FROM evm_client.transactions WHERE ref_id = $1`,
		contractCreateRef,
	).Scan(&nullTo); err != nil {
		t.Fatalf("scan nil To: %v", err)
	}
	if nullTo != nil {
		t.Fatalf("to_address = %v, want NULL", nullTo)
	}

	var status string
	if err := pool.QueryRow(ctx,
		`SELECT block_processing_status FROM evm_client.blocks WHERE chain_id = $1 AND block_number = $2`,
		chainID, blockNumber,
	).Scan(&status); err != nil {
		t.Fatalf("scan status: %v", err)
	}
	if status != ethmodel.BlockProcessingProcessed {
		t.Fatalf("status = %q, want %q", status, ethmodel.BlockProcessingProcessed)
	}

	// Idempotent re-insert.
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin reinsert: %v", err)
	}
	if err := InsertBlock(ctx, tx, block); err != nil {
		t.Fatalf("InsertBlock reinsert: %v", err)
	}
	if err := InsertTransactions(ctx, tx, rows); err != nil {
		t.Fatalf("InsertTransactions reinsert: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("Commit reinsert: %v", err)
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
		t.Fatalf("count txs: %v", err)
	}
	if blockCount != 1 || txCount != 3 {
		t.Fatalf("after reinsert: blocks=%d txs=%d, want 1/3", blockCount, txCount)
	}

	// Empty transaction slice is a no-op; block still writes.
	emptyBlock := ethmodel.Block{
		ChainID:          chainID,
		Number:           blockNumber + 1,
		Hash:             common.HexToHash("0xeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"),
		ParentHash:       blockHash,
		Time:             time.Unix(1_700_000_112, 0).UTC(),
		State:            ethmodel.BlockStateFinalized,
		ProcessingStatus: ethmodel.BlockProcessingProcessed,
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin empty: %v", err)
	}
	if err := InsertBlock(ctx, tx, emptyBlock); err != nil {
		t.Fatalf("InsertBlock empty: %v", err)
	}
	if err := InsertTransactions(ctx, tx, nil); err != nil {
		t.Fatalf("InsertTransactions empty: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("Commit empty: %v", err)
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
}
