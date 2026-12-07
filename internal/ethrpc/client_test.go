package ethrpc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	"github.com/gouthamphegde/eth-index-client/internal/config"
)

// rpcReq matches the JSON-RPC 2.0 request envelope.
type rpcReq struct {
	JSONRPC string            `json:"jsonrpc"`
	ID      json.RawMessage   `json:"id"`
	Method  string            `json:"method"`
	Params  []json.RawMessage `json:"params"`
}

// rpcResp is the JSON-RPC 2.0 response envelope.
type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// fakeNode is a minimal JSON-RPC server that returns canned responses keyed
// by method name. Methods that aren't registered return a JSON-RPC error.
type fakeNode struct {
	t       *testing.T
	results map[string]any
}

func newFakeNode(t *testing.T) *fakeNode {
	t.Helper()
	return &fakeNode{t: t, results: map[string]any{}}
}

func (f *fakeNode) handle(method string, result any) {
	f.results[method] = result
}

func (f *fakeNode) server() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Errorf("read body: %v", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var req rpcReq
		if err := json.Unmarshal(body, &req); err != nil {
			f.t.Errorf("decode req: %v body=%s", err, body)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		resp := rpcResp{JSONRPC: "2.0", ID: req.ID}
		result, ok := f.results[req.Method]
		if !ok {
			resp.Error = &rpcErr{Code: -32601, Message: "method not found: " + req.Method}
		} else {
			resp.Result = result
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			f.t.Errorf("encode resp: %v", err)
		}
	}))
}

// testChain is a config.Chain pointing at the given URL, with chain id 1.
func testChain(url string) config.Chain {
	return config.Chain{
		Name:          "ethereum",
		ChainID:       1,
		RPCURL:        url,
		FinalityDepth: 64,
		BlockTime:     12 * time.Second,
	}
}

func TestNew_MissingRPCURL(t *testing.T) {
	t.Parallel()

	cfg := testChain("")
	_, err := New(context.Background(), cfg)
	if !errors.Is(err, config.ErrMissingRPCURL) {
		t.Fatalf("New empty url err = %v, want errors.Is %v", err, config.ErrMissingRPCURL)
	}
}

func TestNew_ChainIDMismatch(t *testing.T) {
	t.Parallel()

	node := newFakeNode(t)
	node.handle("eth_chainId", "0x5") // remote says 5, config wants 1
	srv := node.server()
	defer srv.Close()

	_, err := New(context.Background(), testChain(srv.URL))
	if !errors.Is(err, ErrChainIDMismatch) {
		t.Fatalf("New mismatch err = %v, want errors.Is %v", err, ErrChainIDMismatch)
	}
}

func TestClient_LatestBlockNumber(t *testing.T) {
	t.Parallel()

	node := newFakeNode(t)
	node.handle("eth_chainId", "0x1")
	node.handle("eth_blockNumber", "0x1234")
	srv := node.server()
	defer srv.Close()

	c, err := New(context.Background(), testChain(srv.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer c.Close()

	got, err := c.LatestBlockNumber(context.Background())
	if err != nil {
		t.Fatalf("LatestBlockNumber: %v", err)
	}
	if want := uint64(0x1234); got != want {
		t.Errorf("LatestBlockNumber = %d, want %d", got, want)
	}
}

func TestClient_BlockByNumber(t *testing.T) {
	t.Parallel()

	header := &types.Header{
		ParentHash:  common.Hash{},
		UncleHash:   types.EmptyUncleHash,
		Coinbase:    common.Address{},
		Root:        common.Hash{},
		TxHash:      types.EmptyTxsHash,
		ReceiptHash: types.EmptyReceiptsHash,
		Bloom:       types.Bloom{},
		Difficulty:  common.Big0,
		Number:      common.Big1,
		GasLimit:    30_000_000,
		GasUsed:     0,
		Time:        1_700_000_000,
		Extra:       []byte{},
		MixDigest:   common.Hash{},
		Nonce:       types.BlockNonce{},
	}
	block := types.NewBlockWithHeader(header)

	headerJSON, err := json.Marshal(header)
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(headerJSON, &fields); err != nil {
		t.Fatalf("unmarshal header: %v", err)
	}
	hashJSON, err := json.Marshal(block.Hash())
	if err != nil {
		t.Fatalf("marshal hash: %v", err)
	}
	fields["hash"] = hashJSON
	fields["transactions"] = json.RawMessage(`[]`)
	fields["uncles"] = json.RawMessage(`[]`)
	fields["size"] = json.RawMessage(`"0x0"`)
	fields["totalDifficulty"] = json.RawMessage(`"0x0"`)
	blockJSON, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal block: %v", err)
	}

	node := newFakeNode(t)
	node.handle("eth_chainId", "0x1")
	node.handle("eth_getBlockByNumber", json.RawMessage(blockJSON))
	srv := node.server()
	defer srv.Close()

	c, err := New(context.Background(), testChain(srv.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer c.Close()

	got, err := c.BlockByNumber(context.Background(), 1)
	if err != nil {
		t.Fatalf("BlockByNumber: %v", err)
	}
	if got.NumberU64() != 1 {
		t.Errorf("BlockByNumber number = %d, want 1", got.NumberU64())
	}
	if got.Hash() != block.Hash() {
		t.Errorf("BlockByNumber hash = %s, want %s", got.Hash(), block.Hash())
	}
}

func TestClient_BlockReceipts(t *testing.T) {
	t.Parallel()

	node := newFakeNode(t)
	node.handle("eth_chainId", "0x1")
	node.handle("eth_getBlockReceipts", []any{})
	srv := node.server()
	defer srv.Close()

	client, err := New(context.Background(), testChain(srv.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer client.Close()

	receipts, err := client.BlockReceipts(context.Background(), 1)
	if err != nil {
		t.Fatalf("BlockReceipts: %v", err)
	}
	if len(receipts) != 0 {
		t.Errorf("BlockReceipts count = %d, want 0", len(receipts))
	}
}

func TestClient_TraceBlock(t *testing.T) {
	t.Parallel()

	node := newFakeNode(t)
	node.handle("eth_chainId", "0x1")
	node.handle("debug_traceBlockByNumber", []json.RawMessage{
		json.RawMessage(`{"result":{"type":"CALL"}}`),
	})
	srv := node.server()
	defer srv.Close()

	client, err := New(context.Background(), testChain(srv.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer client.Close()

	traces, err := client.TraceBlock(context.Background(), 1)
	if err != nil {
		t.Fatalf("TraceBlock: %v", err)
	}
	if len(traces) != 1 {
		t.Errorf("TraceBlock count = %d, want 1", len(traces))
	}
}

func TestClient_ObserverSeesEveryCall(t *testing.T) {
	t.Parallel()

	node := newFakeNode(t)
	node.handle("eth_chainId", "0x1")
	node.handle("eth_blockNumber", "0x10")
	srv := node.server()
	defer srv.Close()

	type call struct {
		method string
		failed bool
	}
	var calls []call
	observer := func(method string, elapsed time.Duration, err error) {
		if elapsed < 0 {
			t.Errorf("%s: negative elapsed %v", method, elapsed)
		}
		calls = append(calls, call{method, err != nil})
	}

	c, err := New(context.Background(), testChain(srv.URL), WithObserver(observer))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer c.Close()

	if _, err := c.LatestBlockNumber(context.Background()); err != nil {
		t.Fatalf("LatestBlockNumber: %v", err)
	}
	// Not registered on the fake node, so it fails.
	if _, err := c.BlockReceipts(context.Background(), 1); err == nil {
		t.Fatal("BlockReceipts: want error from unregistered method")
	}

	want := []call{{"eth_blockNumber", false}, {"eth_getBlockReceipts", true}}
	if len(calls) != len(want) {
		t.Fatalf("observed %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Errorf("call %d = %+v, want %+v", i, calls[i], want[i])
		}
	}
}
