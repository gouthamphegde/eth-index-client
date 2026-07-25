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

const (
	// BlockStateUnfinalized marks a block that has been indexed at/near the
	// tip and is still reorg-eligible (above the finality line).
	BlockStateUnfinalized = "unfinalized"
	// BlockStateFinalized marks a block older than FinalityDepth confirmations;
	// it is treated as irreversible.
	BlockStateFinalized      = "finalized"
	BlockProcessingPending   = "pending"
	BlockProcessingProcessed = "processed"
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

// Transaction is one logical value movement (native or token) within a block.
// Fee is the full on-chain transaction fee copied onto every row derived from
// the same tx_hash; sum fees only after deduplicating by (chain_id, tx_hash).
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

// EnrichedBlock combines block metadata with its logical transaction rows.
type EnrichedBlock struct {
	Block        Block
	Transactions []Transaction
}

// ReorgEvent describes a chain reorganization: the canonical chain diverged
// from what was indexed above ForkHeight (the common ancestor). It carries a
// snapshot of the orphaned blocks and transactions captured before they were
// deleted, so a downstream notifier can diff them against the replayed
// canonical chain (moved / dropped / newly-included / effect-changed).
type ReorgEvent struct {
	ChainID    uint64
	ForkHeight uint64 // common ancestor; everything above it was orphaned
	OldMax     uint64 // highest orphaned height before the rewind
	// OrphanedBlocks and OrphanedTransactions are the "before" snapshot of the
	// heights (ForkHeight, OldMax], read before deletion.
	OrphanedBlocks       []Block
	OrphanedTransactions []Transaction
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
