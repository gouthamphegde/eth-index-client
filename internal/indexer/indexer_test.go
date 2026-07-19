package indexer

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

type fakeHead uint64

func (h fakeHead) LatestBlockNumber(context.Context) (uint64, error) {
	return uint64(h), nil
}

type recordingProcessor struct {
	blocks []uint64
}

func (p *recordingProcessor) Process(_ context.Context, number uint64) (*ethmodel.EnrichedBlock, error) {
	p.blocks = append(p.blocks, number)
	return &ethmodel.EnrichedBlock{Block: ethmodel.Block{Number: number}}, nil
}

type recordingHandler struct {
	blocks []uint64
}

func (h *recordingHandler) HandleBlock(_ context.Context, block *ethmodel.EnrichedBlock) error {
	h.blocks = append(h.blocks, block.Block.Number)
	return nil
}

type memoryCursor struct {
	last   uint64
	exists bool
}

func (c *memoryCursor) Last(context.Context) (uint64, bool, error) {
	return c.last, c.exists, nil
}

func (c *memoryCursor) Set(_ context.Context, block uint64) error {
	c.last, c.exists = block, true
	return nil
}

func TestTickResumesSequentiallyThroughSafeHead(t *testing.T) {
	processor := &recordingProcessor{}
	handler := &recordingHandler{}
	cursor := &memoryCursor{last: 94, exists: true}
	runner, err := New(fakeHead(100), processor, handler, cursor, Options{
		Interval: time.Second, FinalityDepth: 2, MaxBlocksPerTick: 10,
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
	if cursor.last != 98 {
		t.Errorf("cursor = %d, want 98", cursor.last)
	}
}

func TestTickStartsAtCurrentSafeHeadWithoutCursor(t *testing.T) {
	processor := &recordingProcessor{}
	cursor := &memoryCursor{}
	runner, err := New(fakeHead(100), processor, &recordingHandler{}, cursor, Options{
		Interval: time.Second, FinalityDepth: 5,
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
}

func TestTickLogsBlockProcessingProgress(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	runner, err := New(fakeHead(100), &recordingProcessor{}, &recordingHandler{}, &memoryCursor{last: 96, exists: true}, Options{
		Interval: time.Second, FinalityDepth: 2, MaxBlocksPerTick: 10, Logger: logger,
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
		`"safe_head":98`,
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
