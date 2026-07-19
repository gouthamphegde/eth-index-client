package decode

import (
	"encoding/json"
	"math/big"
	"testing"
)

func TestCallsFlattensTraceEnvelope(t *testing.T) {
	raw := json.RawMessage(`{
		"txHash":"0x01",
		"result":{
			"type":"CALL",
			"from":"0x1000000000000000000000000000000000000001",
			"to":"0x2000000000000000000000000000000000000002",
			"value":"0xa",
			"gas":"0x5208",
			"gasUsed":"0x100",
			"input":"0x",
			"output":"0x",
			"calls":[{
				"type":"STATICCALL",
				"from":"0x2000000000000000000000000000000000000002",
				"to":"0x3000000000000000000000000000000000000003",
				"gas":"0x100",
				"gasUsed":"0x20",
				"input":"0x1234",
				"output":"0x"
			}]
		}
	}`)

	got, err := Calls(raw)
	if err != nil {
		t.Fatalf("Calls: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Calls count = %d, want 2", len(got))
	}
	if got[0].Depth != 0 || got[1].Depth != 1 {
		t.Errorf("depths = %d, %d; want 0, 1", got[0].Depth, got[1].Depth)
	}
	if got[0].Value.Cmp(big.NewInt(10)) != 0 {
		t.Errorf("root value = %s, want 10", got[0].Value)
	}
}
