// Package indexer drives sequential finalized-block processing.
package indexer

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"time"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

type headReader interface {
	LatestBlockNumber(context.Context) (uint64, error)
}

type blockProcessor interface {
	Process(context.Context, uint64) (*ethmodel.EnrichedBlock, error)
}

// Handler consumes a fully enriched block.
type Handler interface {
	HandleBlock(context.Context, *ethmodel.EnrichedBlock) error
}

type blockCursor interface {
	Last(context.Context) (uint64, bool, error)
	Set(context.Context, uint64) error
}

// Options controls polling and catch-up behavior.
type Options struct {
	Interval         time.Duration
	FinalityDepth    uint64
	MaxBlocksPerTick uint64
	StartBlock       *uint64
	Logger           *slog.Logger
}

// Indexer polls the chain and processes safe blocks in order.
type Indexer struct {
	head      headReader
	processor blockProcessor
	handler   Handler
	cursor    blockCursor
	options   Options
	next      uint64
	ready     bool
}

// New constructs a sequential block indexer.
func New(head headReader, processor blockProcessor, handler Handler, cursor blockCursor, options Options) (*Indexer, error) {
	if options.Interval <= 0 {
		return nil, fmt.Errorf("indexer: poll interval must be positive")
	}
	if options.MaxBlocksPerTick == 0 {
		options.MaxBlocksPerTick = 25
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Indexer{head: head, processor: processor, handler: handler, cursor: cursor, options: options}, nil
}

// Run polls immediately and then at the configured interval until cancellation.
func (i *Indexer) Run(ctx context.Context) error {
	ticker := time.NewTicker(i.options.Interval)
	defer ticker.Stop()

	for {
		// TODO(#8): distinguish transient vs permanent tick errors; backoff or fatal exit.
		if err := i.tick(ctx); err != nil && ctx.Err() == nil {
			i.options.Logger.ErrorContext(ctx, "index blocks", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (i *Indexer) tick(ctx context.Context) error {
	tip, err := i.head.LatestBlockNumber(ctx)
	if err != nil {
		return fmt.Errorf("get latest block: %w", err)
	}
	if tip < i.options.FinalityDepth {
		return nil
	}
	safeHead := tip - i.options.FinalityDepth
	if !i.ready {
		if err := i.initialize(ctx, safeHead); err != nil {
			return err
		}
	}

	var processed uint64
	var batchStarted time.Time
	var first uint64
	for i.next <= safeHead && processed < i.options.MaxBlocksPerTick {
		if processed == 0 {
			first = i.next
			batchStarted = time.Now()
			i.options.Logger.InfoContext(ctx, "processing blocks",
				"from_block", first,
				"safe_head", safeHead,
				"tip", tip,
			)
		}
		block, err := i.processor.Process(ctx, i.next)
		if err != nil {
			return err
		}
		if err := i.handler.HandleBlock(ctx, block); err != nil {
			return fmt.Errorf("handle block %d: %w", i.next, err)
		}
		if err := i.cursor.Set(ctx, i.next); err != nil {
			return fmt.Errorf("save cursor at block %d: %w", i.next, err)
		}
		processed++
		if i.next == math.MaxUint64 {
			return nil
		}
		i.next++
	}
	if processed > 0 {
		i.options.Logger.InfoContext(ctx, "processed blocks",
			"from_block", first,
			"to_block", first+processed-1,
			"count", processed,
			"elapsed_ms", time.Since(batchStarted).Milliseconds(),
		)
	}
	return nil
}

func (i *Indexer) initialize(ctx context.Context, safeHead uint64) error {
	last, exists, err := i.cursor.Last(ctx)
	if err != nil {
		return fmt.Errorf("load cursor: %w", err)
	}
	switch {
	case exists && last == math.MaxUint64:
		i.next = math.MaxUint64
	case exists:
		i.next = last + 1
	case i.options.StartBlock != nil:
		i.next = *i.options.StartBlock
	default:
		i.next = safeHead
	}
	i.options.Logger.InfoContext(ctx, "indexer ready",
		"next_block", i.next,
		"safe_head", safeHead,
	)
	i.ready = true
	return nil
}
