package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvFile(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://from-env")

	path := filepath.Join(t.TempDir(), ".env")
	contents := []byte(`
# comments and blank lines are ignored
DATABASE_URL=postgres://from-file
ETH_INDEX_RPC_URL_ETHEREUM="https://rpc.example/v3/key"
export ETH_INDEX_EXTRA='hello world'
`)
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	if err := LoadEnvFile(path); err != nil {
		t.Fatalf("LoadEnvFile: %v", err)
	}

	if got := os.Getenv("DATABASE_URL"); got != "postgres://from-env" {
		t.Errorf("DATABASE_URL = %q, want existing env to win", got)
	}
	if got := os.Getenv("ETH_INDEX_RPC_URL_ETHEREUM"); got != "https://rpc.example/v3/key" {
		t.Errorf("ETH_INDEX_RPC_URL_ETHEREUM = %q", got)
	}
	if got := os.Getenv("ETH_INDEX_EXTRA"); got != "hello world" {
		t.Errorf("ETH_INDEX_EXTRA = %q", got)
	}
}

func TestLoadEnvFileIfExistsIgnoresMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")

	if err := LoadEnvFileIfExists(path); err != nil {
		t.Fatalf("LoadEnvFileIfExists missing file err = %v, want nil", err)
	}
}

func TestLoadStartupEnvUsesExplicitEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "indexer.env")
	if err := os.WriteFile(path, []byte("ETH_INDEX_FROM_FILE=yes\n"), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	t.Setenv(EnvFileEnv, path)

	if err := LoadStartupEnv(); err != nil {
		t.Fatalf("LoadStartupEnv: %v", err)
	}
	if got := os.Getenv("ETH_INDEX_FROM_FILE"); got != "yes" {
		t.Errorf("ETH_INDEX_FROM_FILE = %q, want yes", got)
	}
}

func TestLoadEnvFileRejectsInvalidLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("NOT_A_PAIR\n"), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	if err := LoadEnvFile(path); err == nil {
		t.Fatal("LoadEnvFile invalid line err = nil, want error")
	}
}

func TestLoadEnvFileMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")

	if err := LoadEnvFile(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadEnvFile missing file err = %v, want os.ErrNotExist", err)
	}
}
