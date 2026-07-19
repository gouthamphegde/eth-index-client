package processor

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

type fakeFetcher struct {
	block    *types.Block
	receipts []*types.Receipt
}

func (f fakeFetcher) BlockByNumber(context.Context, uint64) (*types.Block, error) {
	return f.block, nil
}

func (f fakeFetcher) BlockReceipts(context.Context, uint64) ([]*types.Receipt, error) {
	return f.receipts, nil
}

func TestProcessorProcess(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	to := common.HexToAddress("0x2000000000000000000000000000000000000002")
	unsigned := types.NewTx(&types.LegacyTx{Nonce: 1, To: &to, Value: big.NewInt(10), Gas: 21_000, GasPrice: big.NewInt(1)})
	tx, err := types.SignTx(unsigned, types.LatestSignerForChainID(big.NewInt(1)), key)
	if err != nil {
		t.Fatalf("SignTx: %v", err)
	}
	receipt := &types.Receipt{
		Type: tx.Type(), Status: types.ReceiptStatusSuccessful,
		CumulativeGasUsed: 21_000, GasUsed: 21_000, TxHash: tx.Hash(),
		EffectiveGasPrice: big.NewInt(1),
	}
	header := &types.Header{Number: big.NewInt(100), Time: 1_700_000_000, GasLimit: 30_000_000}
	block := types.NewBlockWithHeader(header).WithBody(types.Body{Transactions: []*types.Transaction{tx}})

	p := New(fakeFetcher{block: block, receipts: []*types.Receipt{receipt}}, 1)
	got, err := p.Process(context.Background(), 100)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if got.Block.Number != 100 || got.Block.ChainID != 1 {
		t.Fatalf("Block = %+v, want number 100 chain 1", got.Block)
	}
	if got.Block.State != ethmodel.BlockStateFinalized || got.Block.ProcessingStatus != ethmodel.BlockProcessingPending {
		t.Fatalf("Block status = %s/%s", got.Block.State, got.Block.ProcessingStatus)
	}
	if len(got.Transactions) != 1 {
		t.Fatalf("Transactions count = %d, want 1", len(got.Transactions))
	}
	row := got.Transactions[0]
	if row.TxHash != tx.Hash() {
		t.Fatalf("TxHash = %s, want %s", row.TxHash, tx.Hash())
	}
	if row.Amount.Cmp(big.NewInt(10)) != 0 {
		t.Fatalf("Amount = %s, want 10", row.Amount)
	}
	if row.Fee.Cmp(big.NewInt(21_000)) != 0 {
		t.Fatalf("Fee = %s, want 21000", row.Fee)
	}
	if row.From != crypto.PubkeyToAddress(key.PublicKey) {
		t.Errorf("From = %s, want signer address", row.From)
	}
	if row.To == nil || *row.To != to {
		t.Errorf("To = %v, want %s", row.To, to)
	}
	if row.Token != (common.Address{}) {
		t.Errorf("Token = %s, want zero (native)", row.Token)
	}
	if row.BlockHeight != 100 || row.ChainID != 1 {
		t.Errorf("BlockHeight/ChainID = %d/%d, want 100/1", row.BlockHeight, row.ChainID)
	}
}
