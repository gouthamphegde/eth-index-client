// Package indexer drives sequential tip-following block processing with reorg
// handling.
package indexer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

// ErrDBOutOfSync indicates the DB max indexed block is missing or too far
// behind the chain tip; the indexer starts fresh from safeHead/StartBlock.
var ErrDBOutOfSync = errors.New("indexer: db out of sync")

// ErrDeepReorg indicates a reorg that reaches deeper than FinalityDepth, past
// the point the indexer treats as final. It is not auto-healed.
var ErrDeepReorg = errors.New("indexer: reorg deeper than finality depth")

// ErrChainGap indicates the stored chain is missing a parent block that the
// indexer expected to find (a hole below MAX). Continuity must be repaired
// before indexing can continue.
var ErrChainGap = errors.New("indexer: stored chain has a gap")

const defaultMaxLag uint64 = 100

type chainReader interface {
	LatestBlockNumber(context.Context) (uint64, error)
	HeaderByNumber(context.Context, uint64) (*types.Header, error)
}

type blockProcessor interface {
	Process(context.Context, uint64) (*ethmodel.EnrichedBlock, error)
}

// Handler consumes a fully enriched block and reorg notifications.
type Handler interface {
	HandleBlock(context.Context, *ethmodel.EnrichedBlock) error
	HandleReorg(context.Context, *ethmodel.ReorgEvent) error
}

type progressReader interface {
	LastIndexedBlock(context.Context) (uint64, bool, error)
}

// chainStore reads canonical hashes we have stored and finalizes aged blocks.
type chainStore interface {
	BlockHashAt(context.Context, uint64) (common.Hash, bool, error)
	MarkFinalized(context.Context, uint64) ([]uint64, error)
}

// Recorder receives indexer telemetry. *metrics.Metrics satisfies it; a nil
// Options.Recorder disables recording.
type Recorder interface {
	SetChainHead(n uint64)
	SetIndexedBlock(n uint64)
	ObserveTick(d time.Duration, err error)
	ObserveBlockFetch(d time.Duration)
	ObserveBlockCommitted(number uint64, persist time.Duration, native, token int)
	ObserveReorg(depth uint64)
	ObserveFinalized(height uint64, promoted int)
}

type noopRecorder struct{}

func (noopRecorder) SetIndexedBlock(uint64)                                {}
func (noopRecorder) SetChainHead(uint64)                                   {}
func (noopRecorder) ObserveTick(time.Duration, error)                      {}
func (noopRecorder) ObserveBlockFetch(time.Duration)                       {}
func (noopRecorder) ObserveBlockCommitted(uint64, time.Duration, int, int) {}
func (noopRecorder) ObserveReorg(uint64)                                   {}
func (noopRecorder) ObserveFinalized(uint64, int)                          {}

// Options controls polling, tip-following, and finalization behavior.
type Options struct {
	Interval time.Duration
	// FinalityDepth marks blocks final once the tip is this many blocks ahead,
	// and bounds how far a reorg may rewind. Out-of-sync / empty-DB restarts
	// also jump to tip - FinalityDepth (not the live tip) so the first blocks
	// have a confirmation buffer.
	FinalityDepth uint64
	// Confirmations is how far behind the tip to index in steady state.
	// Zero = live tip.
	Confirmations    uint64
	MaxBlocksPerTick uint64
	// MaxLag is the maximum allowed tip-last gap before starting fresh.
	// Zero defaults to 100.
	MaxLag     uint64
	StartBlock *uint64
	Logger     *slog.Logger
	// Recorder receives metrics; nil disables them.
	Recorder Recorder
}

// Indexer polls the chain, follows the tip, and reconciles reorgs.
type Indexer struct {
	head      chainReader
	processor blockProcessor
	handler   Handler
	progress  progressReader
	state     chainStore
	options   Options
	next      uint64
	// bootstrap is set when initialize starts fresh (empty DB / out of sync).
	// The first block at this height may lack a stored parent; every later
	// block must link to a stored parent.
	bootstrap *uint64
	ready     atomic.Bool
	lastTick  atomic.Int64
}

// New constructs a tip-following block indexer.
func New(head chainReader, processor blockProcessor, handler Handler, progress progressReader, state chainStore, options Options) (*Indexer, error) {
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
	if options.Recorder == nil {
		options.Recorder = noopRecorder{}
	}
	return &Indexer{head: head, processor: processor, handler: handler, progress: progress, state: state, options: options}, nil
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
// ErrDeepReorg is fatal: the process stops so operators can repair the DB.
func (i *Indexer) Run(ctx context.Context) error {
	ticker := time.NewTicker(i.options.Interval)
	defer ticker.Stop()

	for {
		// TODO(#8): distinguish remaining transient vs permanent tick errors;
		// backoff or fatal exit. ErrDeepReorg is already fatal below.
		if err := i.tick(ctx); err != nil && ctx.Err() == nil {
			if errors.Is(err, ErrDeepReorg) || errors.Is(err, ErrChainGap) {
				i.options.Logger.ErrorContext(ctx, "fatal index error; stopping", "error", err)
				return err
			}
			i.options.Logger.ErrorContext(ctx, "index blocks", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// tick runs one poll and records its duration and outcome. A tick cut short
// by shutdown is not recorded as an error.
func (i *Indexer) tick(ctx context.Context) error {
	start := time.Now()
	err := i.poll(ctx)
	if ctx.Err() == nil {
		i.options.Recorder.ObserveTick(time.Since(start), err)
	}
	return err
}

func (i *Indexer) poll(ctx context.Context) error {
	tip, err := i.head.LatestBlockNumber(ctx)
	if err != nil {
		return fmt.Errorf("get latest block: %w", err)
	}
	i.options.Recorder.SetChainHead(tip)
	if tip < i.options.Confirmations {
		// Not enough blocks yet to index behind the confirmation offset.
		// Still a successful poll so /readyz stays green.
		i.lastTick.Store(time.Now().UnixNano())
		return nil
	}
	target := tip - i.options.Confirmations
	if !i.ready.Load() {
		if err := i.initialize(ctx, tip, target); err != nil {
			return err
		}
	}

	if err := i.processRange(ctx, tip, target); err != nil {
		return err
	}
	if err := i.finalize(ctx, tip); err != nil {
		return err
	}
	i.lastTick.Store(time.Now().UnixNano())
	return nil
}

// processRange advances next up to target, handling reorgs in place. A reorg
// rewinds next to the block after the common ancestor and the loop reprocesses
// the canonical chain forward.
func (i *Indexer) processRange(ctx context.Context, tip, target uint64) error {
	var (
		processed    uint64
		batchStarted time.Time
		first        uint64
		logged       bool
	)
	// Bound iterations so a flapping node cannot spin a tick forever: at most
	// MaxBlocksPerTick commits plus one rewind per finality-depth block.
	budget := i.options.MaxBlocksPerTick + i.options.FinalityDepth + 1
	for iter := uint64(0); i.next <= target && processed < i.options.MaxBlocksPerTick && iter < budget; iter++ {
		if !logged {
			first = i.next
			batchStarted = time.Now()
			i.options.Logger.InfoContext(ctx, "processing blocks",
				"from_block", first,
				"target", target,
				"tip", tip,
			)
			logged = true
		}
		fetchStarted := time.Now()
		block, err := i.processor.Process(ctx, i.next)
		if err != nil {
			return err
		}
		i.options.Recorder.ObserveBlockFetch(time.Since(fetchStarted))
		reorged, err := i.reconcile(ctx, block)
		if err != nil {
			return err
		}
		if reorged {
			continue
		}
		persistStarted := time.Now()
		if err := i.handler.HandleBlock(ctx, block); err != nil {
			return fmt.Errorf("handle block %d: %w", i.next, err)
		}
		native, token := countByAsset(block.Transactions)
		i.options.Recorder.ObserveBlockCommitted(block.Block.Number, time.Since(persistStarted), native, token)
		processed++
		i.next++
	}
	if processed > 0 {
		i.options.Logger.InfoContext(ctx, "processed blocks",
			"from_block", first,
			"to_block", i.next-1,
			"count", processed,
			"elapsed_ms", time.Since(batchStarted).Milliseconds(),
		)
	}
	// MaxBlocksPerTick / budget can leave us behind target intentionally for
	// catch-up; surface that so operators notice a stalled recovery.
	if i.next <= target {
		i.options.Logger.WarnContext(ctx, "tick ended behind target; will continue next tick",
			"next_block", i.next,
			"target", target,
			"tip", tip,
			"processed", processed,
			"budget", budget,
		)
	}
	return nil
}

// reconcile checks that block links to the chain we have stored. When the
// stored hash at block.Number-1 differs from block's parent hash, it walks back
// to the common ancestor, emits a reorg, and rewinds next. It returns true when
// a rewind happened (the caller should reprocess from the new next).
func (i *Indexer) reconcile(ctx context.Context, block *ethmodel.EnrichedBlock) (bool, error) {
	n := block.Block.Number
	if n == 0 {
		return false, nil
	}
	stored, exists, err := i.state.BlockHashAt(ctx, n-1)
	if err != nil {
		return false, fmt.Errorf("reorg: read stored hash at %d: %w", n-1, err)
	}
	if !exists {
		// Only the bootstrap height (first block after an empty/out-of-sync
		// start) may lack a stored parent. Anything else is a chain gap.
		if i.bootstrap != nil && n == *i.bootstrap {
			return false, nil
		}
		return false, fmt.Errorf("%w: missing parent block %d for block %d", ErrChainGap, n-1, n)
	}
	if stored == block.Block.ParentHash {
		return false, nil
	}

	ancestor, err := i.findCommonAncestor(ctx, n-1)
	if err != nil {
		return false, err
	}
	ev := &ethmodel.ReorgEvent{
		ChainID:    block.Block.ChainID,
		ForkHeight: ancestor,
		OldMax:     n - 1,
	}
	i.options.Logger.WarnContext(ctx, "reorg detected",
		"at_block", n,
		"fork_height", ancestor,
		"old_max", n-1,
	)
	if err := i.handler.HandleReorg(ctx, ev); err != nil {
		return false, fmt.Errorf("handle reorg above %d: %w", ancestor, err)
	}
	i.options.Recorder.ObserveReorg(n - 1 - ancestor)
	i.options.Recorder.SetIndexedBlock(ancestor)
	i.next = ancestor + 1
	return true, nil
}

// countByAsset splits logical rows into native-asset and token movements.
func countByAsset(txs []ethmodel.Transaction) (native, token int) {
	for _, tx := range txs {
		if tx.Token == (common.Address{}) {
			native++
		} else {
			token++
		}
	}
	return native, token
}

// findCommonAncestor walks back from height comparing the canonical hash at
// each height (from the node) against the hash we stored, returning the highest
// height where they agree. A missing stored row mid-walk is ErrChainGap (not
// treated as an ancestor). ErrDeepReorg is returned if no match is found
// within FinalityDepth blocks.
func (i *Indexer) findCommonAncestor(ctx context.Context, from uint64) (uint64, error) {
	for h := from; ; h-- {
		if from-h > i.options.FinalityDepth {
			return 0, fmt.Errorf("%w: no common ancestor within %d blocks of height %d", ErrDeepReorg, i.options.FinalityDepth, from)
		}
		stored, exists, err := i.state.BlockHashAt(ctx, h)
		if err != nil {
			return 0, fmt.Errorf("reorg: read stored hash at %d: %w", h, err)
		}
		if !exists {
			return 0, fmt.Errorf("%w: missing stored block %d during reorg walk-back from %d", ErrChainGap, h, from)
		}
		hdr, err := i.head.HeaderByNumber(ctx, h)
		if err != nil {
			return 0, fmt.Errorf("reorg: canonical header at %d: %w", h, err)
		}
		if hdr.Hash() == stored {
			return h, nil
		}
		if h == 0 {
			return 0, fmt.Errorf("%w: diverged down to genesis", ErrDeepReorg)
		}
	}
}

// finalize promotes blocks that have aged past FinalityDepth to finalized.
func (i *Indexer) finalize(ctx context.Context, tip uint64) error {
	if tip < i.options.FinalityDepth {
		return nil
	}
	finalizedHeight := tip - i.options.FinalityDepth
	heights, err := i.state.MarkFinalized(ctx, finalizedHeight)
	if err != nil {
		return fmt.Errorf("mark finalized <= %d: %w", finalizedHeight, err)
	}
	i.options.Recorder.ObserveFinalized(finalizedHeight, len(heights))
	if len(heights) > 0 {
		i.options.Logger.InfoContext(ctx, "finalized blocks",
			"finalized_height", finalizedHeight,
			"count", len(heights),
			"from_block", heights[0],
			"to_block", heights[len(heights)-1],
		)
	}
	return nil
}

func (i *Indexer) initialize(ctx context.Context, tip, target uint64) error {
	last, exists, err := i.progress.LastIndexedBlock(ctx)
	if err != nil {
		return fmt.Errorf("load progress: %w", err)
	}
	switch {
	case exists && last <= tip && tip-last <= i.options.MaxLag:
		i.next = last + 1
		i.bootstrap = nil
	default:
		// Intentional: when lag exceeds MaxLag (or DB is empty), abandon catch-up
		// and jump to StartBlock or tip-FinalityDepth (safeHead) — same height a
		// first-time empty DB would use. Confirmations only controls steady-state
		// tip-following. Blocks between last and next are skipped.
		var start uint64
		if i.options.StartBlock != nil {
			start = *i.options.StartBlock
		} else if tip < i.options.FinalityDepth {
			start = target
		} else {
			start = tip - i.options.FinalityDepth
		}
		var lag uint64
		if exists && tip >= last {
			lag = tip - last
		}
		attrs := []any{
			"exists", exists,
			"last_indexed", last,
			"tip", tip,
			"lag", lag,
			"max_lag", i.options.MaxLag,
			"start_block", start,
			"error", ErrDBOutOfSync,
		}
		if exists && last+1 < start {
			attrs = append(attrs, "skipped_from", last+1, "skipped_to", start-1)
		}
		i.options.Logger.WarnContext(ctx, "db out of sync; starting fresh", attrs...)
		i.next = start
		i.bootstrap = &start
	}
	if i.next > 0 {
		i.options.Recorder.SetIndexedBlock(i.next - 1)
	}
	i.options.Logger.InfoContext(ctx, "indexer ready",
		"next_block", i.next,
		"target", target,
		"tip", tip,
	)
	i.ready.Store(true)
	return nil
}
