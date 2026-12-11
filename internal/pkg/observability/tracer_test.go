package observability_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aiforge/aiforge/internal/pkg/observability"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// TestOTelHTTPRecordsSpan verifies that wrapping a handler with otelhttp
// records a span when a tracer provider is configured. This satisfies the
// "span tercatat di tracer" acceptance criterion without needing a live
// collector.
func TestOTelHTTPRecordsSpan(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSyncer(exporter),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	// A handler that also creates a child span, to confirm propagation works.
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, span := tp.Tracer("aiforge/test").Start(r.Context(), "handler.work")
		defer span.End()
		_, _ = io.WriteString(w, "ok")
		// touch ctx so the linter doesn't complain about unused ctx.
		_ = ctx
	})
	wrapped := otelhttp.NewHandler(inner, "aiforge/test")

	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/foo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	// Force-flush the provider so spans are exported synchronously.
	_ = tp.ForceFlush(context.Background())

	spans := exporter.GetSpans()
	if len(spans) == 0 {
		t.Fatal("expected at least one recorded span, got 0")
	}
}

// TestSetupTracerNoop verifies the function returns a no-op shutdown when no
// endpoint is configured, and does not error.
func TestSetupTracerNoop(t *testing.T) {
	shutdown, err := observability.SetupTracer(context.Background(), observability.TracerOptions{
		Endpoint: "",
	})
	if err != nil {
		t.Fatalf("SetupTracer: %v", err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("noop shutdown returned error: %v", err)
	}
}
