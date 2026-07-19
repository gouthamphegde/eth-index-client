package processor

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/trie"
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
	}
	header := &types.Header{Number: big.NewInt(100), Time: 1_700_000_000, GasLimit: 30_000_000}
	block := types.NewBlock(header, &types.Body{Transactions: []*types.Transaction{tx}}, []*types.Receipt{receipt}, trie.NewStackTrie(nil))

	p, err := New(fakeFetcher{block: block, receipts: []*types.Receipt{receipt}}, ProcessorOptions{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := p.Process(context.Background(), 100)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(got.Transactions) != 1 || got.Transactions[0].Hash != tx.Hash() {
		t.Fatalf("Transactions = %+v, want transaction %s", got.Transactions, tx.Hash())
	}
	if len(got.Transfers) != 1 || got.Transfers[0].Amount.Cmp(big.NewInt(10)) != 0 {
		t.Fatalf("Transfers = %+v, want one native transfer of 10", got.Transfers)
	}
	if got.Transfers[0].From != crypto.PubkeyToAddress(key.PublicKey) {
		t.Errorf("transfer sender = %s, want signer address", got.Transfers[0].From)
	}
}
