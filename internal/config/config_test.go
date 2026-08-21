package config

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestLookup(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    Chain
		wantErr error
	}{
		{
			name:  "ethereum mainnet is registered",
			input: "ethereum",
			want: Chain{
				Name:          "ethereum",
				ChainID:       1,
				FinalityDepth: 64,
				BlockTime:     12 * time.Second,
			},
		},
		{
			name:    "unknown chain returns ErrUnknownChain",
			input:   "doesnotexist",
			wantErr: ErrUnknownChain,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := Lookup(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Lookup(%q) err = %v, want errors.Is %v", tc.input, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Lookup(%q) unexpected err: %v", tc.input, err)
			}
			if got != tc.want {
				t.Errorf("Lookup(%q) = %+v, want %+v", tc.input, got, tc.want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		chain   string
		envKey  string
		envVal  string
		wantURL string
		wantErr error
	}{
		{
			name:    "env override populates RPCURL",
			chain:   "ethereum",
			envKey:  "ETH_INDEX_RPC_URL_ETHEREUM",
			envVal:  "https://rpc.example/eth",
			wantURL: "https://rpc.example/eth",
		},
		{
			name:    "whitespace-only env is treated as missing",
			chain:   "ethereum",
			envKey:  "ETH_INDEX_RPC_URL_ETHEREUM",
			envVal:  "   ",
			wantErr: ErrMissingRPCURL,
		},
		{
			name:    "no env var returns ErrMissingRPCURL",
			chain:   "ethereum",
			envKey:  "ETH_INDEX_RPC_URL_ETHEREUM",
			envVal:  "",
			wantErr: ErrMissingRPCURL,
		},
		{
			name:    "unknown chain returns ErrUnknownChain",
			chain:   "nope",
			wantErr: ErrUnknownChain,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.envKey != "" {
				t.Setenv(tc.envKey, tc.envVal)
			}

			got, err := Load(tc.chain)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Load(%q) err = %v, want errors.Is %v", tc.chain, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load(%q) unexpected err: %v", tc.chain, err)
			}
			if got.RPCURL != tc.wantURL {
				t.Errorf("Load(%q).RPCURL = %q, want %q", tc.chain, got.RPCURL, tc.wantURL)
			}
			if got.Name != tc.chain {
				t.Errorf("Load(%q).Name = %q, want %q", tc.chain, got.Name, tc.chain)
			}
		})
	}
}

func TestChains(t *testing.T) {
	t.Parallel()

	got := Chains()
	if !slices.IsSorted(got) {
		t.Errorf("Chains() = %v, want sorted", got)
	}
	if !slices.Contains(got, "ethereum") {
		t.Errorf("Chains() = %v, want to contain %q", got, "ethereum")
	}
}

func TestLoadProcessingOptions(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(traceEnabledEnv, "true")
	t.Setenv(startBlockEnv, "123")
	t.Setenv(maxLagEnv, "250")
	t.Setenv(confirmationsEnv, "3")
	t.Setenv(finalityDepthEnv, "32")

	got, err := Load("ethereum")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !got.TraceEnabled {
		t.Error("TraceEnabled = false, want true")
	}
	if got.StartBlock == nil || *got.StartBlock != 123 {
		t.Errorf("StartBlock = %v, want 123", got.StartBlock)
	}
	if got.MaxLag != 250 {
		t.Errorf("MaxLag = %d, want 250", got.MaxLag)
	}
	if got.Confirmations != 3 {
		t.Errorf("Confirmations = %d, want 3", got.Confirmations)
	}
	if got.FinalityDepth != 32 {
		t.Errorf("FinalityDepth = %d, want 32 (env override)", got.FinalityDepth)
	}
}

func TestLoadConfirmationsDefaultsToZero(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")

	got, err := Load("ethereum")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Confirmations != 0 {
		t.Errorf("Confirmations = %d, want 0 (live tip)", got.Confirmations)
	}
	if got.FinalityDepth != 64 {
		t.Errorf("FinalityDepth = %d, want registry default 64", got.FinalityDepth)
	}
}

func TestLoadRejectsInvalidNumericOptions(t *testing.T) {
	for _, env := range []string{confirmationsEnv, finalityDepthEnv} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
			t.Setenv(env, "not-a-number")
			if _, err := Load("ethereum"); err == nil {
				t.Fatalf("Load %s=not-a-number err = nil, want error", env)
			}
		})
	}
	t.Run("finality depth zero rejected", func(t *testing.T) {
		t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
		t.Setenv(finalityDepthEnv, "0")
		if _, err := Load("ethereum"); err == nil {
			t.Fatal("Load FinalityDepth=0 err = nil, want error")
		}
	})
}

func TestLoadMaxLagRejectsZero(t *testing.T) {
	t.Setenv("ETH_INDEX_RPC_URL_ETHEREUM", "https://rpc.example/eth")
	t.Setenv(maxLagEnv, "0")
	if _, err := Load("ethereum"); err == nil {
		t.Fatal("Load MaxLag=0 err = nil, want error")
	}
}

func TestHTTPAddr(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		t.Setenv(HTTPAddrEnv, "")
		if got := HTTPAddr(); got != defaultHTTPAddr {
			t.Errorf("HTTPAddr = %q, want %q", got, defaultHTTPAddr)
		}
	})
	t.Run("override", func(t *testing.T) {
		t.Setenv(HTTPAddrEnv, " :9090 ")
		if got := HTTPAddr(); got != ":9090" {
			t.Errorf("HTTPAddr = %q, want :9090", got)
		}
	})
}

func TestObservabilityEnabled(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    bool
		wantErr bool
	}{
		{name: "disabled by default"},
		{name: "enabled", value: "true", want: true},
		{name: "explicitly disabled", value: "false"},
		{name: "invalid", value: "sometimes", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(observabilityEnabledEnv, tc.value)
			got, err := ObservabilityEnabled()
			if (err != nil) != tc.wantErr {
				t.Fatalf("ObservabilityEnabled error = %v, wantErr %t", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("ObservabilityEnabled = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestDatabaseURL(t *testing.T) {
	t.Run("present", func(t *testing.T) {
		t.Setenv(DatabaseURLEnv, " postgres://example ")

		got, err := DatabaseURL()
		if err != nil {
			t.Fatalf("DatabaseURL unexpected err: %v", err)
		}
		if got != "postgres://example" {
			t.Errorf("DatabaseURL = %q, want trimmed value", got)
		}
	})

	t.Run("missing", func(t *testing.T) {
		t.Setenv(DatabaseURLEnv, " ")

		if _, err := DatabaseURL(); err == nil {
			t.Fatal("DatabaseURL missing err = nil, want error")
		}
	})
}
