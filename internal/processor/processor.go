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

type blockFetcher interface {
	BlockByNumber(context.Context, uint64) (*types.Block, error)
	BlockReceipts(context.Context, uint64) ([]*types.Receipt, error)
}

// Processor enriches blocks fetched from an Ethereum RPC node.
type Processor struct {
	fetcher blockFetcher
	chainID uint64
}

// New creates a Processor for the given chain.
func New(fetcher blockFetcher, chainID uint64) *Processor {
	return &Processor{fetcher: fetcher, chainID: chainID}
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
			State:            ethmodel.BlockStateFinalized,
			ProcessingStatus: ethmodel.BlockProcessingPending,
		},
		Transactions: make([]ethmodel.Transaction, 0, len(txs)),
	}
	for i, tx := range txs {
		from, err := types.Sender(types.LatestSignerForChainID(tx.ChainId()), tx)
		if err != nil {
			return nil, fmt.Errorf("process block %d transaction %s: recover sender: %w", n, tx.Hash(), err)
		}
		receipt := receipts[i]
		txFee := fee(tx, receipt)
		to := tx.To()
		if to == nil && receipt.ContractAddress != (common.Address{}) {
			created := receipt.ContractAddress
			to = &created
		}
		amount := big.NewInt(0)
		if receipt.Status == types.ReceiptStatusSuccessful && tx.Value().Sign() > 0 {
			amount = new(big.Int).Set(tx.Value())
		}
		enriched.Transactions = append(enriched.Transactions, ethmodel.Transaction{
			RefID:       uuid.New(),
			TxHash:      tx.Hash(),
			From:        from,
			To:          to,
			Amount:      amount,
			Fee:         txFee,
			Token:       common.Address{},
			BlockHash:   blockHash,
			BlockHeight: blockHeight,
			ChainID:     p.chainID,
		})
		for _, transfer := range decode.Transfers(receipt) {
			toAddr := transfer.To
			enriched.Transactions = append(enriched.Transactions, ethmodel.Transaction{
				RefID:       uuid.New(),
				TxHash:      tx.Hash(),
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
	}
	return enriched, nil
}

func fee(tx *types.Transaction, receipt *types.Receipt) *big.Int {
	price := receipt.EffectiveGasPrice
	if price == nil {
		price = tx.GasPrice()
	}
	return new(big.Int).Mul(new(big.Int).SetUint64(receipt.GasUsed), price)
}
