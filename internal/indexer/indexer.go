// Package indexer drives sequential finalized-block processing.
package indexer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

// ErrDBOutOfSync indicates the DB max indexed block is missing or too far
// behind the chain tip; the indexer starts fresh from safeHead/StartBlock.
var ErrDBOutOfSync = errors.New("indexer: db out of sync")

const defaultMaxLag uint64 = 100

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

type progressReader interface {
	LastIndexedBlock(context.Context) (uint64, bool, error)
}

// Options controls polling and catch-up behavior.
type Options struct {
	Interval         time.Duration
	FinalityDepth    uint64
	MaxBlocksPerTick uint64
	// MaxLag is the maximum allowed tip-last gap before starting fresh.
	// Zero defaults to 100.
	MaxLag     uint64
	StartBlock *uint64
	Logger     *slog.Logger
}

// Indexer polls the chain and processes safe blocks in order.
type Indexer struct {
	head      headReader
	processor blockProcessor
	handler   Handler
	progress  progressReader
	options   Options
	next      uint64
	ready     atomic.Bool
	lastTick  atomic.Int64
}

// New constructs a sequential block indexer.
func New(head headReader, processor blockProcessor, handler Handler, progress progressReader, options Options) (*Indexer, error) {
	if options.Interval <= 0 {
		return nil, fmt.Errorf("indexer: poll interval must be positive")
	}
	if options.MaxBlocksPerTick == 0 {
		options.MaxBlocksPerTick = 25
	}
	if options.MaxLag == 0 {
		options.MaxLag = defaultMaxLag
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Indexer{head: head, processor: processor, handler: handler, progress: progress, options: options}, nil
}

// Ready reports whether initialize has completed.
func (i *Indexer) Ready() bool {
	return i.ready.Load()
}

// LastTick returns the wall time of the last successful tick, or zero if none.
func (i *Indexer) LastTick() time.Time {
	ns := i.lastTick.Load()
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns)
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
		// Still counts as a successful poll so /readyz stays green on shallow chains.
		i.lastTick.Store(time.Now().UnixNano())
		return nil
	}
	safeHead := tip - i.options.FinalityDepth
	if !i.ready.Load() {
		if err := i.initialize(ctx, tip, safeHead); err != nil {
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
		processed++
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
	i.lastTick.Store(time.Now().UnixNano())
	return nil
}

func (i *Indexer) initialize(ctx context.Context, tip, safeHead uint64) error {
	last, exists, err := i.progress.LastIndexedBlock(ctx)
	if err != nil {
		return fmt.Errorf("load progress: %w", err)
	}
	switch {
	case exists && last <= tip && tip-last <= i.options.MaxLag:
		i.next = last + 1
	default:
		// Intentional: when lag exceeds MaxLag (or DB is empty), abandon catch-up
		// and jump to safeHead/StartBlock. Blocks between last and next are skipped.
		i.options.Logger.WarnContext(ctx, "db out of sync; starting fresh",
			"exists", exists,
			"last_indexed", last,
			"tip", tip,
			"max_lag", i.options.MaxLag,
			"error", ErrDBOutOfSync,
		)
		if i.options.StartBlock != nil {
			i.next = *i.options.StartBlock
		} else {
			i.next = safeHead
		}
	}
	i.options.Logger.InfoContext(ctx, "indexer ready",
		"next_block", i.next,
		"safe_head", safeHead,
	)
	i.ready.Store(true)
	return nil
}
