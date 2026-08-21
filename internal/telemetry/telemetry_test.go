package telemetry

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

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
