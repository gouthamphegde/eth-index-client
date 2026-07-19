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
	txHash := common.HexToHash("0xabc")

	tests := []struct {
		name     string
		logs     []*types.Log
		wantKind ethmodel.TransferKind
		want     int
	}{
		{name: "no logs", want: 0},
		{
			name: "erc20", wantKind: ethmodel.TransferERC20, want: 1,
			logs: []*types.Log{{
				Address: token, TxHash: txHash, Index: 4,
				Topics: []common.Hash{transferTopic, addressTopic(from), addressTopic(to)},
				Data:   word(99),
			}},
		},
		{
			name: "erc721", wantKind: ethmodel.TransferERC721, want: 1,
			logs: []*types.Log{{
				Address: token, TxHash: txHash, Index: 5,
				Topics: []common.Hash{transferTopic, addressTopic(from), addressTopic(to), common.BigToHash(big.NewInt(42))},
			}},
		},
		{
			name: "erc1155 single", wantKind: ethmodel.TransferERC1155, want: 1,
			logs: []*types.Log{{
				Address: token, TxHash: txHash, Index: 6,
				Topics: []common.Hash{transferSingleTopic, {}, addressTopic(from), addressTopic(to)},
				Data:   append(word(12), word(3)...),
			}},
		},
		{
			name: "erc1155 batch", wantKind: ethmodel.TransferERC1155, want: 2,
			logs: []*types.Log{{
				Address: token, TxHash: txHash, Index: 7,
				Topics: []common.Hash{transferBatchTopic, {}, addressTopic(from), addressTopic(to)},
				Data:   batchData([]uint64{10, 11}, []uint64{2, 4}),
			}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			receipt := &types.Receipt{Status: types.ReceiptStatusSuccessful, Logs: tc.logs}
			got := Transfers(receipt)
			if len(got) != tc.want {
				t.Fatalf("Transfers count = %d, want %d", len(got), tc.want)
			}
			if tc.want == 0 {
				return
			}
			if got[len(got)-1].Kind != tc.wantKind {
				t.Errorf("last transfer kind = %s, want %s", got[len(got)-1].Kind, tc.wantKind)
			}
			if got[len(got)-1].Token != token {
				t.Errorf("token = %s, want %s", got[len(got)-1].Token, token)
			}
		})
	}
}

func TestTransfersReverted(t *testing.T) {
	token := common.HexToAddress("0x3000000000000000000000000000000000000003")
	from := common.HexToAddress("0x1000000000000000000000000000000000000001")
	to := common.HexToAddress("0x2000000000000000000000000000000000000002")
	receipt := &types.Receipt{
		Status: types.ReceiptStatusFailed,
		Logs: []*types.Log{{
			Address: token,
			Topics:  []common.Hash{transferTopic, addressTopic(from), addressTopic(to)},
			Data:    word(99),
		}},
	}
	if got := Transfers(receipt); len(got) != 0 {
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
