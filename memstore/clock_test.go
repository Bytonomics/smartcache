package memstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// manualClock is a smartcache.Clock that moves only when Advance is called, so a test can pass an Entry's expiry
// without sleeping.
type manualClock struct{ now time.Time }

// Now returns the current fake time.
func (c *manualClock) Now() time.Time { return c.now }

// Advance moves the fake time forward by d.
func (c *manualClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

// visibleFromReadErr reports whether a read found its Entry. A miss is not an error, and any other error is returned.
func visibleFromReadErr(err error) (bool, error) {
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, smartcache.ErrStoreMiss):
		return false, nil
	default:
		return false, err
	}
}

// aliasGroupOf returns the Alias group of s under the namespace "user", in the Colocated mode.
func aliasGroupOf(s smartcache.CacheStore) (smartcache.AliasOps, error) {
	acs, ok := s.(smartcache.AliasCacheStore)
	if !ok {
		return nil, errors.New("memstore must implement smartcache.AliasCacheStore")
	}
	return acs.AliasGroup("user", smartcache.AliasColocated), nil
}

// TestR18_MemstoreExpiresEntriesByItsClock verifies that a memstore expires an Entry by its Clock, without any
// sleep. Each probe reads the Entry through one call path. The Entry is visible before its TTL and gone after it.
func TestR18_MemstoreExpiresEntriesByItsClock(t *testing.T) {
	const ttl = time.Minute
	probes := []struct {
		name  string
		write func(ctx context.Context, s smartcache.CacheStore) error
		probe func(ctx context.Context, s smartcache.CacheStore) (bool, error)
	}{
		{
			name: "Get",
			write: func(ctx context.Context, s smartcache.CacheStore) error {
				return s.Set(ctx, "k", []byte("v"), ttl)
			},
			probe: func(ctx context.Context, s smartcache.CacheStore) (bool, error) {
				_, err := s.Get(ctx, "k")
				return visibleFromReadErr(err)
			},
		},
		{
			name: "Exists",
			write: func(ctx context.Context, s smartcache.CacheStore) error {
				return s.Set(ctx, "k", []byte("v"), ttl)
			},
			probe: func(ctx context.Context, s smartcache.CacheStore) (bool, error) {
				return s.Exists(ctx, "k")
			},
		},
		{
			name: "DeleteByPrefix count",
			write: func(ctx context.Context, s smartcache.CacheStore) error {
				return s.Set(ctx, "k", []byte("v"), ttl)
			},
			probe: func(ctx context.Context, s smartcache.CacheStore) (bool, error) {
				pc, ok := s.(smartcache.PrefixCacheStore)
				if !ok {
					return false, errors.New("memstore must implement smartcache.PrefixCacheStore")
				}
				removed, err := pc.DeleteByPrefix(ctx, "k")
				return removed > 0, err
			},
		},
		{
			name: "Alias group read",
			write: func(ctx context.Context, s smartcache.CacheStore) error {
				ops, err := aliasGroupOf(s)
				if err != nil {
					return err
				}
				return ops.SetValue(ctx, "5", []byte("V5"), ttl)
			},
			probe: func(ctx context.Context, s smartcache.CacheStore) (bool, error) {
				ops, err := aliasGroupOf(s)
				if err != nil {
					return false, err
				}
				_, err = ops.GetValue(ctx, "5")
				return visibleFromReadErr(err)
			},
		},
	}
	phases := []struct {
		name        string
		elapsed     time.Duration
		wantVisible bool
	}{
		{name: "before the TTL", elapsed: ttl - time.Second, wantVisible: true},
		{name: "after the TTL", elapsed: ttl + time.Second, wantVisible: false},
	}
	for i := range probes {
		p := &probes[i]
		for j := range phases {
			ph := &phases[j]
			t.Run(p.name+" "+ph.name, func(t *testing.T) {
				ctx := context.Background()
				clock := &manualClock{now: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)}
				s := memstore.New(memstore.WithClock(clock))
				if err := p.write(ctx, s); err != nil {
					t.Fatalf("write: %v", err)
				}
				clock.Advance(ph.elapsed)
				visible, err := p.probe(ctx, s)
				if err != nil {
					t.Fatalf("probe: %v", err)
				}
				if visible != ph.wantVisible {
					t.Errorf("entry visible = %v, want %v", visible, ph.wantVisible)
				}
			})
		}
	}
}

// TestR18_MemstoreDefaultClock_ExpiresByWallClock verifies that a memstore built without WithClock expires an Entry
// by the wall clock: the Entry is visible at once and gone after its TTL has really passed.
func TestR18_MemstoreDefaultClock_ExpiresByWallClock(t *testing.T) {
	const ttl = 50 * time.Millisecond
	ctx := context.Background()
	s := memstore.New()
	if err := s.Set(ctx, "k", []byte("v"), ttl); err != nil {
		t.Fatalf("Set: %v", err)
	}
	visible, err := visibleFromReadErr(readErr(s.Get(ctx, "k")))
	if err != nil || !visible {
		t.Fatalf("Entry right after Set: visible=%v err=%v, want visible", visible, err)
	}
	time.Sleep(2 * ttl)
	visible, err = visibleFromReadErr(readErr(s.Get(ctx, "k")))
	if err != nil || visible {
		t.Errorf("Entry after the TTL: visible=%v err=%v, want gone", visible, err)
	}
}

// readErr drops the value of a Store read and keeps its error.
func readErr(_ []byte, err error) error { return err }

// recoverPanic runs fn and returns the value it panics with, or nil when fn returns normally.
func recoverPanic(fn func()) (rec any) {
	defer func() { rec = recover() }()
	fn()
	return nil
}

// TestR18_MemstoreWithClock_NilPanics verifies that memstore.WithClock panics with ErrNilClock for a nil Clock, and
// does not panic for a real one.
func TestR18_MemstoreWithClock_NilPanics(t *testing.T) {
	tests := []struct {
		name      string
		clock     smartcache.Clock
		wantPanic bool
	}{
		{name: "nil Clock panics with ErrNilClock", clock: nil, wantPanic: true},
		{name: "non-nil Clock does not panic", clock: &manualClock{}, wantPanic: false},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			rec := recoverPanic(func() { memstore.WithClock(tc.clock) })
			if !tc.wantPanic {
				if rec != nil {
					t.Errorf("panic = %v, want none", rec)
				}
				return
			}
			panicErr, isErr := rec.(error)
			if !isErr || !errors.Is(panicErr, smartcache.ErrNilClock) {
				t.Errorf("panic = %v, want smartcache.ErrNilClock", rec)
			}
		})
	}
}
