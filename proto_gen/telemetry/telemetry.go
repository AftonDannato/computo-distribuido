package telemetry

import (
	"context"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

var propagator = propagation.TraceContext{}
var logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
var meter = otel.Meter("security-monitor")
var operations, _ = meter.Int64Counter("security_monitor_operations")
var duration, _ = meter.Float64Histogram("security_monitor_operation_duration", metric.WithUnit("s"))

func Init(ctx context.Context, service string) (func(), error) {
	if os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" ||
		os.Getenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT") == "" {
		return func() {}, nil
	}
	res := resource.NewSchemaless(attribute.String("service.name", service), attribute.String("service.instance.id", os.Getenv("HOSTNAME")))
	traces, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	metrics, err := otlpmetrichttp.New(ctx)
	if err != nil {
		_ = traces.Shutdown(ctx)
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithResource(res), sdktrace.WithBatcher(traces))
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(
		sdkmetric.NewPeriodicReader(metrics, sdkmetric.WithInterval(10*time.Second))))
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = tp.Shutdown(ctx)
		_ = mp.Shutdown(ctx)
	}, nil
}

func Track(ctx context.Context, kind trace.SpanKind, transport, operation string, run func(context.Context) error) error {
	ctx, span := otel.Tracer("security-monitor").Start(ctx, operation, trace.WithSpanKind(kind))
	defer span.End()
	start := time.Now()
	err := run(ctx)
	elapsed := time.Since(start).Seconds()
	outcome := "ok"
	if err != nil {
		outcome = "error"
		span.SetStatus(codes.Error, "operation failed")
	}
	attrs := metric.WithAttributes(attribute.String("transport", transport), attribute.String("operation", operation), attribute.String("outcome", outcome))
	operations.Add(ctx, 1, attrs)
	duration.Record(ctx, elapsed, attrs)
	if span.SpanContext().IsValid() {
		logger.InfoContext(ctx, "operation completed",
			"transport", transport, "operation", operation, "outcome", outcome,
			"duration_seconds", elapsed, "trace_id", span.SpanContext().TraceID().String(),
			"span_id", span.SpanContext().SpanID().String())
	}
	return err
}

func UnaryClient(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	return Track(ctx, trace.SpanKindClient, "grpc_client", method, func(ctx context.Context) error {
		fields := propagation.MapCarrier{}
		propagator.Inject(ctx, fields)
		for key, value := range fields {
			ctx = metadata.AppendToOutgoingContext(ctx, key, value)
		}
		return invoke(ctx, method, req, reply, cc, opts...)
	})
}

func UnaryServer(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (response any, err error) {
	md, _ := metadata.FromIncomingContext(ctx)
	ctx = Extract(ctx, func(key string) string {
		values := md.Get(key)
		if len(values) == 1 {
			return values[0]
		}
		return ""
	})
	err = Track(ctx, trace.SpanKindServer, "grpc_server", info.FullMethod, func(ctx context.Context) error {
		response, err = handler(ctx, req)
		return err
	})
	return response, err
}

func Inject(ctx context.Context, set func(key, value string)) {
	carrier := propagation.MapCarrier{}
	propagator.Inject(ctx, carrier)
	for key, value := range carrier {
		set(key, value)
	}
}

func Extract(ctx context.Context, get func(key string) string) context.Context {
	carrier := propagation.MapCarrier{}
	for _, key := range propagator.Fields() {
		if value := get(key); value != "" {
			carrier.Set(key, value)
		}
	}
	return propagator.Extract(ctx, carrier)
}
