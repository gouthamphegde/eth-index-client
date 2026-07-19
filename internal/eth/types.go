// Package eth defines the indexer's normalized Ethereum domain types.
package eth

import (
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

// TransferKind identifies the asset standard used by a logical transfer.
type TransferKind string

const (
	TransferNative  TransferKind = "native"
	TransferERC20   TransferKind = "erc20"
	TransferERC721  TransferKind = "erc721"
	TransferERC1155 TransferKind = "erc1155"
)

// EnrichedBlock combines block metadata, transactions, and logical transfers.
type EnrichedBlock struct {
	Number       uint64
	Hash         common.Hash
	ParentHash   common.Hash
	Timestamp    time.Time
	Transactions []Transaction
	Transfers    []Transfer
}

// Transaction records transaction intent and its execution result.
type Transaction struct {
	Hash    common.Hash
	From    common.Address
	To      *common.Address
	Value   *big.Int
	Input   []byte
	Status  uint64
	GasUsed uint64
	Logs    []Log
	Calls   []Call
}

// Log is an event emitted during transaction execution.
type Log struct {
	Address common.Address
	Topics  []common.Hash
	Data    []byte
	Index   uint
}

// Transfer is a normalized native or token value movement.
type Transfer struct {
	TxHash   common.Hash
	LogIndex int64
	Kind     TransferKind
	Token    common.Address
	From     common.Address
	To       common.Address
	Amount   *big.Int
	TokenID  *big.Int
}

// Call is one frame in a transaction execution trace.
type Call struct {
	Type    string
	From    common.Address
	To      *common.Address
	Value   *big.Int
	Gas     uint64
	GasUsed uint64
	Input   []byte
	Output  []byte
	Error   string
	Depth   int
}
