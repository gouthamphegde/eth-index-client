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

	p := New(fakeFetcher{block: block, receipts: []*types.Receipt{receipt}}, 1, nil)
	got, err := p.Process(context.Background(), 100)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if got.Block.Number != 100 || got.Block.ChainID != 1 {
		t.Fatalf("Block = %+v, want number 100 chain 1", got.Block)
	}
	if got.Block.State != ethmodel.BlockStateUnfinalized || got.Block.ProcessingStatus != ethmodel.BlockProcessingPending {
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

func TestProcessorFlattensERC20TransferIntoTransaction(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	signer := crypto.PubkeyToAddress(key.PublicKey)
	token := common.HexToAddress("0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48") // USDC
	tokenFrom := common.HexToAddress("0x1000000000000000000000000000000000000001")
	tokenTo := common.HexToAddress("0x2000000000000000000000000000000000000002")
	contract := common.HexToAddress("0x3000000000000000000000000000000000000003")

	unsigned := types.NewTx(&types.LegacyTx{
		Nonce: 1, To: &contract, Value: big.NewInt(0), Gas: 65_000, GasPrice: big.NewInt(2),
	})
	tx, err := types.SignTx(unsigned, types.LatestSignerForChainID(big.NewInt(1)), key)
	if err != nil {
		t.Fatalf("SignTx: %v", err)
	}

	transferTopic := crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))
	receipt := &types.Receipt{
		Type: tx.Type(), Status: types.ReceiptStatusSuccessful,
		CumulativeGasUsed: 65_000, GasUsed: 65_000, TxHash: tx.Hash(),
		EffectiveGasPrice: big.NewInt(2),
		Logs: []*types.Log{{
			Address: token, TxHash: tx.Hash(), Index: 0,
			Topics: []common.Hash{
				transferTopic,
				common.BytesToHash(tokenFrom.Bytes()),
				common.BytesToHash(tokenTo.Bytes()),
			},
			Data: common.LeftPadBytes(big.NewInt(1_500_000).Bytes(), 32), // 1.5 USDC (6 decimals)
		}},
	}
	header := &types.Header{Number: big.NewInt(200), Time: 1_700_000_100, GasLimit: 30_000_000}
	block := types.NewBlockWithHeader(header).WithBody(types.Body{Transactions: []*types.Transaction{tx}})

	got, err := New(fakeFetcher{block: block, receipts: []*types.Receipt{receipt}}, 1, []common.Address{token}).Process(context.Background(), 200)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(got.Transactions) != 2 {
		t.Fatalf("Transactions count = %d, want 2 (primary + erc20)", len(got.Transactions))
	}

	primary, tokenRow := got.Transactions[0], got.Transactions[1]
	wantFee := big.NewInt(130_000) // 65000 gas * 2 wei

	t.Logf("primary: tx=%s from=%s to=%s amount=%s fee=%s token=%s",
		primary.TxHash.Hex(), primary.From.Hex(), primary.To.Hex(), primary.Amount, primary.Fee, primary.Token.Hex())
	t.Logf("token:   tx=%s from=%s to=%s amount=%s fee=%s token=%s",
		tokenRow.TxHash.Hex(), tokenRow.From.Hex(), tokenRow.To.Hex(), tokenRow.Amount, tokenRow.Fee, tokenRow.Token.Hex())

	if primary.From != signer || primary.Token != (common.Address{}) || primary.Amount.Sign() != 0 {
		t.Fatalf("primary row = from=%s token=%s amount=%s", primary.From, primary.Token, primary.Amount)
	}
	if primary.Fee.Cmp(wantFee) != 0 {
		t.Fatalf("primary fee = %s, want %s", primary.Fee, wantFee)
	}
	if tokenRow.TxHash != primary.TxHash {
		t.Fatalf("token tx_hash = %s, want same as primary %s", tokenRow.TxHash, primary.TxHash)
	}
	if tokenRow.From != tokenFrom || tokenRow.To == nil || *tokenRow.To != tokenTo {
		t.Fatalf("token from/to = %s/%v, want %s/%s", tokenRow.From, tokenRow.To, tokenFrom, tokenTo)
	}
	if tokenRow.Token != token {
		t.Fatalf("token address = %s, want %s", tokenRow.Token, token)
	}
	if tokenRow.Amount.Cmp(big.NewInt(1_500_000)) != 0 {
		t.Fatalf("token amount = %s, want 1500000", tokenRow.Amount)
	}
	if tokenRow.Fee.Cmp(wantFee) != 0 {
		t.Fatalf("token fee = %s, want same as primary %s", tokenRow.Fee, wantFee)
	}
	if tokenRow.RefID == primary.RefID {
		t.Fatal("token RefID must differ from primary RefID")
	}
	wantPrimaryID := refID(1, tx.Hash(), -1, 0)
	wantTokenID := refID(1, tx.Hash(), 0, 0)
	if primary.RefID != wantPrimaryID {
		t.Fatalf("primary RefID = %s, want %s", primary.RefID, wantPrimaryID)
	}
	if tokenRow.RefID != wantTokenID {
		t.Fatalf("token RefID = %s, want %s", tokenRow.RefID, wantTokenID)
	}
}

func TestProcessorRefIDDeterministic(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	token := common.HexToAddress("0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48")
	tokenFrom := common.HexToAddress("0x1000000000000000000000000000000000000001")
	tokenTo := common.HexToAddress("0x2000000000000000000000000000000000000002")
	contract := common.HexToAddress("0x3000000000000000000000000000000000000003")

	unsigned := types.NewTx(&types.LegacyTx{
		Nonce: 1, To: &contract, Value: big.NewInt(0), Gas: 65_000, GasPrice: big.NewInt(2),
	})
	tx, err := types.SignTx(unsigned, types.LatestSignerForChainID(big.NewInt(1)), key)
	if err != nil {
		t.Fatalf("SignTx: %v", err)
	}
	transferTopic := crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))
	receipt := &types.Receipt{
		Type: tx.Type(), Status: types.ReceiptStatusSuccessful,
		CumulativeGasUsed: 65_000, GasUsed: 65_000, TxHash: tx.Hash(),
		EffectiveGasPrice: big.NewInt(2),
		Logs: []*types.Log{{
			Address: token, TxHash: tx.Hash(), Index: 0,
			Topics: []common.Hash{
				transferTopic,
				common.BytesToHash(tokenFrom.Bytes()),
				common.BytesToHash(tokenTo.Bytes()),
			},
			Data: common.LeftPadBytes(big.NewInt(1_500_000).Bytes(), 32),
		}},
	}
	header := &types.Header{Number: big.NewInt(200), Time: 1_700_000_100, GasLimit: 30_000_000}
	block := types.NewBlockWithHeader(header).WithBody(types.Body{Transactions: []*types.Transaction{tx}})
	fetcher := fakeFetcher{block: block, receipts: []*types.Receipt{receipt}}

	first, err := New(fetcher, 1, []common.Address{token}).Process(context.Background(), 200)
	if err != nil {
		t.Fatalf("Process first: %v", err)
	}
	second, err := New(fetcher, 1, []common.Address{token}).Process(context.Background(), 200)
	if err != nil {
		t.Fatalf("Process second: %v", err)
	}
	if len(first.Transactions) != len(second.Transactions) {
		t.Fatalf("row counts differ: %d vs %d", len(first.Transactions), len(second.Transactions))
	}
	for i := range first.Transactions {
		if first.Transactions[i].RefID != second.Transactions[i].RefID {
			t.Fatalf("row %d RefID changed across runs: %s vs %s", i, first.Transactions[i].RefID, second.Transactions[i].RefID)
		}
	}
}

func TestProcessorDistinctRefIDsForMultipleERC20Logs(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	token := common.HexToAddress("0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48")
	fromA := common.HexToAddress("0x1000000000000000000000000000000000000001")
	toA := common.HexToAddress("0x2000000000000000000000000000000000000002")
	fromB := common.HexToAddress("0x3000000000000000000000000000000000000003")
	toB := common.HexToAddress("0x4000000000000000000000000000000000000004")
	contract := common.HexToAddress("0x5000000000000000000000000000000000000005")

	unsigned := types.NewTx(&types.LegacyTx{
		Nonce: 1, To: &contract, Value: big.NewInt(0), Gas: 100_000, GasPrice: big.NewInt(2),
	})
	tx, err := types.SignTx(unsigned, types.LatestSignerForChainID(big.NewInt(1)), key)
	if err != nil {
		t.Fatalf("SignTx: %v", err)
	}
	transferTopic := crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))
	receipt := &types.Receipt{
		Type: tx.Type(), Status: types.ReceiptStatusSuccessful,
		CumulativeGasUsed: 100_000, GasUsed: 100_000, TxHash: tx.Hash(),
		EffectiveGasPrice: big.NewInt(2),
		Logs: []*types.Log{
			{
				Address: token, TxHash: tx.Hash(), Index: 3,
				Topics: []common.Hash{transferTopic, common.BytesToHash(fromA.Bytes()), common.BytesToHash(toA.Bytes())},
				Data:   common.LeftPadBytes(big.NewInt(100).Bytes(), 32),
			},
			{
				Address: token, TxHash: tx.Hash(), Index: 7,
				Topics: []common.Hash{transferTopic, common.BytesToHash(fromB.Bytes()), common.BytesToHash(toB.Bytes())},
				Data:   common.LeftPadBytes(big.NewInt(200).Bytes(), 32),
			},
		},
	}
	header := &types.Header{Number: big.NewInt(300), Time: 1_700_000_200, GasLimit: 30_000_000}
	block := types.NewBlockWithHeader(header).WithBody(types.Body{Transactions: []*types.Transaction{tx}})

	got, err := New(fakeFetcher{block: block, receipts: []*types.Receipt{receipt}}, 1, []common.Address{token}).Process(context.Background(), 300)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(got.Transactions) != 3 {
		t.Fatalf("Transactions count = %d, want 3 (primary + 2 erc20)", len(got.Transactions))
	}

	primary, first, second := got.Transactions[0], got.Transactions[1], got.Transactions[2]
	wantPrimary := refID(1, tx.Hash(), -1, 0)
	wantFirst := refID(1, tx.Hash(), 3, 0)
	wantSecond := refID(1, tx.Hash(), 7, 0)
	if primary.RefID != wantPrimary || first.RefID != wantFirst || second.RefID != wantSecond {
		t.Fatalf("RefIDs = %s/%s/%s, want %s/%s/%s",
			primary.RefID, first.RefID, second.RefID, wantPrimary, wantFirst, wantSecond)
	}
	if first.RefID == second.RefID {
		t.Fatal("token rows with distinct LogIndex must have distinct RefIDs")
	}
}

func TestProcessorTransferBatchDistinctOrdinals(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	token := common.HexToAddress("0x3000000000000000000000000000000000000003")
	from := common.HexToAddress("0x1000000000000000000000000000000000000001")
	to := common.HexToAddress("0x2000000000000000000000000000000000000002")
	contract := common.HexToAddress("0x4000000000000000000000000000000000000004")

	unsigned := types.NewTx(&types.LegacyTx{
		Nonce: 1, To: &contract, Value: big.NewInt(0), Gas: 120_000, GasPrice: big.NewInt(1),
	})
	tx, err := types.SignTx(unsigned, types.LatestSignerForChainID(big.NewInt(1)), key)
	if err != nil {
		t.Fatalf("SignTx: %v", err)
	}
	transferBatchTopic := crypto.Keccak256Hash([]byte("TransferBatch(address,address,address,uint256[],uint256[])"))
	receipt := &types.Receipt{
		Type: tx.Type(), Status: types.ReceiptStatusSuccessful,
		CumulativeGasUsed: 120_000, GasUsed: 120_000, TxHash: tx.Hash(),
		EffectiveGasPrice: big.NewInt(1),
		Logs: []*types.Log{{
			Address: token, TxHash: tx.Hash(), Index: 9,
			Topics: []common.Hash{
				transferBatchTopic,
				{},
				common.BytesToHash(from.Bytes()),
				common.BytesToHash(to.Bytes()),
			},
			Data: transferBatchData([]uint64{10, 11}, []uint64{2, 4}),
		}},
	}
	header := &types.Header{Number: big.NewInt(400), Time: 1_700_000_300, GasLimit: 30_000_000}
	block := types.NewBlockWithHeader(header).WithBody(types.Body{Transactions: []*types.Transaction{tx}})

	got, err := New(fakeFetcher{block: block, receipts: []*types.Receipt{receipt}}, 1, []common.Address{token}).Process(context.Background(), 400)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(got.Transactions) != 3 {
		t.Fatalf("Transactions count = %d, want 3 (primary + 2 batch transfers)", len(got.Transactions))
	}

	first, second := got.Transactions[1], got.Transactions[2]
	wantFirst := refID(1, tx.Hash(), 9, 0)
	wantSecond := refID(1, tx.Hash(), 9, 1)
	if first.RefID != wantFirst || second.RefID != wantSecond {
		t.Fatalf("batch RefIDs = %s/%s, want %s/%s", first.RefID, second.RefID, wantFirst, wantSecond)
	}
	if first.RefID == second.RefID {
		t.Fatal("TransferBatch rows sharing LogIndex must differ by ordinal")
	}
}

func TestProcessorFiltersUnregisteredTokenTransfers(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	usdc := common.HexToAddress("0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48")
	other := common.HexToAddress("0x1111111111111111111111111111111111111111")
	tokenFrom := common.HexToAddress("0x1000000000000000000000000000000000000001")
	tokenTo := common.HexToAddress("0x2000000000000000000000000000000000000002")
	contract := common.HexToAddress("0x3000000000000000000000000000000000000003")

	unsigned := types.NewTx(&types.LegacyTx{
		Nonce: 1, To: &contract, Value: big.NewInt(0), Gas: 80_000, GasPrice: big.NewInt(2),
	})
	tx, err := types.SignTx(unsigned, types.LatestSignerForChainID(big.NewInt(1)), key)
	if err != nil {
		t.Fatalf("SignTx: %v", err)
	}
	transferTopic := crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))
	receipt := &types.Receipt{
		Type: tx.Type(), Status: types.ReceiptStatusSuccessful,
		CumulativeGasUsed: 80_000, GasUsed: 80_000, TxHash: tx.Hash(),
		EffectiveGasPrice: big.NewInt(2),
		Logs: []*types.Log{
			{
				Address: other, TxHash: tx.Hash(), Index: 0,
				Topics: []common.Hash{transferTopic, common.BytesToHash(tokenFrom.Bytes()), common.BytesToHash(tokenTo.Bytes())},
				Data:   common.LeftPadBytes(big.NewInt(999).Bytes(), 32),
			},
			{
				Address: usdc, TxHash: tx.Hash(), Index: 1,
				Topics: []common.Hash{transferTopic, common.BytesToHash(tokenFrom.Bytes()), common.BytesToHash(tokenTo.Bytes())},
				Data:   common.LeftPadBytes(big.NewInt(1_500_000).Bytes(), 32),
			},
		},
	}
	header := &types.Header{Number: big.NewInt(500), Time: 1_700_000_400, GasLimit: 30_000_000}
	block := types.NewBlockWithHeader(header).WithBody(types.Body{Transactions: []*types.Transaction{tx}})

	got, err := New(fakeFetcher{block: block, receipts: []*types.Receipt{receipt}}, 1, []common.Address{usdc}).Process(context.Background(), 500)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(got.Transactions) != 2 {
		t.Fatalf("Transactions count = %d, want 2 (primary + registered usdc only)", len(got.Transactions))
	}
	if got.Transactions[0].Token != (common.Address{}) {
		t.Fatalf("primary Token = %s, want zero", got.Transactions[0].Token)
	}
	if got.Transactions[1].Token != usdc {
		t.Fatalf("token row Token = %s, want USDC %s", got.Transactions[1].Token, usdc)
	}
	if got.Transactions[1].Amount.Cmp(big.NewInt(1_500_000)) != 0 {
		t.Fatalf("token amount = %s, want 1500000", got.Transactions[1].Amount)
	}

	empty, err := New(fakeFetcher{block: block, receipts: []*types.Receipt{receipt}}, 1, nil).Process(context.Background(), 500)
	if err != nil {
		t.Fatalf("Process empty registry: %v", err)
	}
	if len(empty.Transactions) != 1 {
		t.Fatalf("empty registry Transactions count = %d, want 1 (native only)", len(empty.Transactions))
	}
}

func transferBatchData(ids, amounts []uint64) []byte {
	word := func(value uint64) []byte {
		return common.LeftPadBytes(new(big.Int).SetUint64(value).Bytes(), 32)
	}
	secondOffset := uint64(64 + 32 + len(ids)*32)
	data := append(word(64), word(secondOffset)...)
	data = append(data, word(uint64(len(ids)))...)
	for _, id := range ids {
		data = append(data, word(id)...)
	}
	data = append(data, word(uint64(len(amounts)))...)
	for _, amount := range amounts {
		data = append(data, word(amount)...)
	}
	return data
}
