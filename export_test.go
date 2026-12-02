package smartcache

import (
	"go.opentelemetry.io/otel/metric"
)

// NegativeMarkerForTest returns the byte string GetByKey stores for a cached not-found, so a test can build a
// codec whose output equals it.
func NegativeMarkerForTest() []byte { return negativeMarker }

// WithMeterProviderForTest injects a MeterProvider (e.g. one backed by an
// sdkmetric.ManualReader) so metric-emission tests can Collect and assert without
// a live OTLP collector. The argument must be both a metric.MeterProvider and a
// shutdownFlusher — *sdkmetric.MeterProvider is.
func WithMeterProviderForTest(mp interface {
	metric.MeterProvider
	shutdownFlusher
}) ManagerOption {
	return func(m *Manager) error {
		m.meter = mp.Meter("github.com/Bytonomics/smartcache")
		m.meterProvider = mp
		return nil
	}
}

// ManagerClockForTest returns the Clock that m hands to its Caches.
func ManagerClockForTest(m *Manager) Clock { return m.clock }

// ManagerRandomSourceForTest returns the RandomSource that m hands to its Caches.
func ManagerRandomSourceForTest(m *Manager) RandomSource { return m.random }

// MetricsDisabledForTest reports whether c holds no metrics handle, which is the state of a Cache registered
// without a meter. Every Metric record call is a no-op on such a Cache.
func MetricsDisabledForTest[T any](c *Cache[T]) bool { return c.metrics == nil }
