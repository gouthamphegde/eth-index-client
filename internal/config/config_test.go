package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLoadDefaultsOnly(t *testing.T) {
	t.Setenv(ConfigFileEnv, "")
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(DatabaseURLEnv, "postgres://example")
	t.Setenv(HTTPAddrEnv, "")

	// Ensure we don't accidentally pick up a local config.yml from the package dir.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ActiveChain != "ethereum" {
		t.Errorf("ActiveChain = %q, want ethereum", cfg.ActiveChain)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.DatabaseURL != "postgres://example" {
		t.Errorf("DatabaseURL = %q, want postgres://example", cfg.DatabaseURL)
	}

	chain, err := cfg.Chain("ethereum")
	if err != nil {
		t.Fatalf("Chain: %v", err)
	}
	if chain.ChainID != 1 {
		t.Errorf("ChainID = %d, want 1", chain.ChainID)
	}
	if chain.RPCURL != "https://rpc.example/eth" {
		t.Errorf("RPCURL = %q, want https://rpc.example/eth", chain.RPCURL)
	}
	if chain.BlockTime != 12*time.Second {
		t.Errorf("BlockTime = %s, want 12s", chain.BlockTime)
	}
	if chain.FinalityDepth != 64 {
		t.Errorf("FinalityDepth = %d, want 64", chain.FinalityDepth)
	}
	if chain.Confirmations != 0 {
		t.Errorf("Confirmations = %d, want 0", chain.Confirmations)
	}
	if chain.MaxLag != 100 {
		t.Errorf("MaxLag = %d, want 100", chain.MaxLag)
	}
	if chain.MaxBlocksPerTick != 25 {
		t.Errorf("MaxBlocksPerTick = %d, want 25", chain.MaxBlocksPerTick)
	}
	if chain.TraceEnabled {
		t.Error("TraceEnabled = true, want false")
	}
	if chain.StartBlock != nil {
		t.Errorf("StartBlock = %v, want nil", chain.StartBlock)
	}
}

func TestLoadPartialOverride(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(DatabaseURLEnv, "postgres://example")

	path := writeConfig(t, `
active_chain: ethereum
chains:
  ethereum:
    confirmations: 3
    finality_depth: 32
    start_block: 21000000
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	chain, err := cfg.Chain("ethereum")
	if err != nil {
		t.Fatalf("Chain: %v", err)
	}
	if chain.Confirmations != 3 {
		t.Errorf("Confirmations = %d, want 3", chain.Confirmations)
	}
	if chain.FinalityDepth != 32 {
		t.Errorf("FinalityDepth = %d, want 32", chain.FinalityDepth)
	}
	if chain.StartBlock == nil || *chain.StartBlock != 21000000 {
		t.Errorf("StartBlock = %v, want 21000000", chain.StartBlock)
	}
	// Unset fields fall through to defaults.
	if chain.BlockTime != 12*time.Second {
		t.Errorf("BlockTime = %s, want default 12s", chain.BlockTime)
	}
	if chain.MaxLag != 100 {
		t.Errorf("MaxLag = %d, want default 100", chain.MaxLag)
	}
	if chain.RPCURL != "https://rpc.example/eth" {
		t.Errorf("RPCURL = %q, want interpolated default", chain.RPCURL)
	}
}

func TestLoadAddsExtraChain(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(DatabaseURLEnv, "postgres://example")

	path := writeConfig(t, `
active_chain: sepolia
chains:
  sepolia:
    chain_id: 11155111
    rpc_url: "https://sepolia.example"
    block_time: 12s
    finality_depth: 32
    confirmations: 0
    max_lag: 50
    max_blocks_per_tick: 10
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ActiveChain != "sepolia" {
		t.Errorf("ActiveChain = %q, want sepolia", cfg.ActiveChain)
	}
	names := cfg.ChainNames()
	if !slices.Contains(names, "ethereum") || !slices.Contains(names, "sepolia") {
		t.Errorf("ChainNames = %v, want ethereum and sepolia", names)
	}
	sep, err := cfg.Chain("sepolia")
	if err != nil {
		t.Fatalf("Chain sepolia: %v", err)
	}
	if sep.ChainID != 11155111 {
		t.Errorf("sepolia ChainID = %d, want 11155111", sep.ChainID)
	}
	if sep.RPCURL != "https://sepolia.example" {
		t.Errorf("sepolia RPCURL = %q", sep.RPCURL)
	}
}

func TestLoadUnknownActiveChain(t *testing.T) {
	path := writeConfig(t, `
active_chain: doesnotexist
`)
	_, err := Load(path)
	if !errors.Is(err, ErrUnknownChain) {
		t.Fatalf("Load err = %v, want ErrUnknownChain", err)
	}
}

func TestLoadMalformedYAML(t *testing.T) {
	path := writeConfig(t, "active_chain: [unterminated")
	if _, err := Load(path); err == nil {
		t.Fatal("Load malformed YAML err = nil, want error")
	}
}

func TestLoadUnknownKey(t *testing.T) {
	path := writeConfig(t, `
active_chain: ethereum
not_a_real_field: true
`)
	if _, err := Load(path); err == nil {
		t.Fatal("Load unknown key err = nil, want error")
	}
}

func TestLoadRejectsZeroFinalityDepth(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(DatabaseURLEnv, "postgres://example")

	path := writeConfig(t, `
chains:
  ethereum:
    finality_depth: 0
`)
	if _, err := Load(path); err == nil {
		t.Fatal("Load finality_depth=0 err = nil, want error")
	}
}

func TestLoadRejectsZeroMaxLag(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(DatabaseURLEnv, "postgres://example")

	path := writeConfig(t, `
chains:
  ethereum:
    max_lag: 0
`)
	if _, err := Load(path); err == nil {
		t.Fatal("Load max_lag=0 err = nil, want error")
	}
}

func TestRequireRPCURLReportsPlaceholder(t *testing.T) {
	// Force empty resolution even if the ambient process env has a URL set.
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "")
	t.Setenv(DatabaseURLEnv, "postgres://example")

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	chain, err := cfg.Chain("ethereum")
	if err != nil {
		t.Fatalf("Chain: %v", err)
	}
	err = chain.RequireRPCURL()
	if err == nil {
		t.Fatal("RequireRPCURL = nil, want error")
	}
	if !strings.Contains(err.Error(), "${ETH_INDEX_RPC_URL_ETHEREUM}") {
		t.Errorf("RequireRPCURL error = %q, want placeholder text", err)
	}
}

func TestRequireDatabaseURL(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(DatabaseURLEnv, "")

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := cfg.RequireDatabaseURL(); err == nil {
		t.Fatal("RequireDatabaseURL = nil, want error")
	}
}

func TestLoadFromConfigFileEnv(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(DatabaseURLEnv, "postgres://example")

	path := writeConfig(t, `
http_addr: ":9090"
`)
	t.Setenv(ConfigFileEnv, path)

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != ":9090" {
		t.Errorf("HTTPAddr = %q, want :9090", cfg.HTTPAddr)
	}
}

func TestChainNamesSorted(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(DatabaseURLEnv, "postgres://example")

	path := writeConfig(t, `
chains:
  zeta:
    chain_id: 2
    rpc_url: "https://z.example"
    block_time: 1s
    finality_depth: 1
    max_lag: 1
    max_blocks_per_tick: 1
  alpha:
    chain_id: 3
    rpc_url: "https://a.example"
    block_time: 1s
    finality_depth: 1
    max_lag: 1
    max_blocks_per_tick: 1
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	got := cfg.ChainNames()
	if !slices.IsSorted(got) {
		t.Errorf("ChainNames = %v, want sorted", got)
	}
}

func writeConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
