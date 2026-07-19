package cursor

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "cursor.json")
	cursor := NewFile(path)
	ctx := context.Background()

	if _, exists, err := cursor.Last(ctx); err != nil || exists {
		t.Fatalf("Last before Set = exists %t, err %v; want false, nil", exists, err)
	}
	if err := cursor.Set(ctx, 12345); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, exists, err := cursor.Last(ctx)
	if err != nil {
		t.Fatalf("Last: %v", err)
	}
	if !exists || got != 12345 {
		t.Errorf("Last = %d, %t; want 12345, true", got, exists)
	}
}
