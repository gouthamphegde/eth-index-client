package config

import (
	"testing"
	"time"
)

func TestParseYAMLDuration(t *testing.T) {
	fc, err := parseYAML([]byte(`
chains:
  ethereum:
    block_time: 12s
`))
	if err != nil {
		t.Fatalf("parseYAML: %v", err)
	}
	c := fc.Chains["ethereum"]
	if c.BlockTime == nil {
		t.Fatal("BlockTime = nil")
	}
	if time.Duration(*c.BlockTime) != 12*time.Second {
		t.Errorf("BlockTime = %s, want 12s", time.Duration(*c.BlockTime))
	}
}

func TestParseYAMLRejectsInvalidDuration(t *testing.T) {
	_, err := parseYAML([]byte(`
chains:
  ethereum:
    block_time: not-a-duration
`))
	if err == nil {
		t.Fatal("parseYAML invalid duration err = nil, want error")
	}
}

func TestMergeFieldWise(t *testing.T) {
	base, err := parseYAML(defaultsYAML)
	if err != nil {
		t.Fatalf("parse defaults: %v", err)
	}
	over, err := parseYAML([]byte(`
chains:
  ethereum:
    confirmations: 5
`))
	if err != nil {
		t.Fatalf("parse over: %v", err)
	}
	merged := merge(base, over)
	c := merged.Chains["ethereum"]
	if c.Confirmations == nil || *c.Confirmations != 5 {
		t.Errorf("Confirmations = %v, want 5", c.Confirmations)
	}
	if c.FinalityDepth == nil || *c.FinalityDepth != 64 {
		t.Errorf("FinalityDepth = %v, want default 64", c.FinalityDepth)
	}
	if c.ChainID == nil || *c.ChainID != 1 {
		t.Errorf("ChainID = %v, want 1", c.ChainID)
	}
}
