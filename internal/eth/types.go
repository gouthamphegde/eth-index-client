// Package eth defines the indexer's normalized Ethereum domain types.
package eth

import (
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/google/uuid"
)

// TransferKind identifies the asset standard used by a logical transfer.
type TransferKind string

const (
	TransferNative  TransferKind = "native"
	TransferERC20   TransferKind = "erc20"
	TransferERC721  TransferKind = "erc721"
	TransferERC1155 TransferKind = "erc1155"
)

// Placeholder defaults until block finality / processing status are wired up.
const (
	BlockStateFinalized    = "finalized"
	BlockProcessingPending = "pending"
)

// Block holds the metadata for one indexed block.
type Block struct {
	ChainID          uint64
	Number           uint64
	Hash             common.Hash
	ParentHash       common.Hash
	Time             time.Time
	State            string
	ProcessingStatus string
}

// Transaction is one flattened value movement (native or token) within a block.
type Transaction struct {
	RefID       uuid.UUID
	TxHash      common.Hash
	From        common.Address
	To          *common.Address
	Amount      *big.Int
	Fee         *big.Int
	Token       common.Address // zero address == native asset
	BlockHash   common.Hash
	BlockHeight uint64
	ChainID     uint64
}

// EnrichedBlock combines block metadata with its flattened transactions.
type EnrichedBlock struct {
	Block        Block
	Transactions []Transaction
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
