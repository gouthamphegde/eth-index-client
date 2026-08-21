// Package config holds per-chain configuration for the indexer.
//
// The current implementation backs configuration with a small in-process
// registry of known EVM chains. The RPC URL for each chain is intentionally
// left empty in the registry and must be supplied via an environment variable
// (see [Load]), so that no node endpoint is hard-coded into the binary.
//
// The exported surface is deliberately small. It is expected to grow into a
// file- or database-backed loader without breaking callers: [Chain] is the
// only value type, and [Lookup]/[Load] are the only entry points.
package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Chain describes a single EVM chain the indexer can talk to.
type Chain struct {
	// Name is the short, lowercase identifier used to look the chain up
	// (e.g. "ethereum"). It is also used to derive the env var that
	// overrides RPCURL.
	Name string

	// ChainID is the EIP-155 chain id (e.g. 1 for Ethereum mainnet).
	ChainID uint64

	// RPCURL is the JSON-RPC endpoint. Empty in the built-in registry;
	// populated by [Load] from the per-chain env var.
	RPCURL string

	// FinalityDepth is the number of confirmations after which a block is
	// treated as final by the indexer. It no longer gates what gets indexed
	// (see Confirmations); it only marks blocks finalized and bounds how far
	// a reorg may rewind.
	FinalityDepth uint64

	// Confirmations is how many blocks behind the chain tip the indexer stays
	// while following the head. Zero means index the live tip with no delay;
	// blocks written above the finality line are reorg-eligible.
	Confirmations uint64

	// BlockTime is the expected interval between blocks. Used as a hint
	// for poll cadence; not a strict guarantee from the chain.
	BlockTime time.Duration

	TraceEnabled bool
	StartBlock   *uint64
	// MaxLag is the maximum tip-last gap allowed before starting fresh.
	// Zero means "use the indexer default" (100).
	MaxLag uint64
}

// Sentinel errors returned by this package. Callers should use errors.Is.
var (
	ErrUnknownChain  = errors.New("unknown chain")
	ErrMissingRPCURL = errors.New("missing rpc url")
)

// rpcURLEnvPrefix is the prefix for the per-chain env var that supplies the
// JSON-RPC URL. The full var is rpcURLEnvPrefix + UPPER(Name), e.g.
// ETH_INDEX_RPC_URL_ETHEREUM.
const rpcURLEnvPrefix = "ETH_INDEX_RPC_URL_"

// DatabaseURLEnv is the env var that supplies the Postgres DSN.
const DatabaseURLEnv = "DATABASE_URL"

// HTTPAddrEnv is the env var that supplies the health HTTP listen address.
const HTTPAddrEnv = "ETH_INDEX_HTTP_ADDR"

const (
	traceEnabledEnv         = "ETH_INDEX_TRACE_ENABLED"
	observabilityEnabledEnv = "ETH_INDEX_OBSERVABILITY_ENABLED"
	startBlockEnv           = "ETH_INDEX_START_BLOCK"
	maxLagEnv               = "ETH_INDEX_MAX_LAG"
	confirmationsEnv        = "ETH_INDEX_CONFIRMATIONS"
	finalityDepthEnv        = "ETH_INDEX_FINALITY_DEPTH"
	defaultHTTPAddr         = ":8080"
)

// registry holds the built-in defaults for known chains. RPCURL is left
// empty: callers must use Load (or set Chain.RPCURL themselves) to dial.
var registry = map[string]Chain{
	"ethereum": {
		Name:          "ethereum",
		ChainID:       1,
		FinalityDepth: 64,
		BlockTime:     12 * time.Second,
	},
}

// Lookup returns a copy of the registered Chain with the given name.
// It returns ErrUnknownChain wrapped with the requested name if no such
// chain is registered.
func Lookup(name string) (Chain, error) {
	c, ok := registry[name]
	if !ok {
		return Chain{}, fmt.Errorf("config: %q: %w", name, ErrUnknownChain)
	}
	return c, nil
}

// Load returns the registered Chain with its RPCURL populated from the
// environment. The env var name is rpcURLEnvPrefix + UPPER(name); e.g.
// for "ethereum" the var is ETH_INDEX_RPC_URL_ETHEREUM.
//
// Returns ErrUnknownChain if the chain is not registered, or
// ErrMissingRPCURL if no URL is configured for it.
func Load(name string) (Chain, error) {
	c, err := Lookup(name)
	if err != nil {
		return Chain{}, err
	}
	envKey := rpcURLEnvPrefix + strings.ToUpper(c.Name)
	c.RPCURL = strings.TrimSpace(os.Getenv(envKey))
	if c.RPCURL == "" {
		return Chain{}, fmt.Errorf("config: %s: %w (set %s)", c.Name, ErrMissingRPCURL, envKey)
	}
	if raw := strings.TrimSpace(os.Getenv(traceEnabledEnv)); raw != "" {
		c.TraceEnabled, err = strconv.ParseBool(raw)
		if err != nil {
			return Chain{}, fmt.Errorf("config: parse %s: %w", traceEnabledEnv, err)
		}
	}
	if raw := strings.TrimSpace(os.Getenv(startBlockEnv)); raw != "" {
		start, parseErr := strconv.ParseUint(raw, 10, 64)
		if parseErr != nil {
			return Chain{}, fmt.Errorf("config: parse %s: %w", startBlockEnv, parseErr)
		}
		c.StartBlock = &start
	}
	if raw := strings.TrimSpace(os.Getenv(maxLagEnv)); raw != "" {
		lag, parseErr := strconv.ParseUint(raw, 10, 64)
		if parseErr != nil {
			return Chain{}, fmt.Errorf("config: parse %s: %w", maxLagEnv, parseErr)
		}
		if lag == 0 {
			return Chain{}, fmt.Errorf("config: %s must be > 0", maxLagEnv)
		}
		c.MaxLag = lag
	}
	if raw := strings.TrimSpace(os.Getenv(confirmationsEnv)); raw != "" {
		confirmations, parseErr := strconv.ParseUint(raw, 10, 64)
		if parseErr != nil {
			return Chain{}, fmt.Errorf("config: parse %s: %w", confirmationsEnv, parseErr)
		}
		c.Confirmations = confirmations
	}
	if raw := strings.TrimSpace(os.Getenv(finalityDepthEnv)); raw != "" {
		depth, parseErr := strconv.ParseUint(raw, 10, 64)
		if parseErr != nil {
			return Chain{}, fmt.Errorf("config: parse %s: %w", finalityDepthEnv, parseErr)
		}
		if depth == 0 {
			return Chain{}, fmt.Errorf("config: %s must be > 0", finalityDepthEnv)
		}
		c.FinalityDepth = depth
	}
	return c, nil
}

// DatabaseURL returns the configured Postgres DSN.
func DatabaseURL() (string, error) {
	dsn := strings.TrimSpace(os.Getenv(DatabaseURLEnv))
	if dsn == "" {
		return "", fmt.Errorf("%s is required", DatabaseURLEnv)
	}
	return dsn, nil
}

// HTTPAddr returns the health HTTP listen address.
func HTTPAddr() string {
	if addr := strings.TrimSpace(os.Getenv(HTTPAddrEnv)); addr != "" {
		return addr
	}
	return defaultHTTPAddr
}

// ObservabilityEnabled reports whether OTLP telemetry export is enabled.
func ObservabilityEnabled() (bool, error) {
	raw := strings.TrimSpace(os.Getenv(observabilityEnabledEnv))
	if raw == "" {
		return false, nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("config: parse %s: %w", observabilityEnabledEnv, err)
	}
	return enabled, nil
}

// Chains returns the sorted names of every registered chain.
func Chains() []string {
	return slices.Sorted(maps.Keys(registry))
}
