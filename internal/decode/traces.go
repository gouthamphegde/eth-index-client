package decode

import (
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"

	ethmodel "github.com/gouthamphegde/eth-index-client/internal/eth"
)

type callFrame struct {
	Type    string          `json:"type"`
	From    common.Address  `json:"from"`
	To      *common.Address `json:"to"`
	Value   string          `json:"value"`
	Gas     string          `json:"gas"`
	GasUsed string          `json:"gasUsed"`
	Input   string          `json:"input"`
	Output  string          `json:"output"`
	Error   string          `json:"error"`
	Calls   []callFrame     `json:"calls"`
}

// Calls flattens nested callTracer output while retaining frame depth.
func Calls(raw json.RawMessage) ([]ethmodel.Call, error) {
	var envelope struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && len(envelope.Result) > 0 {
		raw = envelope.Result
	}

	var root callFrame
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("decode call trace: %w", err)
	}

	var calls []ethmodel.Call
	if err := appendCall(&calls, root, 0); err != nil {
		return nil, err
	}
	return calls, nil
}

func appendCall(dst *[]ethmodel.Call, frame callFrame, depth int) error {
	value, err := decodeBig(frame.Value)
	if err != nil {
		return fmt.Errorf("decode trace value: %w", err)
	}
	gas, err := decodeUint64(frame.Gas)
	if err != nil {
		return fmt.Errorf("decode trace gas: %w", err)
	}
	gasUsed, err := decodeUint64(frame.GasUsed)
	if err != nil {
		return fmt.Errorf("decode trace gas used: %w", err)
	}
	input, err := decodeBytes(frame.Input)
	if err != nil {
		return fmt.Errorf("decode trace input: %w", err)
	}
	output, err := decodeBytes(frame.Output)
	if err != nil {
		return fmt.Errorf("decode trace output: %w", err)
	}

	*dst = append(*dst, ethmodel.Call{
		Type: frame.Type, From: frame.From, To: frame.To, Value: value,
		Gas: gas, GasUsed: gasUsed, Input: input, Output: output,
		Error: frame.Error, Depth: depth,
	})
	for _, child := range frame.Calls {
		if err := appendCall(dst, child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func decodeBig(value string) (*big.Int, error) {
	if value == "" {
		return new(big.Int), nil
	}
	n, err := hexutil.DecodeBig(value)
	if err != nil {
		return nil, err
	}
	return n, nil
}

func decodeUint64(value string) (uint64, error) {
	if value == "" {
		return 0, nil
	}
	return hexutil.DecodeUint64(value)
}

func decodeBytes(value string) ([]byte, error) {
	if value == "" {
		return nil, nil
	}
	return hexutil.Decode(value)
}
