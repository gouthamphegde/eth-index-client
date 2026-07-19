package decode

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

func TestTransfers(t *testing.T) {
	from := common.HexToAddress("0x1000000000000000000000000000000000000001")
	to := common.HexToAddress("0x2000000000000000000000000000000000000002")
	token := common.HexToAddress("0x3000000000000000000000000000000000000003")
	tx := types.NewTx(&types.LegacyTx{To: &to, Value: big.NewInt(7)})

	tests := []struct {
		name     string
		logs     []*types.Log
		wantKind ethmodel.TransferKind
		want     int
	}{
		{name: "native", wantKind: ethmodel.TransferNative, want: 1},
		{
			name: "erc20", wantKind: ethmodel.TransferERC20, want: 2,
			logs: []*types.Log{{
				Address: token, TxHash: tx.Hash(), Index: 4,
				Topics: []common.Hash{transferTopic, addressTopic(from), addressTopic(to)},
				Data:   word(99),
			}},
		},
		{
			name: "erc721", wantKind: ethmodel.TransferERC721, want: 2,
			logs: []*types.Log{{
				Address: token, TxHash: tx.Hash(), Index: 5,
				Topics: []common.Hash{transferTopic, addressTopic(from), addressTopic(to), common.BigToHash(big.NewInt(42))},
			}},
		},
		{
			name: "erc1155 single", wantKind: ethmodel.TransferERC1155, want: 2,
			logs: []*types.Log{{
				Address: token, TxHash: tx.Hash(), Index: 6,
				Topics: []common.Hash{transferSingleTopic, common.Hash{}, addressTopic(from), addressTopic(to)},
				Data:   append(word(12), word(3)...),
			}},
		},
		{
			name: "erc1155 batch", wantKind: ethmodel.TransferERC1155, want: 3,
			logs: []*types.Log{{
				Address: token, TxHash: tx.Hash(), Index: 7,
				Topics: []common.Hash{transferBatchTopic, common.Hash{}, addressTopic(from), addressTopic(to)},
				Data:   batchData([]uint64{10, 11}, []uint64{2, 4}),
			}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			receipt := &types.Receipt{Status: types.ReceiptStatusSuccessful, Logs: tc.logs}
			got := Transfers(tx, receipt, from)
			if len(got) != tc.want {
				t.Fatalf("Transfers count = %d, want %d", len(got), tc.want)
			}
			if got[len(got)-1].Kind != tc.wantKind {
				t.Errorf("last transfer kind = %s, want %s", got[len(got)-1].Kind, tc.wantKind)
			}
			if tc.wantKind != ethmodel.TransferNative && got[len(got)-1].Token != token {
				t.Errorf("token = %s, want %s", got[len(got)-1].Token, token)
			}
		})
	}
}

func TestTransfersReverted(t *testing.T) {
	to := common.HexToAddress("0x2000000000000000000000000000000000000002")
	tx := types.NewTx(&types.LegacyTx{To: &to, Value: big.NewInt(7)})
	if got := Transfers(tx, &types.Receipt{Status: types.ReceiptStatusFailed}, common.Address{}); len(got) != 0 {
		t.Fatalf("Transfers reverted count = %d, want 0", len(got))
	}
}

func addressTopic(address common.Address) common.Hash {
	return common.BytesToHash(address.Bytes())
}

func word(value uint64) []byte {
	return common.LeftPadBytes(new(big.Int).SetUint64(value).Bytes(), 32)
}

func batchData(ids, amounts []uint64) []byte {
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
