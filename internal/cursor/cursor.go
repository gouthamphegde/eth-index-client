// Package cursor persists block processing progress.
package cursor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Cursor stores the last successfully handled block number.
type Cursor interface {
	Last(context.Context) (uint64, bool, error)
	Set(context.Context, uint64) error
}

// File persists a cursor as JSON on the local filesystem.
type File struct {
	path string
}

// NewFile creates a file-backed cursor.
func NewFile(path string) *File {
	return &File{path: path}
}

type state struct {
	Last uint64 `json:"last"`
}

// Last returns the saved block number and whether a cursor exists.
func (f *File) Last(ctx context.Context) (uint64, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	data, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("read cursor %s: %w", f.path, err)
	}
	var saved state
	if err := json.Unmarshal(data, &saved); err != nil {
		return 0, false, fmt.Errorf("decode cursor %s: %w", f.path, err)
	}
	return saved.Last, true, nil
}

// Set atomically saves the last successfully handled block.
func (f *File) Set(ctx context.Context, block uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(state{Last: block})
	if err != nil {
		return fmt.Errorf("encode cursor: %w", err)
	}
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create cursor directory %s: %w", dir, err)
	}
	temp, err := os.CreateTemp(dir, ".cursor-*")
	if err != nil {
		return fmt.Errorf("create temporary cursor: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("set cursor permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write cursor: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync cursor: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close cursor: %w", err)
	}
	if err := os.Rename(tempPath, f.path); err != nil {
		return fmt.Errorf("replace cursor %s: %w", f.path, err)
	}
	return nil
}
