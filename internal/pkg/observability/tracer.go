package observability

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.25.0"
	"go.opentelemetry.io/otel/trace"
)

// TracerOptions configures the tracer provider.
type TracerOptions struct {
	// Endpoint is the OTLP/HTTP endpoint (e.g. "localhost:4318"). When empty,
	// the provider is a no-op so the app runs without a collector.
	Endpoint string
	// ServiceName identifies the process in traces.
	ServiceName string
	// SampleRatio is a [0,1] trace sample ratio. 1.0 = all.
	SampleRatio float64
}

// SetupTracer builds an OTLP-exporting tracer provider, registers it as the
// global tracer, and returns a shutdown function the caller must invoke at
// process exit. When opts.Endpoint is empty it installs a no-op provider and
// returns a no-op shutdown.
func SetupTracer(ctx context.Context, opts TracerOptions) (shutdown func(context.Context) error, err error) {
	if opts.ServiceName == "" {
		opts.ServiceName = "aiforge"
	}
	if opts.Endpoint == "" {
		// No collector configured: install a no-op provider so otel API calls
		// are safe and cheap. Still set a text-map propagator for consistency.
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
			propagation.TraceContext{}, propagation.Baggage{}))
		return func(context.Context) error { return nil }, nil
	}

	exporter, err := otlptracehttp.New(ctx,
		otlptracehttp.WithEndpoint(opts.Endpoint),
		otlptracehttp.WithInsecure(),
	)
	if err != nil {
		return nil, fmt.Errorf("otel: create otlp exporter: %w", err)
	}

	res, err := resource.Merge(
		resource.Default(),
		// Schemaless: resource.Default() carries the SDK's own schema URL, and
		// merging a different pinned semconv schema URL fails at startup.
		resource.NewSchemaless(semconv.ServiceName(opts.ServiceName)),
	)
	if err != nil {
		return nil, fmt.Errorf("otel: build resource: %w", err)
	}

	sampler := sdktrace.TraceIDRatioBased(clamp01(opts.SampleRatio))
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter, sdktrace.WithBatchTimeout(2*time.Second)),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sampler)),
	)

	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))

	return func(c context.Context) error {
		if err := tp.Shutdown(c); err != nil && !errors.Is(err, context.Canceled) {
			return fmt.Errorf("otel: shutdown: %w", err)
		}
		return nil
	}, nil
}

func clamp01(r float64) float64 {
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}

// StartSpan opens a span on the global tracer with string attributes and
// returns the span context plus an end function. Modules use this instead of
// importing the OTel SDK directly (this package is the single SDK import
// point). With the no-op provider installed it costs nothing.
func StartSpan(ctx context.Context, name string, attrs map[string]string) (context.Context, func()) {
	kvs := make([]attribute.KeyValue, 0, len(attrs))
	for k, v := range attrs {
		kvs = append(kvs, attribute.String(k, v))
	}
	spanCtx, span := otel.Tracer("aiforge").Start(ctx, name, trace.WithAttributes(kvs...))
	return spanCtx, func() { span.End() }
}
