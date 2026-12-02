package smartcache_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// TestR5_TTLContract_JitterRules checks the TTL passed to CacheStore.Set. Jitter is fixed at fraction 0.5 with random
// value 0.5, so a jittered one-minute TTL is 45s exactly.
func TestR5_TTLContract_JitterRules(t *testing.T) {
	tests := []struct {
		name          string
		ttl           time.Duration
		allowInfinite bool
		negativeTTL   time.Duration
		get           bool
		want          time.Duration
	}{
		{name: "AllowInfinite keeps a positive TTL", ttl: time.Minute, allowInfinite: true, want: time.Minute},
		{name: "positive TTL is jittered without AllowInfinite", ttl: time.Minute, want: 45 * time.Second},
		{name: "negative marker is jittered with AllowInfinite", allowInfinite: true, negativeTTL: time.Minute, get: true, want: 45 * time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := &captureStore{CacheStore: memstore.New()}
			mgr, err := smartcache.NewManager(store, smartcache.WithDefaultJitterFraction(0.5),
				smartcache.WithRandomSource(randomFunc(func() float64 { return 0.5 })))
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			c, err := smartcache.Register[sample](mgr, "ttl", &smartcache.EntityOptions{TTL: ptr(tc.ttl), AllowInfinite: ptr(tc.allowInfinite), NegativeTTL: ptr(tc.negativeTTL)})
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			if tc.get {
				_, _, err = c.GetByKey(ctx, "k", func(context.Context) (*sample, error) { return nil, smartcache.ErrNotFound })
			} else {
				err = c.SetByKey(ctx, "k", &sample{N: 1})
			}
			if err != nil && !errors.Is(err, smartcache.ErrNotFound) {
				t.Fatalf("write: %v", err)
			}
			if got := store.lastTTL(); got != tc.want {
				t.Errorf("Set TTL = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestTTLContract_GetManyJittersEachKey checks that GetManyByKey draws one jitter value per key, in key order.
func TestTTLContract_GetManyJittersEachKey(t *testing.T) {
	values := []float64{0, 0.5, 0.25}
	next := 0
	random := randomFunc(func() float64 { next++; return values[next-1] })
	ctx := context.Background()
	store := &captureStore{CacheStore: memstore.New()}
	mgr, err := smartcache.NewManager(store, smartcache.WithDefaultJitterFraction(0.5), smartcache.WithRandomSource(random))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[sample](mgr, "many", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	load := func(_ context.Context, missing []string) (map[string]*sample, error) {
		out := make(map[string]*sample, len(missing))
		for _, k := range missing {
			out[k] = &sample{N: 1}
		}
		return out, nil
	}
	if _, err := c.GetManyByKey(ctx, []string{"k1", "k2", "k3"}, load); err != nil {
		t.Fatalf("GetManyByKey: %v", err)
	}
	want := []time.Duration{time.Minute, 45 * time.Second, 52*time.Second + 500*time.Millisecond}
	if len(store.setTTLs) != len(want) {
		t.Fatalf("Set calls = %d, want %d", len(store.setTTLs), len(want))
	}
	for i := range want {
		if store.setTTLs[i] != want[i] {
			t.Errorf("key %d TTL = %v, want %v", i, store.setTTLs[i], want[i])
		}
	}
}
