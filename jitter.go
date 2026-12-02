package smartcache

import (
	"time"
)

// defaultJitterFraction is the fraction of the base TTL that jitter may shave
// off when a cache does not override it. 0.10 => an effective TTL in
// [0.9*base, base].
const defaultJitterFraction = 0.10

// applyJitter returns a downward-jittered TTL: base - random.Float64()*fraction*base.
// It returns base unchanged when base <= 0 (infinite/none) or fraction <= 0
// (jitter disabled). The result is always in [(1-fraction)*base, base] and is
// never negative, since random.Float64() is in [0,1) and fraction is in [0,1).
func applyJitter(base time.Duration, fraction float64, random RandomSource) time.Duration {
	if base <= 0 || fraction <= 0 {
		return base
	}
	delta := time.Duration(random.Float64() * fraction * float64(base))
	return base - delta
}
