package smartcache

import (
	"crypto/rand"
	"encoding/binary"
	"time"
)

// Clock is the source of the current time for a Manager's caches. The caches use it to time loader calls.
// Inject a fake Clock in tests to control the time that loader latency is measured against.
type Clock interface {
	Now() time.Time
}

// RandomSource is the source of randomness for TTL jitter. Float64 returns a value in [0.0, 1.0).
// Inject a fixed RandomSource in tests to make jittered TTLs deterministic.
type RandomSource interface {
	Float64() float64
}

// SystemClock is the default Clock. It reads the wall clock.
type SystemClock struct{}

// Now returns the current wall-clock time.
func (SystemClock) Now() time.Time { return time.Now() }

// cryptoRandom is the default RandomSource. It draws from the operating system's secure random source.
type cryptoRandom struct{}

// Float64 returns a value in [0.0, 1.0) built from the top 53 bits of 8 random bytes. crypto/rand.Read never
// returns an error and always fills the buffer.
func (cryptoRandom) Float64() float64 {
	var b [8]byte
	rand.Read(b[:])
	return float64(binary.BigEndian.Uint64(b[:])>>11) / (1 << 53)
}
