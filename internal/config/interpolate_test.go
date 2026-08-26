package config

import "testing"

func TestInterpolate(t *testing.T) {
	tests := []struct {
		name string
		in   string
		env  map[string]string
		want string
	}{
		{
			name: "set variable",
			in:   "${FOO_INTERP_TEST}",
			env:  map[string]string{"FOO_INTERP_TEST": "bar"},
			want: "bar",
		},
		{
			name: "set beats fallback",
			in:   "${ETH_INDEX_HTTP_ADDR_INTERP_TEST:-:8080}",
			env:  map[string]string{"ETH_INDEX_HTTP_ADDR_INTERP_TEST": ":9090"},
			want: ":9090",
		},
		{
			name: "literal prefix and suffix",
			in:   "postgres://${DB_HOST_INTERP_TEST}/db",
			env:  map[string]string{"DB_HOST_INTERP_TEST": "localhost"},
			want: "postgres://localhost/db",
		},
		{
			name: "no placeholders",
			in:   "https://rpc.example",
			want: "https://rpc.example",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if got := interpolate(tc.in); got != tc.want {
				t.Errorf("interpolate(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestInterpolateUnsetWithoutFallback(t *testing.T) {
	const key = "ETH_INDEX_TEST_UNSET_NO_FALLBACK_ZZZ"
	if got := interpolate("${" + key + "}"); got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

func TestInterpolateFallbackWhenUnset(t *testing.T) {
	const key = "ETH_INDEX_TEST_UNSET_HTTP_ADDR_ZZZ"
	in := "${" + key + ":-:8080}"
	if got := interpolate(in); got != ":8080" {
		t.Errorf("interpolate(%q) = %q, want :8080", in, got)
	}
}

func TestInterpolateEmptyFallback(t *testing.T) {
	const key = "ETH_INDEX_TEST_EMPTY_FALLBACK_ZZZ"
	if got := interpolate("${" + key + ":-}"); got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

func TestHasFallback(t *testing.T) {
	if !hasFallback("${A:-b}") {
		t.Error("expected hasFallback true for ${A:-b}")
	}
	if !hasFallback("${A:-}") {
		t.Error("expected hasFallback true for ${A:-}")
	}
	if hasFallback("${A}") {
		t.Error("expected hasFallback false for ${A}")
	}
}
