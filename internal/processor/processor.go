// Package processor fetches and enriches Ethereum blocks.
package processor

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/google/uuid"

	"github.com/gouthamphegde/eth-index-client/internal/decode"
	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

var refNamespace = uuid.NewSHA1(uuid.NameSpaceURL, []byte("github.com/gouthamphegde/eth-index-client/evm_client.transactions"))

type blockFetcher interface {
	BlockByNumber(context.Context, uint64) (*types.Block, error)
	BlockReceipts(context.Context, uint64) ([]*types.Receipt, error)
}

// Processor enriches blocks fetched from an Ethereum RPC node.
type Processor struct {
	fetcher blockFetcher
	chainID uint64
	tokens  map[common.Address]struct{}
}

// New creates a Processor for the given chain.
// tokens lists contract addresses whose Transfer logs are flattened into logical
// transaction rows. Native ETH is included only when a successful tx has value > 0.
// An empty list means only native value movements are emitted.
func New(fetcher blockFetcher, chainID uint64, tokens []common.Address) *Processor {
	set := make(map[common.Address]struct{}, len(tokens))
	for _, addr := range tokens {
		set[addr] = struct{}{}
	}
	return &Processor{fetcher: fetcher, chainID: chainID, tokens: set}
}

// Process fetches block n and returns its normalized representation.
func (p *Processor) Process(ctx context.Context, n uint64) (*ethmodel.EnrichedBlock, error) {
	block, err := p.fetcher.BlockByNumber(ctx, n)
	if err != nil {
		return nil, fmt.Errorf("process block %d: fetch block: %w", n, err)
	}
	receipts, err := p.fetcher.BlockReceipts(ctx, n)
	if err != nil {
		return nil, fmt.Errorf("process block %d: fetch receipts: %w", n, err)
	}
	txs := block.Transactions()
	if len(receipts) != len(txs) {
		return nil, fmt.Errorf("process block %d: got %d receipts for %d transactions", n, len(receipts), len(txs))
	}

	blockHash := block.Hash()
	blockHeight := block.NumberU64()
	enriched := &ethmodel.EnrichedBlock{
		Block: ethmodel.Block{
			ChainID:          p.chainID,
			Number:           blockHeight,
			Hash:             blockHash,
			ParentHash:       block.ParentHash(),
			Time:             time.Unix(int64(block.Time()), 0).UTC(),
			State:            ethmodel.BlockStateUnfinalized,
			ProcessingStatus: ethmodel.BlockProcessingPending,
		},
		Transactions: make([]ethmodel.Transaction, 0, len(txs)),
	}
	for i, tx := range txs {
		rows, err := p.flatten(tx, receipts[i], blockHash, blockHeight)
		if err != nil {
			return nil, fmt.Errorf("process block %d transaction %s: %w", n, tx.Hash(), err)
		}
		enriched.Transactions = append(enriched.Transactions, rows...)
	}
	return enriched, nil
}

func (p *Processor) flatten(tx *types.Transaction, receipt *types.Receipt, blockHash common.Hash, blockHeight uint64) ([]ethmodel.Transaction, error) {
	txHash := tx.Hash()
	txFee := fee(tx, receipt)

	transfers := decode.Transfers(receipt)
	rows := make([]ethmodel.Transaction, 0, 1+len(transfers))
	// Native row only for a successful non-zero ETH transfer; fee is copied
	// onto every logical row and must be deduplicated by (chain_id, tx_hash)
	// before summing.
	if receipt.Status == types.ReceiptStatusSuccessful && tx.Value().Sign() > 0 {
		// Prefer the processor's known chain ID: some txs report chainID 0/nil and
		// LatestSignerForChainID panics on a non-nil zero value.
		chainID := tx.ChainId()
		if chainID == nil || chainID.Sign() <= 0 {
			chainID = new(big.Int).SetUint64(p.chainID)
		}
		from, err := types.Sender(types.LatestSignerForChainID(chainID), tx)
		if err != nil {
			return nil, fmt.Errorf("recover sender: %w", err)
		}
		to := tx.To()
		if to == nil && receipt.ContractAddress != (common.Address{}) {
			created := receipt.ContractAddress
			to = &created
		}
		rows = append(rows, ethmodel.Transaction{
			RefID:       refID(p.chainID, txHash, -1, 0),
			TxHash:      txHash,
			From:        from,
			To:          to,
			Amount:      new(big.Int).Set(tx.Value()),
			Fee:         new(big.Int).Set(txFee),
			Token:       common.Address{},
			BlockHash:   blockHash,
			BlockHeight: blockHeight,
			ChainID:     p.chainID,
		})
	}

	ordinals := map[int64]int{}
	for _, transfer := range transfers {
		if _, ok := p.tokens[transfer.Token]; !ok {
			continue
		}
		ord := ordinals[transfer.LogIndex]
		ordinals[transfer.LogIndex]++
		toAddr := transfer.To
		rows = append(rows, ethmodel.Transaction{
			RefID:       refID(p.chainID, txHash, transfer.LogIndex, ord),
			TxHash:      txHash,
			From:        transfer.From,
			To:          &toAddr,
			Amount:      transfer.Amount,
			Fee:         new(big.Int).Set(txFee),
			Token:       transfer.Token,
			BlockHash:   blockHash,
			BlockHeight: blockHeight,
			ChainID:     p.chainID,
		})
	}
	return rows, nil
}

// refID is a deterministic UUIDv5 for one logical transaction row.
// logIndex = -1 marks a native ETH value movement (no originating log).
func refID(chainID uint64, txHash common.Hash, logIndex int64, ordinal int) uuid.UUID {
	name := fmt.Sprintf("%d:%s:%d:%d", chainID, txHash.Hex(), logIndex, ordinal)
	return uuid.NewSHA1(refNamespace, []byte(name))
}

func fee(tx *types.Transaction, receipt *types.Receipt) *big.Int {
	price := receipt.EffectiveGasPrice
	if price == nil {
		price = tx.GasPrice()
	}
	return new(big.Int).Mul(new(big.Int).SetUint64(receipt.GasUsed), price)
}
