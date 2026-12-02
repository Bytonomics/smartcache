package smartcache_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// TestR5_Jitter_DownwardWithinBounds: with the random source fixed at 0.5, fraction 0.10,
// base TTL 100s => effective 100 - 0.5*0.10*100 = 95s captured at the Set call.
func TestR5_Jitter_DownwardWithinBounds(t *testing.T) {
	cs := &captureStore{CacheStore: memstore.New()}
	mgr, err := smartcache.NewManager(cs, smartcache.WithRandomSource(randomFunc(func() float64 { return 0.5 })))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[sample](mgr, "j", &smartcache.EntityOptions{TTL: ptr(100 * time.Second)})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, _, err := c.GetByKey(context.Background(), "k", func(ctx context.Context) (*sample, error) {
		return &sample{N: 1}, nil
	}); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got := cs.lastTTL(); got != 95*time.Second {
		t.Errorf("jittered positive TTL: got %v, want 95s", got)
	}
}

// TestJitter_ZeroFractionDisables: fraction 0 => TTL is the raw base, unchanged.
func TestJitter_ZeroFractionDisables(t *testing.T) {
	cs := &captureStore{CacheStore: memstore.New()}
	mgr, err := smartcache.NewManager(cs, smartcache.WithRandomSource(randomFunc(func() float64 { return 0.5 })))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[sample](mgr, "j", &smartcache.EntityOptions{
		TTL:            ptr(100 * time.Second),
		JitterFraction: ptr(0.0),
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, _, err := c.GetByKey(context.Background(), "k", func(ctx context.Context) (*sample, error) {
		return &sample{N: 1}, nil
	}); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got := cs.lastTTL(); got != 100*time.Second {
		t.Errorf("disabled jitter TTL: got %v, want 100s", got)
	}
}

// TestJitter_AppliedToNegativeTTL: negative-marker Set is jittered too. base 200s,
// fraction 0.10, rand 0.5 => 200 - 10 = 190s.
func TestJitter_AppliedToNegativeTTL(t *testing.T) {
	cs := &captureStore{CacheStore: memstore.New()}
	mgr, err := smartcache.NewManager(cs, smartcache.WithRandomSource(randomFunc(func() float64 { return 0.5 })))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[sample](mgr, "j", &smartcache.EntityOptions{
		TTL:         ptr(100 * time.Second),
		NegativeTTL: ptr(200 * time.Second),
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, _, err := c.GetByKey(context.Background(), "missing", func(ctx context.Context) (*sample, error) {
		return nil, smartcache.ErrNotFound
	}); err == nil {
		t.Fatal("Get: expected ErrNotFound")
	}
	if got := cs.lastTTL(); got != 190*time.Second {
		t.Errorf("jittered negative TTL: got %v, want 190s", got)
	}
}

// TestJitter_SkippedWhenAllowInfinite: AllowInfinite + TTL 0 => positive Set TTL
// is 0 (no expiry), jitter never applied.
func TestJitter_SkippedWhenAllowInfinite(t *testing.T) {
	cs := &captureStore{CacheStore: memstore.New()}
	mgr, err := smartcache.NewManager(cs, smartcache.WithRandomSource(randomFunc(func() float64 { return 0.5 })))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[sample](mgr, "j", &smartcache.EntityOptions{
		TTL:           ptr(time.Duration(0)),
		AllowInfinite: ptr(true),
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, _, err := c.GetByKey(context.Background(), "k", func(ctx context.Context) (*sample, error) {
		return &sample{N: 1}, nil
	}); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got := cs.lastTTL(); got != 0 {
		t.Errorf("AllowInfinite positive TTL: got %v, want 0", got)
	}
}

// TestR17_WithRandomSource_NilIsRejected verifies that WithRandomSource rejects a nil RandomSource with
// ErrNilRandomSource and accepts a real one.
func TestR17_WithRandomSource_NilIsRejected(t *testing.T) {
	tests := []struct {
		name    string
		random  smartcache.RandomSource
		wantErr error
	}{
		{name: "nil RandomSource returns ErrNilRandomSource", random: nil, wantErr: smartcache.ErrNilRandomSource},
		{name: "non-nil RandomSource is accepted", random: randomFunc(func() float64 { return 0.5 })},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			_, err := smartcache.NewManager(memstore.New(), smartcache.WithRandomSource(tc.random))
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("NewManager error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// TestR17_CacheDrawsJitterFromManagerRandomSource verifies that a Cache draws its Jitter from the RandomSource of
// its Manager: the positive TTL handed to the Store is base - draw*fraction*base.
func TestR17_CacheDrawsJitterFromManagerRandomSource(t *testing.T) {
	const (
		base     = 100 * time.Second
		fraction = 0.10
	)
	tests := []struct {
		name string
		draw float64
	}{
		{name: "draw 0.0 leaves the TTL whole", draw: 0.0},
		{name: "draw 0.5 shortens the TTL by half the Jitter", draw: 0.5},
		{name: "draw 0.999 shortens the TTL by nearly the whole Jitter", draw: 0.999},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			cs := &captureStore{CacheStore: memstore.New()}
			mgr, err := smartcache.NewManager(cs, smartcache.WithRandomSource(randomFunc(func() float64 { return tc.draw })))
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			c, err := smartcache.Register[sample](mgr, "j", &smartcache.EntityOptions{
				TTL:            ptr(base),
				JitterFraction: ptr(fraction),
			})
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			if _, _, err := c.GetByKey(context.Background(), "k", func(ctx context.Context) (*sample, error) {
				return &sample{N: 1}, nil
			}); err != nil {
				t.Fatalf("Get: %v", err)
			}
			// The same operations as applyJitter, in the same order, so the expected duration is exact.
			want := base - time.Duration(tc.draw*fraction*float64(base))
			if got := cs.lastTTL(); got != want {
				t.Errorf("jittered positive TTL: got %v, want %v", got, want)
			}
		})
	}
}
