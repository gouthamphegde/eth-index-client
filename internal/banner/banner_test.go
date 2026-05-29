package banner_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gouthamphegde/eth-index-client/internal/banner"
)

func TestPrint(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		version string
		want    []string
	}{
		{
			name:    "includes version and project footer",
			version: "v1.2.3",
			want: []string{
				"v1.2.3",
				"Real-time Ethereum Blockchain Indexer",
				"github.com/gouthamphegde/eth-index-client",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			banner.Print(&buf, tt.version)

			got := buf.String()
			for _, substr := range tt.want {
				if !strings.Contains(got, substr) {
					t.Errorf("Print output missing %q", substr)
				}
			}
		})
	}
}
