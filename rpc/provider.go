// Package rpc provides an RPC provider utility for Ethereum and other EVM-compatible chains.
// Each Provider holds a primary and an optional secondary (backup) endpoint.
// Calls are attempted on the primary first; if that fails, the secondary is tried automatically.
package rpc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Chain represents an EVM-compatible blockchain.
type Chain struct {
	Name    string
	ChainID int64
}

// Well-known EVM chains.
var (
	Ethereum  = Chain{Name: "Ethereum", ChainID: 1}
	Polygon   = Chain{Name: "Polygon", ChainID: 137}
	BSC       = Chain{Name: "BSC", ChainID: 56}
	Arbitrum  = Chain{Name: "Arbitrum", ChainID: 42161}
	Optimism  = Chain{Name: "Optimism", ChainID: 10}
	Avalanche = Chain{Name: "Avalanche", ChainID: 43114}
	Base      = Chain{Name: "Base", ChainID: 8453}
)

// RPCRequest is a JSON-RPC 2.0 request.
type RPCRequest struct {
	JSONRPC string        `json:"jsonrpc"`
	Method  string        `json:"method"`
	Params  []interface{} `json:"params"`
	ID      int           `json:"id"`
}

// RPCResponse is a JSON-RPC 2.0 response.
type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
	ID      int             `json:"id"`
}

// RPCError represents a JSON-RPC error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("RPC error %d: %s", e.Code, e.Message)
}

// Provider holds primary and secondary RPC endpoints for a given chain.
// The secondary endpoint is used as a backup when the primary is unavailable or returns an error.
type Provider struct {
	Chain     Chain
	Primary   string
	Secondary string
	client    *http.Client
}

// NewProvider creates a Provider for the given chain and endpoint URLs.
// secondary may be an empty string when no backup is needed.
func NewProvider(chain Chain, primary, secondary string) *Provider {
	return &Provider{
		Chain:     chain,
		Primary:   primary,
		Secondary: secondary,
		client:    &http.Client{Timeout: 10 * time.Second},
	}
}

// Call sends a JSON-RPC request using method and optional params.
// It tries the primary endpoint first; if that fails and a secondary is configured,
// the same request is retried against the secondary endpoint.
func (p *Provider) Call(method string, params ...interface{}) (json.RawMessage, error) {
	if params == nil {
		params = []interface{}{}
	}
	req := RPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
		ID:      1,
	}
	result, err := p.callEndpoint(p.Primary, req)
	if err != nil && p.Secondary != "" {
		return p.callEndpoint(p.Secondary, req)
	}
	return result, err
}

// callEndpoint sends req to url and returns the result or an error.
func (p *Provider) callEndpoint(url string, req RPCRequest) (json.RawMessage, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	resp, err := p.client.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("http post to %s: %w", url, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	var rpcResp RPCResponse
	if err := json.Unmarshal(data, &rpcResp); err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}
	if rpcResp.Error != nil {
		return nil, rpcResp.Error
	}
	return rpcResp.Result, nil
}
