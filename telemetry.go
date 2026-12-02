package smartcache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	"google.golang.org/grpc"
)

// OTLPConfig configures the optional OpenTelemetry OTLP metric exporter on a
// Manager (via WithOTLP). Every field is an optional pointer; a nil field falls
// back to its documented default. URL is required — WithOTLP returns an error if
// it is nil.
type OTLPConfig struct {
	// URL is the OTLP gRPC endpoint as host:port (e.g. "localhost:4317"). Required.
	URL *string
	// FlushInterval is how often the background PeriodicReader exports. Default 15s.
	FlushInterval *time.Duration
	// Timeout bounds a single export. Default 10s.
	Timeout *time.Duration
	// Insecure uses plaintext gRPC when true. Default false.
	Insecure *bool
	// ServiceName becomes the resource service.name attribute. Default "smartcache".
	ServiceName *string
	// Headers are sent as gRPC metadata with every export, for example an API key. A nil or empty map sends none. Default none.
	Headers map[string]string
	// ResourceAttributes are added to the OTLP resource next to service.name, for example cluster or environment. A nil or empty map adds none. The key service.name is reserved: set it with ServiceName. Default none.
	ResourceAttributes map[string]string
}

// OTLPOption customizes the exporter connection that WithOTLP builds. Without an option the
// exporter keeps its defaults: the connection uses the otlpmetricgrpc exporter's own dial settings,
// with TLS credentials unless OTLPConfig.Insecure is true.
type OTLPOption func(*otlpSettings)

// otlpSettings holds what OTLPOption values set. A nil dialOptions means the exporter defaults.
type otlpSettings struct {
	dialOptions []grpc.DialOption
}

// WithDialOptions sets the gRPC dial options of the exporter connection, for example
// grpc.WithContextDialer to route the connection through a VPN or an overlay network.
//
// The options are passed to the exporter after its own defaults, so they take precedence over any
// default they conflict with (otlpmetricgrpc.WithDialOption). The TLS or plaintext choice stays
// with OTLPConfig.Insecure. Without this option the exporter's defaults apply.
func WithDialOptions(opts ...grpc.DialOption) OTLPOption {
	return func(s *otlpSettings) { s.dialOptions = append([]grpc.DialOption(nil), opts...) }
}

// resolvedOTLP is OTLPConfig with all defaults applied.
type resolvedOTLP struct {
	endpoint           string
	flushInterval      time.Duration
	timeout            time.Duration
	insecure           bool
	serviceName        string
	headers            map[string]string
	resourceAttributes map[string]string
	dialOptions        []grpc.DialOption
}

// resourceServiceNameKey is the resource attribute that ServiceName sets.
const resourceServiceNameKey = "service.name"

// resolveOTLP validates cfg, applies opts and fills defaults. It returns an error when URL is nil.
func resolveOTLP(cfg OTLPConfig, opts ...OTLPOption) (*resolvedOTLP, error) {
	if cfg.URL == nil {
		return nil, errors.New("smartcache: WithOTLP requires a non-nil URL")
	}
	r := &resolvedOTLP{
		endpoint:      *cfg.URL,
		flushInterval: 15 * time.Second,
		timeout:       10 * time.Second,
		insecure:      false,
		serviceName:   "smartcache",
	}
	if cfg.FlushInterval != nil {
		r.flushInterval = *cfg.FlushInterval
	}
	if cfg.Timeout != nil {
		r.timeout = *cfg.Timeout
	}
	if cfg.Insecure != nil {
		r.insecure = *cfg.Insecure
	}
	if cfg.ServiceName != nil {
		r.serviceName = *cfg.ServiceName
	}
	// Copy the headers so later changes to the caller's map do not reach the exporter.
	if len(cfg.Headers) > 0 {
		r.headers = make(map[string]string, len(cfg.Headers))
	}
	for key, value := range cfg.Headers {
		if key == "" {
			return nil, errors.New("smartcache: WithOTLP header key must not be empty")
		}
		r.headers[key] = value
	}
	// Copy the resource attributes for the same reason as the headers.
	if len(cfg.ResourceAttributes) > 0 {
		r.resourceAttributes = make(map[string]string, len(cfg.ResourceAttributes))
	}
	for key, value := range cfg.ResourceAttributes {
		if key == "" {
			return nil, errors.New("smartcache: WithOTLP resource attribute key must not be empty")
		}
		if key == resourceServiceNameKey {
			return nil, errors.New("smartcache: WithOTLP resource attribute key service.name is reserved, use ServiceName")
		}
		r.resourceAttributes[key] = value
	}
	settings := &otlpSettings{}
	for _, opt := range opts {
		opt(settings)
	}
	r.dialOptions = settings.dialOptions
	return r, nil
}

// newMeterProvider builds an OTLP gRPC exporter + PeriodicReader + MeterProvider
// from r. The PeriodicReader owns the background flush goroutine that exports
// every r.flushInterval (fire-and-forget); MeterProvider.Shutdown flushes the
// final batch and stops it.
func newMeterProvider(ctx context.Context, r *resolvedOTLP) (*sdkmetric.MeterProvider, error) {
	opts := []otlpmetricgrpc.Option{
		otlpmetricgrpc.WithEndpoint(r.endpoint),
		otlpmetricgrpc.WithTimeout(r.timeout),
	}
	if r.insecure {
		opts = append(opts, otlpmetricgrpc.WithInsecure())
	}
	if len(r.headers) > 0 {
		opts = append(opts, otlpmetricgrpc.WithHeaders(r.headers))
	}
	if len(r.dialOptions) > 0 {
		opts = append(opts, otlpmetricgrpc.WithDialOption(r.dialOptions...))
	}
	exp, err := otlpmetricgrpc.New(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("smartcache: otlp metric exporter: %w", err)
	}
	reader := sdkmetric.NewPeriodicReader(exp, sdkmetric.WithInterval(r.flushInterval))
	attrs := make([]attribute.KeyValue, 0, len(r.resourceAttributes)+1)
	attrs = append(attrs, attribute.String(resourceServiceNameKey, r.serviceName))
	for key, value := range r.resourceAttributes {
		attrs = append(attrs, attribute.String(key, value))
	}
	res := resource.NewSchemaless(attrs...)
	return sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(reader),
		sdkmetric.WithResource(res),
	), nil
}

// cacheMetrics is one registered cache's instrument set. A nil *cacheMetrics is a
// valid "telemetry disabled" value: every record method returns immediately on a
// nil receiver.
type cacheMetrics struct {
	hit               metric.Int64Counter
	loaded            metric.Int64Counter
	loadedNotCached   metric.Int64Counter
	negativeHit       metric.Int64Counter
	loadError         metric.Int64Counter
	loadShared        metric.Int64Counter
	written           metric.Int64Counter
	writtenNotCached  metric.Int64Counter
	deleted           metric.Int64Counter
	deletedNotEvicted metric.Int64Counter
	evict             metric.Int64Counter
	loadLatency       metric.Float64Histogram
}

// newCacheMetrics builds the instrument set for a cache named name. Callers
// must not invoke this with a nil meter — checking whether telemetry is
// enabled is the caller's responsibility (see Manager.Register), so this
// function never has a reason to return a nil value with a nil error.
// Instrument names are smartcache.<name>.<event>; there are NEVER any
// key-level attributes.
func newCacheMetrics(meter metric.Meter, name string) (*cacheMetrics, error) {
	m := &cacheMetrics{}
	var err error
	if m.hit, err = meter.Int64Counter("smartcache." + name + ".hit"); err != nil {
		return nil, err
	}
	if m.loaded, err = meter.Int64Counter("smartcache." + name + ".loaded"); err != nil {
		return nil, err
	}
	if m.loadedNotCached, err = meter.Int64Counter("smartcache." + name + ".loaded_not_cached"); err != nil {
		return nil, err
	}
	if m.negativeHit, err = meter.Int64Counter("smartcache." + name + ".negative_hit"); err != nil {
		return nil, err
	}
	if m.loadError, err = meter.Int64Counter("smartcache." + name + ".load_error"); err != nil {
		return nil, err
	}
	if m.loadShared, err = meter.Int64Counter("smartcache." + name + ".load_shared"); err != nil {
		return nil, err
	}
	if m.written, err = meter.Int64Counter("smartcache." + name + ".written"); err != nil {
		return nil, err
	}
	if m.writtenNotCached, err = meter.Int64Counter("smartcache." + name + ".written_not_cached"); err != nil {
		return nil, err
	}
	if m.deleted, err = meter.Int64Counter("smartcache." + name + ".deleted"); err != nil {
		return nil, err
	}
	if m.deletedNotEvicted, err = meter.Int64Counter("smartcache." + name + ".deleted_not_evicted"); err != nil {
		return nil, err
	}
	if m.evict, err = meter.Int64Counter("smartcache." + name + ".evict"); err != nil {
		return nil, err
	}
	if m.loadLatency, err = meter.Float64Histogram("smartcache."+name+".load_latency", metric.WithUnit("s")); err != nil {
		return nil, err
	}
	return m, nil
}

// recordOutcome increments the counter for o. Written/WrittenNotCached and the
// Get-side outcomes are all handled; it is nil-safe.
func (m *cacheMetrics) recordOutcome(ctx context.Context, o Outcome) {
	if m == nil {
		return
	}
	switch o {
	case Hit:
		m.hit.Add(ctx, 1)
	case Loaded:
		m.loaded.Add(ctx, 1)
	case LoadedNotCached:
		m.loadedNotCached.Add(ctx, 1)
	case NegativeHit:
		m.negativeHit.Add(ctx, 1)
	case Written:
		m.written.Add(ctx, 1)
	case WrittenNotCached:
		m.writtenNotCached.Add(ctx, 1)
	case Deleted:
		m.deleted.Add(ctx, 1)
	case DeletedNotEvicted:
		m.deletedNotEvicted.Add(ctx, 1)
	default:
	}
}

func (m *cacheMetrics) recordLoadError(ctx context.Context) {
	if m == nil {
		return
	}
	m.loadError.Add(ctx, 1)
}

// recordLoadShared counts one caller whose load was shared with at least one other concurrent caller.
func (m *cacheMetrics) recordLoadShared(ctx context.Context) {
	if m == nil {
		return
	}
	m.loadShared.Add(ctx, 1)
}

func (m *cacheMetrics) recordLoadLatencySeconds(ctx context.Context, s float64) {
	if m == nil {
		return
	}
	m.loadLatency.Record(ctx, s)
}

func (m *cacheMetrics) recordEvict(ctx context.Context, n int64) {
	if m == nil {
		return
	}
	m.evict.Add(ctx, n)
}
