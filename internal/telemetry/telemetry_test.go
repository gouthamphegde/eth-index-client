package telemetry

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

func TestSetupDisabledReturnsUsableLogger(t *testing.T) {
	logger, shutdown, err := Setup(context.Background(), Config{})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if logger == nil {
		t.Fatal("Setup logger = nil")
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

func TestTraceContextHandlerAddsCorrelationIDs(t *testing.T) {
	var output bytes.Buffer
	handler := traceContextHandler{next: slog.NewJSONHandler(&output, nil)}
	logger := slog.New(handler)
	spanContext := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1},
		SpanID:  trace.SpanID{2},
	})
	ctx := trace.ContextWithSpanContext(context.Background(), spanContext)

	logger.InfoContext(ctx, "correlated")

	for _, want := range []string{
		`"trace_id":"01000000000000000000000000000000"`,
		`"span_id":"0200000000000000"`,
	} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("log = %q, want substring %q", output.String(), want)
		}
	}
}

func TestSetupExportsAllSignals(t *testing.T) {
	var (
		mu       sync.Mutex
		requests = map[string]int{}
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", server.URL)

	logger, shutdown, err := Setup(context.Background(), Config{
		Enabled:        true,
		ServiceVersion: "test",
		ChainName:      "ethereum",
		ChainID:        1,
	})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}

	ctx, span := otel.Tracer("telemetry-test").Start(context.Background(), "test-span")
	logger.InfoContext(ctx, "test log")
	counter, err := otel.Meter("telemetry-test").Int64Counter("test.counter")
	if err != nil {
		t.Fatalf("create counter: %v", err)
	}
	counter.Add(ctx, 1)
	span.End()

	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{"/v1/logs", "/v1/metrics", "/v1/traces"} {
		if requests[path] == 0 {
			t.Errorf("requests[%q] = 0, want at least one export; all requests = %v", path, requests)
		}
	}
}
