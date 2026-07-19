// Package decode converts Ethereum execution data into normalized domain types.
package decode

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

var (
	transferTopic       = crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))
	transferSingleTopic = crypto.Keccak256Hash([]byte("TransferSingle(address,address,address,uint256,uint256)"))
	transferBatchTopic  = crypto.Keccak256Hash([]byte("TransferBatch(address,address,address,uint256[],uint256[])"))
)

// Transfers derives successful native and token transfers for a transaction.
func Transfers(tx *types.Transaction, receipt *types.Receipt, from common.Address) []ethmodel.Transfer {
	if receipt.Status != types.ReceiptStatusSuccessful {
		return nil
	}

	transfers := make([]ethmodel.Transfer, 0, len(receipt.Logs)+1)
	if tx.Value().Sign() > 0 {
		to := tx.To()
		if to == nil && receipt.ContractAddress != (common.Address{}) {
			to = &receipt.ContractAddress
		}
		if to != nil {
			transfers = append(transfers, ethmodel.Transfer{
				TxHash:   tx.Hash(),
				LogIndex: -1,
				Kind:     ethmodel.TransferNative,
				From:     from,
				To:       *to,
				Amount:   new(big.Int).Set(tx.Value()),
			})
		}
	}

	for _, log := range receipt.Logs {
		if len(log.Topics) == 0 {
			continue
		}
		switch log.Topics[0] {
		case transferTopic:
			if transfer, ok := decodeTransfer(log); ok {
				transfers = append(transfers, transfer)
			}
		case transferSingleTopic:
			if transfer, ok := decodeTransferSingle(log); ok {
				transfers = append(transfers, transfer)
			}
		case transferBatchTopic:
			transfers = append(transfers, decodeTransferBatch(log)...)
		}
	}
	return transfers
}

func decodeTransfer(log *types.Log) (ethmodel.Transfer, bool) {
	if len(log.Topics) == 3 && len(log.Data) == 32 {
		return tokenTransfer(log, ethmodel.TransferERC20, topicAddress(log.Topics[1]), topicAddress(log.Topics[2]), new(big.Int).SetBytes(log.Data), nil), true
	}
	if len(log.Topics) == 4 && len(log.Data) == 0 {
		tokenID := new(big.Int).SetBytes(log.Topics[3][:])
		return tokenTransfer(log, ethmodel.TransferERC721, topicAddress(log.Topics[1]), topicAddress(log.Topics[2]), big.NewInt(1), tokenID), true
	}
	return ethmodel.Transfer{}, false
}

func decodeTransferSingle(log *types.Log) (ethmodel.Transfer, bool) {
	if len(log.Topics) != 4 || len(log.Data) != 64 {
		return ethmodel.Transfer{}, false
	}
	return tokenTransfer(
		log,
		ethmodel.TransferERC1155,
		topicAddress(log.Topics[2]),
		topicAddress(log.Topics[3]),
		new(big.Int).SetBytes(log.Data[32:64]),
		new(big.Int).SetBytes(log.Data[:32]),
	), true
}

func decodeTransferBatch(log *types.Log) []ethmodel.Transfer {
	if len(log.Topics) != 4 || len(log.Data) < 64 {
		return nil
	}
	ids, ok := dynamicUint256Array(log.Data, new(big.Int).SetBytes(log.Data[:32]))
	if !ok {
		return nil
	}
	amounts, ok := dynamicUint256Array(log.Data, new(big.Int).SetBytes(log.Data[32:64]))
	if !ok || len(ids) != len(amounts) {
		return nil
	}

	transfers := make([]ethmodel.Transfer, 0, len(ids))
	for i := range ids {
		transfers = append(transfers, tokenTransfer(
			log,
			ethmodel.TransferERC1155,
			topicAddress(log.Topics[2]),
			topicAddress(log.Topics[3]),
			amounts[i],
			ids[i],
		))
	}
	return transfers
}

func dynamicUint256Array(data []byte, offsetBig *big.Int) ([]*big.Int, bool) {
	if !offsetBig.IsUint64() {
		return nil, false
	}
	offset := offsetBig.Uint64()
	if offset > uint64(len(data)) || uint64(len(data))-offset < 32 {
		return nil, false
	}
	lengthBig := new(big.Int).SetBytes(data[offset : offset+32])
	if !lengthBig.IsUint64() {
		return nil, false
	}
	length := lengthBig.Uint64()
	start := offset + 32
	if length > (uint64(len(data))-start)/32 {
		return nil, false
	}
	values := make([]*big.Int, length)
	for i := uint64(0); i < length; i++ {
		pos := start + i*32
		values[i] = new(big.Int).SetBytes(data[pos : pos+32])
	}
	return values, true
}

func tokenTransfer(log *types.Log, kind ethmodel.TransferKind, from, to common.Address, amount, tokenID *big.Int) ethmodel.Transfer {
	return ethmodel.Transfer{
		TxHash:   log.TxHash,
		LogIndex: int64(log.Index),
		Kind:     kind,
		Token:    log.Address,
		From:     from,
		To:       to,
		Amount:   amount,
		TokenID:  tokenID,
	}
}

func topicAddress(topic common.Hash) common.Address {
	return common.BytesToAddress(topic[12:])
}
