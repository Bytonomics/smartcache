package smartcache_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
)

// TestNegativeCache_AliasReadsWriteNoMarker checks how often a not-found loader runs for each read method when
// NegativeTTL is set. GetByAlias never writes a marker, so its loader runs on every call.
func TestNegativeCache_AliasReadsWriteNoMarker(t *testing.T) {
	ref := smartcache.AliasRef{Field: "email", Value: "a@x.com"}
	tests := []struct {
		name      string
		read      func(ctx context.Context, c *smartcache.Cache[aliasUser], loader smartcache.Loader[aliasUser]) error
		wantLoads int
	}{
		{name: "GetByKey caches the marker", wantLoads: 1, read: func(ctx context.Context, c *smartcache.Cache[aliasUser], l smartcache.Loader[aliasUser]) error {
			_, _, err := c.GetByKey(ctx, "k", l)
			return err
		}},
		{name: "GetByAlias writes no marker", wantLoads: 2, read: func(ctx context.Context, c *smartcache.Cache[aliasUser], l smartcache.Loader[aliasUser]) error {
			_, _, err := c.GetByAlias(ctx, ref, l)
			return err
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newMemAliasCache(t, &smartcache.EntityOptions{TTL: ptr(time.Minute), NegativeTTL: ptr(time.Minute)})
			loads := 0
			loader := func(context.Context) (*aliasUser, error) { loads++; return nil, smartcache.ErrNotFound }
			for range 2 {
				if err := tc.read(ctx, c, loader); !errors.Is(err, smartcache.ErrNotFound) {
					t.Fatalf("read error = %v, want ErrNotFound", err)
				}
			}
			if loads != tc.wantLoads {
				t.Errorf("loader ran %d times, want %d", loads, tc.wantLoads)
			}
		})
	}
}

// TestNegativeCache_WriteReplacesMarker checks that a write under a key with a cached marker replaces the marker.
func TestNegativeCache_WriteReplacesMarker(t *testing.T) {
	tests := []struct {
		name  string
		write func(ctx context.Context, c *smartcache.Cache[sample]) error
	}{
		{name: "PutByKey", write: func(ctx context.Context, c *smartcache.Cache[sample]) error {
			_, _, err := c.PutByKey(ctx, "k", func(context.Context) (*sample, error) { return &sample{N: 5}, nil })
			return err
		}},
		{name: "SetByKey", write: func(ctx context.Context, c *smartcache.Cache[sample]) error {
			return c.SetByKey(ctx, "k", &sample{N: 5})
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newMemCache[sample](t, &smartcache.EntityOptions{TTL: ptr(time.Minute), NegativeTTL: ptr(time.Minute)})
			noLoad := func(context.Context) (*sample, error) { return nil, errors.New("loader ran") }
			if _, _, err := c.GetByKey(ctx, "k", func(context.Context) (*sample, error) { return nil, smartcache.ErrNotFound }); !errors.Is(err, smartcache.ErrNotFound) {
				t.Fatalf("first GetByKey error = %v, want ErrNotFound", err)
			}
			if _, outcome, err := c.GetByKey(ctx, "k", noLoad); outcome != smartcache.NegativeHit || !errors.Is(err, smartcache.ErrNotFound) {
				t.Fatalf("marker read = (%v, %v), want NegativeHit with ErrNotFound", outcome, err)
			}
			if err := tc.write(ctx, c); err != nil {
				t.Fatalf("write: %v", err)
			}
			got, outcome, err := c.GetByKey(ctx, "k", noLoad)
			if err != nil || outcome != smartcache.Hit || got == nil || got.N != 5 {
				t.Errorf("GetByKey after write = (%+v, %v, %v), want Hit with N=5", got, outcome, err)
			}
		})
	}
}
