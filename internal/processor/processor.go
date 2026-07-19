// Package processor fetches and enriches Ethereum blocks.
package processor

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	"github.com/gouthamphegde/eth-index-client/internal/decode"
	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

type blockFetcher interface {
	BlockByNumber(context.Context, uint64) (*types.Block, error)
	BlockReceipts(context.Context, uint64) ([]*types.Receipt, error)
}

type blockTracer interface {
	TraceBlock(context.Context, uint64) ([]json.RawMessage, error)
}

// ProcessorOptions controls optional block enrichment.
type ProcessorOptions struct {
	TraceEnabled bool
}

// Processor enriches blocks fetched from an Ethereum RPC node.
type Processor struct {
	fetcher blockFetcher
	tracer  blockTracer
	options ProcessorOptions
}

// New creates a Processor. A trace-enabled processor requires fetcher to implement blockTracer.
func New(fetcher blockFetcher, options ProcessorOptions) (*Processor, error) {
	p := &Processor{fetcher: fetcher, options: options}
	if options.TraceEnabled {
		tracer, ok := fetcher.(blockTracer)
		if !ok {
			return nil, fmt.Errorf("processor: tracing enabled but fetcher does not support traces")
		}
		p.tracer = tracer
	}
	return p, nil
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

	var traces []json.RawMessage
	if p.options.TraceEnabled {
		traces, err = p.tracer.TraceBlock(ctx, n)
		if err != nil {
			return nil, fmt.Errorf("process block %d: fetch traces: %w", n, err)
		}
		if len(traces) != len(txs) {
			return nil, fmt.Errorf("process block %d: got %d traces for %d transactions", n, len(traces), len(txs))
		}
	}

	enriched := &ethmodel.EnrichedBlock{
		Number:       block.NumberU64(),
		Hash:         block.Hash(),
		ParentHash:   block.ParentHash(),
		Timestamp:    time.Unix(int64(block.Time()), 0).UTC(),
		Transactions: make([]ethmodel.Transaction, 0, len(txs)),
	}
	for i, tx := range txs {
		from, err := types.Sender(types.LatestSignerForChainID(tx.ChainId()), tx)
		if err != nil {
			return nil, fmt.Errorf("process block %d transaction %s: recover sender: %w", n, tx.Hash(), err)
		}
		receipt := receipts[i]
		transaction := ethmodel.Transaction{
			Hash: tx.Hash(), From: from, To: tx.To(), Value: tx.Value(),
			Input: append([]byte(nil), tx.Data()...), Status: receipt.Status,
			GasUsed: receipt.GasUsed, Logs: logs(receipt.Logs),
		}
		if p.options.TraceEnabled {
			transaction.Calls, err = decode.Calls(traces[i])
			if err != nil {
				return nil, fmt.Errorf("process block %d transaction %s: %w", n, tx.Hash(), err)
			}
		}
		enriched.Transactions = append(enriched.Transactions, transaction)
		enriched.Transfers = append(enriched.Transfers, decode.Transfers(tx, receipt, from)...)
	}
	return enriched, nil
}

func logs(source []*types.Log) []ethmodel.Log {
	result := make([]ethmodel.Log, 0, len(source))
	for _, log := range source {
		result = append(result, ethmodel.Log{
			Address: log.Address,
			Topics:  append([]common.Hash(nil), log.Topics...),
			Data:    append([]byte(nil), log.Data...),
			Index:   log.Index,
		})
	}
	return result
}
