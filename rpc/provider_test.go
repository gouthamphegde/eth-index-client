package rpc_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gouthamphegde/eth-index-client/rpc"
)

// mockServer returns an httptest.Server that responds with a JSON-RPC 2.0 result or error.
func mockServer(result string, rpcErr *rpc.RPCError) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		type response struct {
			JSONRPC string          `json:"jsonrpc"`
			Result  json.RawMessage `json:"result,omitempty"`
			Error   *rpc.RPCError   `json:"error,omitempty"`
			ID      int             `json:"id"`
		}
		resp := response{JSONRPC: "2.0", ID: 1}
		if rpcErr != nil {
			resp.Error = rpcErr
		} else {
			resp.Result = json.RawMessage(`"` + result + `"`)
		}
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}))
}

func TestNewProvider(t *testing.T) {
	p := rpc.NewProvider(rpc.Ethereum, "http://primary:8545", "http://secondary:8545")
	if p.Primary != "http://primary:8545" {
		t.Errorf("expected primary URL, got %s", p.Primary)
	}
	if p.Secondary != "http://secondary:8545" {
		t.Errorf("expected secondary URL, got %s", p.Secondary)
	}
	if p.Chain != rpc.Ethereum {
		t.Errorf("expected Ethereum chain, got %+v", p.Chain)
	}
}

func TestCallPrimary(t *testing.T) {
	srv := mockServer("0x1", nil)
	defer srv.Close()

	p := rpc.NewProvider(rpc.Ethereum, srv.URL, "")
	result, err := p.Call("eth_blockNumber")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(result) != `"0x1"` {
		t.Errorf("unexpected result: %s", result)
	}
}

func TestCallFallsBackToSecondary(t *testing.T) {
	secondary := mockServer("0x2", nil)
	defer secondary.Close()

	// Use a port that refuses connections to simulate primary being unavailable.
	p := rpc.NewProvider(rpc.Ethereum, "http://127.0.0.1:1", secondary.URL)
	result, err := p.Call("eth_blockNumber")
	if err != nil {
		t.Fatalf("unexpected error after fallback: %v", err)
	}
	if string(result) != `"0x2"` {
		t.Errorf("unexpected result from secondary: %s", result)
	}
}

func TestCallNoSecondaryReturnsError(t *testing.T) {
	p := rpc.NewProvider(rpc.Ethereum, "http://127.0.0.1:1", "")
	_, err := p.Call("eth_blockNumber")
	if err == nil {
		t.Fatal("expected error when primary is down and no secondary configured")
	}
}

func TestCallRPCError(t *testing.T) {
	srv := mockServer("", &rpc.RPCError{Code: -32601, Message: "Method not found"})
	defer srv.Close()

	p := rpc.NewProvider(rpc.Ethereum, srv.URL, "")
	_, err := p.Call("eth_unknownMethod")
	if err == nil {
		t.Fatal("expected RPC error, got nil")
	}
}

func TestCallWithParams(t *testing.T) {
	srv := mockServer("0xabc", nil)
	defer srv.Close()

	p := rpc.NewProvider(rpc.Polygon, srv.URL, "")
	result, err := p.Call("eth_getBalance", "0xABCDEF", "latest")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(result) != `"0xabc"` {
		t.Errorf("unexpected result: %s", result)
	}
}

func TestChainConstants(t *testing.T) {
	chains := []rpc.Chain{
		rpc.Ethereum,
		rpc.Polygon,
		rpc.BSC,
		rpc.Arbitrum,
		rpc.Optimism,
		rpc.Avalanche,
		rpc.Base,
	}
	seen := map[int64]bool{}
	for _, c := range chains {
		if c.Name == "" {
			t.Errorf("chain has empty name (chainID=%d)", c.ChainID)
		}
		if seen[c.ChainID] {
			t.Errorf("duplicate chain ID: %d", c.ChainID)
		}
		seen[c.ChainID] = true
	}
}
