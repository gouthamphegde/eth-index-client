// Package config loads indexer configuration from an embedded defaults YAML
// file, an optional user YAML overlay, and ${VAR} placeholders resolved from
// the process environment.
//
// Secrets (RPC URLs, database DSNs) stay in the environment; the YAML only
// references them via placeholders such as ${ETH_INDEX_RPC_URL_ETHEREUM}.
package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	_ "embed"
)

//go:embed defaults.yml
var defaultsYAML []byte

// Config is the fully resolved runtime configuration.
type Config struct {
	ActiveChain string
	HTTPAddr    string
	DatabaseURL string
	chains      map[string]Chain
}

// Chain describes a single EVM chain the indexer can talk to.
type Chain struct {
	Name             string
	ChainID          uint64
	RPCURL           string
	FinalityDepth    uint64
	Confirmations    uint64
	BlockTime        time.Duration
	TraceEnabled     bool
	StartBlock       *uint64
	MaxLag           uint64
	MaxBlocksPerTick uint64

	// rpcURLRaw is the pre-interpolation rpc_url value, kept for error messages
	// when the resolved URL is empty.
	rpcURLRaw string
}

// Sentinel errors returned by this package. Callers should use errors.Is.
var (
	ErrUnknownChain  = errors.New("unknown chain")
	ErrMissingRPCURL = errors.New("missing rpc url")
)

const (
	// ConfigFileEnv points at an explicit YAML config path. When set, the file
	// must exist.
	ConfigFileEnv = "ETH_INDEX_CONFIG_FILE"

	// DefaultConfigFile is the local overlay loaded when ConfigFileEnv is unset
	// and the file exists in the working directory.
	DefaultConfigFile = "config.yml"

	// DatabaseURLEnv is the env var referenced by the default database.url
	// placeholder.
	DatabaseURLEnv = "DATABASE_URL"

	// HTTPAddrEnv is the env var referenced by the default http_addr placeholder.
	HTTPAddrEnv = "ETH_INDEX_HTTP_ADDR"
)

// Load reads embedded defaults, merges an optional user YAML overlay, expands
// ${VAR} placeholders from the environment, and validates the result.
//
// When path is empty, the overlay is taken from ETH_INDEX_CONFIG_FILE if set,
// otherwise from ./config.yml when that file exists. Load does not require an
// RPC URL or database DSN so migrate/chains subcommands can run without them.
func Load(path string) (Config, error) {
	base, err := parseYAML(defaultsYAML)
	if err != nil {
		return Config{}, fmt.Errorf("config: defaults: %w", err)
	}

	overlayPath, required, err := resolveConfigPath(path)
	if err != nil {
		return Config{}, err
	}
	merged := base
	if overlayPath != "" {
		data, readErr := os.ReadFile(overlayPath)
		if readErr != nil {
			if required || !errors.Is(readErr, os.ErrNotExist) {
				return Config{}, fmt.Errorf("config: read %s: %w", overlayPath, readErr)
			}
		} else {
			over, parseErr := parseYAML(data)
			if parseErr != nil {
				return Config{}, fmt.Errorf("config: %s: %w", overlayPath, parseErr)
			}
			merged = merge(base, over)
		}
	}

	rawRPC := snapshotRPCURLs(merged)
	merged.interpolateStrings()
	return merged.toConfig(rawRPC)
}

func resolveConfigPath(path string) (resolved string, required bool, err error) {
	if strings.TrimSpace(path) != "" {
		return path, true, nil
	}
	if env := strings.TrimSpace(os.Getenv(ConfigFileEnv)); env != "" {
		return env, true, nil
	}
	if _, statErr := os.Stat(DefaultConfigFile); statErr == nil {
		return DefaultConfigFile, false, nil
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return "", false, fmt.Errorf("config: stat %s: %w", DefaultConfigFile, statErr)
	}
	return "", false, nil
}

func snapshotRPCURLs(fc fileConfig) map[string]string {
	out := make(map[string]string, len(fc.Chains))
	for name, c := range fc.Chains {
		if c.RPCURL != nil {
			out[name] = *c.RPCURL
		}
	}
	return out
}

func (fc fileConfig) toConfig(rawRPC map[string]string) (Config, error) {
	if fc.ActiveChain == nil || strings.TrimSpace(*fc.ActiveChain) == "" {
		return Config{}, fmt.Errorf("config: active_chain is required")
	}
	active := strings.TrimSpace(*fc.ActiveChain)

	httpAddr := ":8080"
	if fc.HTTPAddr != nil {
		httpAddr = strings.TrimSpace(*fc.HTTPAddr)
	}
	if httpAddr == "" {
		httpAddr = ":8080"
	}

	var databaseURL string
	if fc.Database != nil && fc.Database.URL != nil {
		databaseURL = strings.TrimSpace(*fc.Database.URL)
	}

	if len(fc.Chains) == 0 {
		return Config{}, fmt.Errorf("config: chains is required")
	}

	chains := make(map[string]Chain, len(fc.Chains))
	for name, fcChain := range fc.Chains {
		chain, err := fcChain.toChain(name, rawRPC[name])
		if err != nil {
			return Config{}, err
		}
		chains[name] = chain
	}

	if _, ok := chains[active]; !ok {
		return Config{}, fmt.Errorf("config: active_chain %q: %w", active, ErrUnknownChain)
	}

	return Config{
		ActiveChain: active,
		HTTPAddr:    httpAddr,
		DatabaseURL: databaseURL,
		chains:      chains,
	}, nil
}

func (fc fileChain) toChain(name, rpcURLRaw string) (Chain, error) {
	if fc.ChainID == nil {
		return Chain{}, fmt.Errorf("config: chains.%s.chain_id is required", name)
	}
	if fc.BlockTime == nil || time.Duration(*fc.BlockTime) <= 0 {
		return Chain{}, fmt.Errorf("config: chains.%s.block_time must be > 0", name)
	}
	if fc.FinalityDepth == nil || *fc.FinalityDepth == 0 {
		return Chain{}, fmt.Errorf("config: chains.%s.finality_depth must be > 0", name)
	}
	if fc.MaxLag == nil || *fc.MaxLag == 0 {
		return Chain{}, fmt.Errorf("config: chains.%s.max_lag must be > 0", name)
	}
	if fc.MaxBlocksPerTick == nil || *fc.MaxBlocksPerTick == 0 {
		return Chain{}, fmt.Errorf("config: chains.%s.max_blocks_per_tick must be > 0", name)
	}

	var confirmations uint64
	if fc.Confirmations != nil {
		confirmations = *fc.Confirmations
	}
	var traceEnabled bool
	if fc.TraceEnabled != nil {
		traceEnabled = *fc.TraceEnabled
	}
	var rpcURL string
	if fc.RPCURL != nil {
		rpcURL = strings.TrimSpace(*fc.RPCURL)
	}

	var startBlock *uint64
	if fc.StartBlock != nil {
		v := *fc.StartBlock
		startBlock = &v
	}

	return Chain{
		Name:             name,
		ChainID:          *fc.ChainID,
		RPCURL:           rpcURL,
		FinalityDepth:    *fc.FinalityDepth,
		Confirmations:    confirmations,
		BlockTime:        time.Duration(*fc.BlockTime),
		TraceEnabled:     traceEnabled,
		StartBlock:       startBlock,
		MaxLag:           *fc.MaxLag,
		MaxBlocksPerTick: *fc.MaxBlocksPerTick,
		rpcURLRaw:        rpcURLRaw,
	}, nil
}

// Chain returns the named chain from the loaded config.
func (c Config) Chain(name string) (Chain, error) {
	chain, ok := c.chains[name]
	if !ok {
		return Chain{}, fmt.Errorf("config: %q: %w", name, ErrUnknownChain)
	}
	return chain, nil
}

// ChainNames returns the sorted names of every configured chain.
func (c Config) ChainNames() []string {
	return slices.Sorted(maps.Keys(c.chains))
}

// RequireRPCURL returns ErrMissingRPCURL when the chain has no resolved RPC URL,
// including the original placeholder text when available.
func (c Chain) RequireRPCURL() error {
	if c.RPCURL != "" {
		return nil
	}
	if c.rpcURLRaw != "" {
		return fmt.Errorf("config: chains.%s.rpc_url resolved empty from %q", c.Name, c.rpcURLRaw)
	}
	return fmt.Errorf("config: %s: %w", c.Name, ErrMissingRPCURL)
}

// RequireDatabaseURL returns an error when DatabaseURL is empty after interpolation.
func (c Config) RequireDatabaseURL() error {
	if c.DatabaseURL != "" {
		return nil
	}
	return fmt.Errorf("config: database.url is required (set %s)", DatabaseURLEnv)
}
