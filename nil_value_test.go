package smartcache_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// nilWatchCodec is the JSON codec. It records whether it was ever asked to encode a nil *sample.
type nilWatchCodec struct{ sawNil *bool }

// Marshal records a nil *sample and then encodes v as JSON.
func (c nilWatchCodec) Marshal(v any) ([]byte, error) {
	if p, ok := v.(*sample); ok && p == nil {
		*c.sawNil = true
	}
	return json.Marshal(v)
}

// Unmarshal decodes b as JSON.
func (c nilWatchCodec) Unmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// TestR3_SetByKey_NilValue_RejectedBeforeCodec verifies that a nil value is an argument error, in both modes: the
// codec never sees it, nothing is cached, and the next read goes to the loader.
func TestR3_SetByKey_NilValue_RejectedBeforeCodec(t *testing.T) {
	tests := []struct {
		name string
		opts []smartcache.ManagerOption
	}{
		{name: "default mode"},
		{name: "tolerate mode", opts: []smartcache.ManagerOption{smartcache.WithTolerateCacheFailures(ignoreCacheFailure)}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var sawNil bool
			mgr, err := smartcache.NewManager(memstore.New(), tc.opts...)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			c, err := smartcache.Register[sample](mgr, "nil-set", &smartcache.EntityOptions{
				TTL:   ptr(time.Minute),
				Codec: nilWatchCodec{sawNil: &sawNil},
			})
			if err != nil {
				t.Fatalf("Register: %v", err)
			}

			setErr := c.SetByKey(ctx, "k", nil)
			if !errors.Is(setErr, smartcache.ErrNilValue) {
				t.Errorf("SetByKey(nil) error = %v, want ErrNilValue", setErr)
			}
			if errors.Is(setErr, smartcache.ErrCacheFailed) {
				t.Errorf("SetByKey(nil) error %q must not match ErrCacheFailed: it is an argument error", setErr)
			}
			if sawNil {
				t.Error("the codec was asked to encode a nil value")
			}

			var loads int
			got, outcome, getErr := c.GetByKey(ctx, "k", func(context.Context) (*sample, error) {
				loads++
				return &sample{N: 7}, nil
			})
			if getErr != nil || outcome != smartcache.Loaded || loads != 1 || got == nil || got.N != 7 {
				t.Errorf("GetByKey after SetByKey(nil) = (%v, %v, %v) with %d loads, want a Loaded value from one load", got, outcome, getErr, loads)
			}
		})
	}
}

// TestMetrics_Get_ConcurrentColdLoads_CountsSharedLoads verifies the load_shared counter: every caller whose
// load was shared with another concurrent caller counts once, and a lone caller counts nothing.
func TestMetrics_Get_ConcurrentColdLoads_CountsSharedLoads(t *testing.T) {
	tests := []struct {
		name    string
		callers int
		want    int64
	}{
		{name: "20 concurrent callers share one load", callers: 20, want: 20},
		{name: "a single caller shares nothing", callers: 1, want: 0},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			reader, metricsOpt := newTestMeter()
			mgr, err := smartcache.NewManager(memstore.New(), metricsOpt)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			c, err := smartcache.Register[sample](mgr, "m-shared", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			loader := func(context.Context) (*sample, error) {
				time.Sleep(20 * time.Millisecond)
				return &sample{N: 1}, nil
			}

			var wg sync.WaitGroup
			for range tc.callers {
				wg.Go(func() {
					if _, _, getErr := c.GetByKey(context.Background(), "same", loader); getErr != nil {
						t.Errorf("GetByKey: %v", getErr)
					}
				})
			}
			wg.Wait()

			if got := counterValue(t, reader, "smartcache.m-shared.load_shared"); got != tc.want {
				t.Errorf("load_shared counter = %d, want %d", got, tc.want)
			}
		})
	}
}

// managerModes lists the two error-reporting modes every nil-value rule must hold in.
func managerModes() []struct {
	name string
	opts []smartcache.ManagerOption
} {
	return []struct {
		name string
		opts []smartcache.ManagerOption
	}{
		{name: "default mode"},
		{name: "tolerate mode", opts: []smartcache.ManagerOption{smartcache.WithTolerateCacheFailures(ignoreCacheFailure)}},
	}
}

// TestS11_GetByKey_LoaderReturnsNilValue_ErrNilValue verifies that a loader returning (nil, nil) is a contract
// violation: the caller gets ErrNilValue (not ErrNotFound, not ErrCacheFailed), and nothing is cached, not even
// a negative marker.
func TestS11_GetByKey_LoaderReturnsNilValue_ErrNilValue(t *testing.T) {
	for _, mode := range managerModes() {
		t.Run(mode.name, func(t *testing.T) {
			ctx := context.Background()
			mgr, err := smartcache.NewManager(memstore.New(), mode.opts...)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			c, err := smartcache.Register[sample](mgr, "nil-load", &smartcache.EntityOptions{TTL: ptr(time.Minute), NegativeTTL: ptr(time.Minute)})
			if err != nil {
				t.Fatalf("Register: %v", err)
			}

			got, _, getErr := c.GetByKey(ctx, "k", func(context.Context) (*sample, error) { return nil, nil })
			if got != nil {
				t.Errorf("value = %v, want nil", got)
			}
			if !errors.Is(getErr, smartcache.ErrNilValue) {
				t.Errorf("error = %v, want ErrNilValue", getErr)
			}
			if errors.Is(getErr, smartcache.ErrNotFound) || errors.Is(getErr, smartcache.ErrCacheFailed) {
				t.Errorf("error %q must match neither ErrNotFound nor ErrCacheFailed", getErr)
			}

			var loads int
			got, outcome, getErr := c.GetByKey(ctx, "k", func(context.Context) (*sample, error) {
				loads++
				return &sample{N: 7}, nil
			})
			if getErr != nil || outcome != smartcache.Loaded || loads != 1 || got == nil || got.N != 7 {
				t.Errorf("GetByKey after the nil load = (%v, %v, %v) with %d loads, want a Loaded value from one load (nothing cached)", got, outcome, getErr, loads)
			}
		})
	}
}

// TestR3_GetManyByKey_LoadedNilValue verifies that a nil map entry returned by loadMissing is a contract violation
// that returns ErrNilValue and caches nothing, while an absent key or a nil map is a normal not-found answer.
func TestR3_GetManyByKey_LoadedNilValue(t *testing.T) {
	tests := []struct {
		name    string
		loaded  map[string]*sample
		wantErr error
	}{
		{name: "nil entry for a requested key", loaded: map[string]*sample{"a": {N: 1}, "b": nil}, wantErr: smartcache.ErrNilValue},
		{name: "only a nil entry", loaded: map[string]*sample{"a": nil}, wantErr: smartcache.ErrNilValue},
		{name: "absent keys are not found, not an error", loaded: map[string]*sample{"a": {N: 1}}},
		{name: "a nil map is not an error", loaded: nil},
	}
	for _, mode := range managerModes() {
		for i := range tests {
			tc := &tests[i]
			t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
				checkGetManyLoaded(t, mode.opts, tc.loaded, tc.wantErr)
			})
		}
	}
}

// checkGetManyLoaded runs GetManyByKey for keys a and b with a loadMissing that returns loaded, and asserts the
// outcome. A nil wantErr requires success. Otherwise the error must match wantErr (and not ErrCacheFailed), the
// result must be nil, and nothing may be cached, so a second call asks for both keys again.
func checkGetManyLoaded(t *testing.T, opts []smartcache.ManagerOption, loaded map[string]*sample, wantErr error) {
	t.Helper()
	ctx := context.Background()
	mgr, err := smartcache.NewManager(memstore.New(), opts...)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[sample](mgr, "nil-many", &smartcache.EntityOptions{TTL: ptr(time.Minute), NegativeTTL: ptr(time.Minute)})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	out, getErr := c.GetManyByKey(ctx, []string{"a", "b"}, func(context.Context, []string) (map[string]*sample, error) {
		return loaded, nil
	})
	if wantErr == nil {
		if getErr != nil {
			t.Errorf("error = %v, want nil", getErr)
		}
		return
	}
	if !errors.Is(getErr, wantErr) || errors.Is(getErr, smartcache.ErrCacheFailed) {
		t.Errorf("error = %v, want %v and not ErrCacheFailed", getErr, wantErr)
	}
	if out != nil {
		t.Errorf("result = %v, want nil on a contract error", out)
	}

	var asked []string
	_, secondErr := c.GetManyByKey(ctx, []string{"a", "b"}, func(_ context.Context, missing []string) (map[string]*sample, error) {
		asked = append(asked, missing...)
		return map[string]*sample{"a": {N: 1}, "b": {N: 2}}, nil
	})
	if secondErr != nil || len(asked) != 2 {
		t.Errorf("second GetManyByKey: err=%v asked=%v, want both keys asked again (nothing cached)", secondErr, asked)
	}
}

// TestGetByAlias_LoaderReturnsNilValue_ErrNilValue verifies the alias read path follows the same rule as GetByKey.
func TestGetByAlias_LoaderReturnsNilValue_ErrNilValue(t *testing.T) {
	c := newAliasCache(t, smartcache.AliasColocated)
	alias := smartcache.AliasRef{Field: "email", Value: "a@x.io"}

	got, _, err := c.GetByAlias(context.Background(), alias, func(context.Context) (*aliasUser, error) { return nil, nil })
	if got != nil {
		t.Errorf("value = %v, want nil", got)
	}
	if !errors.Is(err, smartcache.ErrNilValue) {
		t.Errorf("error = %v, want ErrNilValue", err)
	}
	if errors.Is(err, smartcache.ErrNotFound) || errors.Is(err, smartcache.ErrCacheFailed) {
		t.Errorf("error %q must match neither ErrNotFound nor ErrCacheFailed", err)
	}
}
