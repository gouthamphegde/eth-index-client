package config

import (
	"bytes"
	"fmt"
	"time"

	"gopkg.in/yaml.v3"
)

// fileConfig is the YAML shape. Pointer fields distinguish "absent" from
// "explicitly zero" so user files can override a subset of defaults.
type fileConfig struct {
	ActiveChain *string              `yaml:"active_chain"`
	HTTPAddr    *string              `yaml:"http_addr"`
	Database    *fileDatabase        `yaml:"database"`
	Chains      map[string]fileChain `yaml:"chains"`
}

type fileDatabase struct {
	URL *string `yaml:"url"`
}

type fileChain struct {
	ChainID          *uint64   `yaml:"chain_id"`
	RPCURL           *string   `yaml:"rpc_url"`
	BlockTime        *duration `yaml:"block_time"`
	FinalityDepth    *uint64   `yaml:"finality_depth"`
	Confirmations    *uint64   `yaml:"confirmations"`
	MaxLag           *uint64   `yaml:"max_lag"`
	MaxBlocksPerTick *uint64   `yaml:"max_blocks_per_tick"`
	TraceEnabled     *bool     `yaml:"trace_enabled"`
	StartBlock       *uint64   `yaml:"start_block"`
}

// duration wraps time.Duration so YAML values like "12s" decode correctly.
type duration time.Duration

func (d *duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = duration(parsed)
	return nil
}

func parseYAML(data []byte) (fileConfig, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var fc fileConfig
	if err := dec.Decode(&fc); err != nil {
		return fileConfig{}, fmt.Errorf("parse yaml: %w", err)
	}
	return fc, nil
}

func merge(base, over fileConfig) fileConfig {
	out := fileConfig{
		ActiveChain: base.ActiveChain,
		HTTPAddr:    base.HTTPAddr,
	}
	if base.Database != nil {
		url := base.Database.URL
		out.Database = &fileDatabase{URL: url}
	}
	if len(base.Chains) > 0 {
		out.Chains = make(map[string]fileChain, len(base.Chains))
		for name, c := range base.Chains {
			out.Chains[name] = c
		}
	}

	if over.ActiveChain != nil {
		out.ActiveChain = over.ActiveChain
	}
	if over.HTTPAddr != nil {
		out.HTTPAddr = over.HTTPAddr
	}
	if over.Database != nil {
		if out.Database == nil {
			out.Database = &fileDatabase{}
		}
		if over.Database.URL != nil {
			out.Database.URL = over.Database.URL
		}
	}
	if over.Chains != nil {
		if out.Chains == nil {
			out.Chains = make(map[string]fileChain, len(over.Chains))
		}
		for name, oc := range over.Chains {
			out.Chains[name] = mergeChain(out.Chains[name], oc)
		}
	}
	return out
}

func mergeChain(base, over fileChain) fileChain {
	out := base
	if over.ChainID != nil {
		out.ChainID = over.ChainID
	}
	if over.RPCURL != nil {
		out.RPCURL = over.RPCURL
	}
	if over.BlockTime != nil {
		out.BlockTime = over.BlockTime
	}
	if over.FinalityDepth != nil {
		out.FinalityDepth = over.FinalityDepth
	}
	if over.Confirmations != nil {
		out.Confirmations = over.Confirmations
	}
	if over.MaxLag != nil {
		out.MaxLag = over.MaxLag
	}
	if over.MaxBlocksPerTick != nil {
		out.MaxBlocksPerTick = over.MaxBlocksPerTick
	}
	if over.TraceEnabled != nil {
		out.TraceEnabled = over.TraceEnabled
	}
	if over.StartBlock != nil {
		out.StartBlock = over.StartBlock
	}
	return out
}

func (fc *fileConfig) interpolateStrings() {
	interpolatePtr(fc.HTTPAddr)
	if fc.Database != nil {
		interpolatePtr(fc.Database.URL)
	}
	for name, c := range fc.Chains {
		interpolatePtr(c.RPCURL)
		fc.Chains[name] = c
	}
}
