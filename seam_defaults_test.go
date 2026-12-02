package smartcache_test

import (
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// TestR16_NewManager_ClockDefaultsToSystemClock verifies that a Manager built without WithClock times Loader calls
// with SystemClock, and that WithClock replaces that default.
func TestR16_NewManager_ClockDefaultsToSystemClock(t *testing.T) {
	custom := &steppingClock{now: time.Unix(0, 0), step: time.Second}
	tests := []struct {
		name string
		opts []smartcache.ManagerOption
		want smartcache.Clock
	}{
		{name: "no option keeps SystemClock", opts: nil, want: smartcache.SystemClock{}},
		{name: "WithClock replaces the default", opts: []smartcache.ManagerOption{smartcache.WithClock(custom)}, want: custom},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			m, err := smartcache.NewManager(memstore.New(), tc.opts...)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			if got := smartcache.ManagerClockForTest(m); got != tc.want {
				t.Errorf("Manager clock = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// TestR17_NewManager_RandomSourceDefault verifies that a Manager built without WithRandomSource draws every Jitter
// from a source that stays in [0.0, 1.0) and varies, and that WithRandomSource replaces that default.
func TestR17_NewManager_RandomSourceDefault(t *testing.T) {
	const draws = 1000
	fixed := randomFunc(func() float64 { return 0.25 })
	tests := []struct {
		name      string
		opts      []smartcache.ManagerOption
		wantFixed bool
	}{
		{name: "no option keeps the default source", opts: nil, wantFixed: false},
		{name: "WithRandomSource replaces the default", opts: []smartcache.ManagerOption{smartcache.WithRandomSource(fixed)}, wantFixed: true},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			m, err := smartcache.NewManager(memstore.New(), tc.opts...)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			src := smartcache.ManagerRandomSourceForTest(m)
			first := src.Float64()
			varied := false
			for range draws {
				v := src.Float64()
				if v < 0 || v >= 1 {
					t.Fatalf("draw %v is outside [0.0, 1.0)", v)
				}
				if v != first {
					varied = true
				}
			}
			if tc.wantFixed && (varied || first != 0.25) {
				t.Errorf("injected source: first=%v varied=%v, want constant 0.25", first, varied)
			}
			if !tc.wantFixed && !varied {
				t.Errorf("default source returned %v for every draw, want varying values", first)
			}
		})
	}
}

// TestR18_SystemClock_ReadsWallClock verifies that SystemClock returns the wall-clock time.
func TestR18_SystemClock_ReadsWallClock(t *testing.T) {
	before := time.Now()
	got := smartcache.SystemClock{}.Now()
	after := time.Now()
	if got.Before(before) || got.After(after) {
		t.Errorf("SystemClock.Now() = %v, want between %v and %v", got, before, after)
	}
}
