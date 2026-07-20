package indexer

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

// fakeChain serves a fixed tip and canonical headers by height. Each header
// carries a seed in Extra; header.Hash() over that seed is deterministic, so a
// test can store hashFor(seed) to represent "the canonical block at this
// height" and match it in the reorg walk-back.
type fakeChain struct {
	tip   uint64
	seeds map[uint64]common.Hash
}

func (c fakeChain) LatestBlockNumber(context.Context) (uint64, error) {
	return c.tip, nil
}

func (c fakeChain) HeaderByNumber(_ context.Context, n uint64) (*types.Header, error) {
	s, ok := c.seeds[n]
	if !ok {
		return nil, errors.New("no header")
	}
	return &types.Header{Extra: s.Bytes()}, nil
}

func newChain(tip uint64, seeds map[uint64]common.Hash) fakeChain {
	return fakeChain{tip: tip, seeds: seeds}
}

// hashFor is the hash header.Hash() produces for a header seeded with seed. It
// is what a test stores (and reports as a block's parent) to align with the
// canonical header fakeChain returns for the same seed.
func hashFor(seed common.Hash) common.Hash {
	return (&types.Header{Extra: seed.Bytes()}).Hash()
}

type parentedProcessor struct {
	blocks  []uint64
	parents map[uint64]common.Hash // parent hash reported for each height
	hashes  map[uint64]common.Hash // own hash reported for each height
}

func (p *parentedProcessor) Process(_ context.Context, number uint64) (*ethmodel.EnrichedBlock, error) {
	p.blocks = append(p.blocks, number)
	return &ethmodel.EnrichedBlock{Block: ethmodel.Block{
		Number:     number,
		Hash:       p.hashes[number],
		ParentHash: p.parents[number],
	}}, nil
}

type recordingProcessor struct {
	blocks []uint64
}

func (p *recordingProcessor) Process(_ context.Context, number uint64) (*ethmodel.EnrichedBlock, error) {
	p.blocks = append(p.blocks, number)
	return &ethmodel.EnrichedBlock{Block: ethmodel.Block{Number: number}}, nil
}

type recordingHandler struct {
	blocks  []uint64
	reorgs  []*ethmodel.ReorgEvent
	deleted func(forkHeight uint64)
}

func (h *recordingHandler) HandleBlock(_ context.Context, block *ethmodel.EnrichedBlock) error {
	h.blocks = append(h.blocks, block.Block.Number)
	return nil
}

func (h *recordingHandler) HandleReorg(_ context.Context, ev *ethmodel.ReorgEvent) error {
	h.reorgs = append(h.reorgs, ev)
	if h.deleted != nil {
		h.deleted(ev.ForkHeight)
	}
	return nil
}

type memoryProgress struct {
	last   uint64
	exists bool
}

func (p *memoryProgress) LastIndexedBlock(context.Context) (uint64, bool, error) {
	return p.last, p.exists, nil
}

// memoryState is an in-memory chainStore: it holds stored hashes by height and
// records MarkFinalized calls.
type memoryState struct {
	hashes    map[uint64]common.Hash
	finalized []uint64
}

func newMemoryState() *memoryState {
	return &memoryState{hashes: map[uint64]common.Hash{}}
}

func (s *memoryState) BlockHashAt(_ context.Context, height uint64) (common.Hash, bool, error) {
	h, ok := s.hashes[height]
	return h, ok, nil
}

func (s *memoryState) MarkFinalized(_ context.Context, finalizedHeight uint64) ([]uint64, error) {
	s.finalized = append(s.finalized, finalizedHeight)
	return nil, nil
}

func TestTickResumesSequentiallyThroughTip(t *testing.T) {
	processor := &recordingProcessor{}
	handler := &recordingHandler{}
	progress := &memoryProgress{last: 94, exists: true}
	runner, err := New(fakeChain{tip: 100}, processor, handler, progress, newMemoryState(), Options{
		Interval: time.Second, FinalityDepth: 2, Confirmations: 2, MaxBlocksPerTick: 10, MaxLag: 100,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if err := runner.tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	want := []uint64{95, 96, 97, 98}
	if !equalBlocks(processor.blocks, want) {
		t.Errorf("processed = %v, want %v", processor.blocks, want)
	}
	if !equalBlocks(handler.blocks, want) {
		t.Errorf("handled = %v, want %v", handler.blocks, want)
	}
	if !runner.Ready() {
		t.Error("Ready = false, want true")
	}
	if runner.LastTick().IsZero() {
		t.Error("LastTick is zero after successful tick")
	}
}

func TestTickFollowsLiveTipWithZeroConfirmations(t *testing.T) {
	processor := &recordingProcessor{}
	handler := &recordingHandler{}
	progress := &memoryProgress{last: 97, exists: true}
	runner, err := New(fakeChain{tip: 100}, processor, handler, progress, newMemoryState(), Options{
		Interval: time.Second, FinalityDepth: 64, Confirmations: 0, MaxBlocksPerTick: 10, MaxLag: 100,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := runner.tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	// Confirmations=0 => index all the way to the tip (100).
	want := []uint64{98, 99, 100}
	if !equalBlocks(handler.blocks, want) {
		t.Errorf("handled = %v, want %v", handler.blocks, want)
	}
}

func TestTickStartsAtTargetWithoutProgress(t *testing.T) {
	processor := &recordingProcessor{}
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	runner, err := New(fakeChain{tip: 100}, processor, &recordingHandler{}, &memoryProgress{}, newMemoryState(), Options{
		Interval: time.Second, FinalityDepth: 5, Confirmations: 5, Logger: logger,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if err := runner.tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	if !equalBlocks(processor.blocks, []uint64{95}) {
		t.Errorf("processed = %v, want [95]", processor.blocks)
	}
	for _, want := range []string{
		`"msg":"db out of sync; starting fresh"`,
		`"exists":false`,
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs = %q, want substring %q", logs.String(), want)
		}
	}
}

func TestTickStartsFreshWhenDBOutOfSync(t *testing.T) {
	// Intentional data-skip: lag > MaxLag jumps to target, not last+1.
	processor := &recordingProcessor{}
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	// tip=200, last=50 => lag 150 > MaxLag 100
	runner, err := New(fakeChain{tip: 200}, processor, &recordingHandler{}, &memoryProgress{last: 50, exists: true}, newMemoryState(), Options{
		Interval: time.Second, FinalityDepth: 5, Confirmations: 5, MaxLag: 100, Logger: logger,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if err := runner.tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	// target = 200 - 5 = 195 (blocks 51-194 are intentionally skipped)
	if !equalBlocks(processor.blocks, []uint64{195}) {
		t.Errorf("processed = %v, want [195]", processor.blocks)
	}
	for _, want := range []string{
		`"msg":"db out of sync; starting fresh"`,
		`"last_indexed":50`,
		`"tip":200`,
		`"max_lag":100`,
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs = %q, want substring %q", logs.String(), want)
		}
	}
}

func TestTickLogsBlockProcessingProgress(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	runner, err := New(fakeChain{tip: 100}, &recordingProcessor{}, &recordingHandler{}, &memoryProgress{last: 96, exists: true}, newMemoryState(), Options{
		Interval: time.Second, FinalityDepth: 2, Confirmations: 2, MaxBlocksPerTick: 10, MaxLag: 100, Logger: logger,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if err := runner.tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	for _, want := range []string{
		`"msg":"indexer ready"`,
		`"next_block":97`,
		`"target":98`,
		`"msg":"processing blocks"`,
		`"from_block":97`,
		`"tip":100`,
		`"msg":"processed blocks"`,
		`"to_block":98`,
		`"count":2`,
		`"elapsed_ms":`,
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs = %q, want substring %q", logs.String(), want)
		}
	}
}

func TestTickFinalizesAgedBlocks(t *testing.T) {
	state := newMemoryState()
	runner, err := New(fakeChain{tip: 100}, &recordingProcessor{}, &recordingHandler{}, &memoryProgress{last: 99, exists: true}, state, Options{
		Interval: time.Second, FinalityDepth: 10, Confirmations: 0, MaxBlocksPerTick: 10, MaxLag: 100,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := runner.tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	// finalizedHeight = tip - FinalityDepth = 90
	if len(state.finalized) != 1 || state.finalized[0] != 90 {
		t.Errorf("finalized calls = %v, want [90]", state.finalized)
	}
}

func TestTickReorgRewindsToCommonAncestor(t *testing.T) {
	// Stored chain: 97,98,99,100 with seed hashes. Canonical chain agrees at 98
	// but diverges at 99+. Processing 101 (parent != stored 100) triggers a
	// reorg back to ancestor 98.
	seed := func(n uint64, tag byte) common.Hash {
		var h common.Hash
		h[0], h[1] = byte(n), tag
		return h
	}
	// Canonical (node) hashes for the walk-back: agree with stored at 98 only.
	canonical := map[uint64]common.Hash{
		98:  seed(98, 'a'),  // matches stored
		99:  seed(99, 'z'),  // differs from stored
		100: seed(100, 'z'), // differs from stored
	}
	chain := newChain(101, canonical)

	state := newMemoryState()
	state.hashes[97] = hashFor(seed(97, 'a'))
	state.hashes[98] = hashFor(seed(98, 'a'))
	state.hashes[99] = hashFor(seed(99, 'a'))   // stale
	state.hashes[100] = hashFor(seed(100, 'a')) // stale

	// Processor: block 101's parent is the NEW canonical 100 (tag z), which does
	// not match the stored 100 (tag a) -> reorg. After rewind, replayed blocks
	// 99,100,101 report the canonical parents that link forward.
	proc := &parentedProcessor{
		parents: map[uint64]common.Hash{
			99:  hashFor(seed(98, 'a')),  // links to ancestor 98 (unchanged)
			100: hashFor(seed(99, 'z')),  // links to new 99
			101: hashFor(seed(100, 'z')), // links to new 100 -> mismatch vs stored 100
		},
		hashes: map[uint64]common.Hash{
			99:  hashFor(seed(99, 'z')),
			100: hashFor(seed(100, 'z')),
			101: hashFor(seed(101, 'z')),
		},
	}

	handler := &recordingHandler{}
	// Simulate the store side of HandleReorg: drop stale stored hashes above fork
	// and let replay repopulate them.
	handler.deleted = func(fork uint64) {
		for h := range state.hashes {
			if h > fork {
				delete(state.hashes, h)
			}
		}
	}

	runner, err := New(chain, proc, handler, &memoryProgress{last: 100, exists: true}, state, Options{
		Interval: time.Second, FinalityDepth: 64, Confirmations: 0, MaxBlocksPerTick: 50, MaxLag: 100,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if err := runner.tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}

	if len(handler.reorgs) != 1 {
		t.Fatalf("reorgs = %d, want 1", len(handler.reorgs))
	}
	ev := handler.reorgs[0]
	if ev.ForkHeight != 98 {
		t.Errorf("ForkHeight = %d, want 98", ev.ForkHeight)
	}
	if ev.OldMax != 100 {
		t.Errorf("OldMax = %d, want 100", ev.OldMax)
	}
	// Replay must reprocess the canonical suffix 99,100,101.
	want := []uint64{99, 100, 101}
	if !equalBlocks(handler.blocks, want) {
		t.Errorf("handled after reorg = %v, want %v", handler.blocks, want)
	}
}

func TestTickReorgDeeperThanFinalityErrors(t *testing.T) {
	seed := func(n uint64, tag byte) common.Hash {
		var h common.Hash
		h[0], h[1] = byte(n), tag
		return h
	}
	// Canonical never agrees with stored within FinalityDepth => deep reorg.
	canonical := map[uint64]common.Hash{
		98:  seed(98, 'z'),
		99:  seed(99, 'z'),
		100: seed(100, 'z'),
	}
	chain := newChain(101, canonical)

	state := newMemoryState()
	state.hashes[98] = hashFor(seed(98, 'a'))
	state.hashes[99] = hashFor(seed(99, 'a'))
	state.hashes[100] = hashFor(seed(100, 'a'))

	proc := &parentedProcessor{
		parents: map[uint64]common.Hash{
			101: hashFor(seed(100, 'z')), // mismatch vs stored 100
		},
		hashes: map[uint64]common.Hash{101: hashFor(seed(101, 'z'))},
	}

	runner, err := New(chain, proc, &recordingHandler{}, &memoryProgress{last: 100, exists: true}, state, Options{
		Interval: time.Second, FinalityDepth: 2, Confirmations: 0, MaxBlocksPerTick: 50, MaxLag: 100,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	err = runner.tick(context.Background())
	if !errors.Is(err, ErrDeepReorg) {
		t.Fatalf("tick err = %v, want ErrDeepReorg", err)
	}
}

func equalBlocks(got, want []uint64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
