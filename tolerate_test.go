package smartcache_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// tolManager builds a manager over store. When tolerate is true, the manager is built with WithTolerateCacheFailures.
func tolManager(t *testing.T, store smartcache.CacheStore, tolerate bool) *smartcache.Manager {
	t.Helper()
	var opts []smartcache.ManagerOption
	if tolerate {
		opts = append(opts, smartcache.WithTolerateCacheFailures(ignoreCacheFailure))
	}
	mgr, err := smartcache.NewManager(store, opts...)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return mgr
}

// TestR2_TolerateCacheFailures_ManagerOption verifies the manager option: without it a cache-layer failure is
// returned as ErrCacheFailed, and with it the failure is tolerated.
func TestR2_TolerateCacheFailures_ManagerOption(t *testing.T) {
	cause := errors.New("forced cache failure")
	tests := []struct {
		name         string
		tolerate     bool
		wantTolerate bool
	}{
		{name: "option not given: not tolerated", tolerate: false, wantTolerate: false},
		{name: "option given: tolerated", tolerate: true, wantTolerate: true},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			store := faultStore{CacheStore: memstore.New(), setErr: cause}
			mgr := tolManager(t, store, tc.tolerate)
			c, err := smartcache.Register[sample](mgr, "tol", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			_, outcome, err := c.PutByKey(context.Background(), "k", func(context.Context) (*sample, error) {
				return &sample{N: 1}, nil
			})
			if outcome != smartcache.WrittenNotCached {
				t.Errorf("outcome = %v, want WrittenNotCached in both modes", outcome)
			}
			if tc.wantTolerate {
				checkErr(t, err, &errContract{nilErr: true})
				return
			}
			checkErr(t, err, &errContract{is: []error{smartcache.ErrCacheFailed, cause}})
		})
	}
}

// tolCase is one method under test in the tolerance matrix. kind is "cache" (a cache-layer failure that is
// returned by default and tolerated when the Manager tolerates cache failures), "notfound" (a loader not-found plus a
// cache failure: exactly ErrNotFound when tolerated), "callback" (a Callback error or argument error, identical in both
// modes), or "ok" (no error in either mode).
type tolCase struct {
	name string
	kind string
	// cause is the cache-layer cause for "cache" and "notfound" rows, and the Callback or argument error for "callback".
	cause error
	// run performs the call with the given tolerance. It returns the outcome and the error.
	run func(t *testing.T, tolerate bool) (smartcache.Outcome, error)
}

// TestR13_TolerateCacheFailures_Matrix runs every kind of failure through each method in both tolerance modes.
// Cache-layer failures are returned as ErrCacheFailed by default and tolerated (nil) when set, with the Outcome
// unchanged in both modes. Callback and argument errors are identical in both modes and never match ErrCacheFailed.
func TestR13_TolerateCacheFailures_Matrix(t *testing.T) {
	cause := errors.New("forced cache failure")
	callbackErr := errors.New("forced source of truth failure")
	wrappedNF := fmt.Errorf("repo: %w", smartcache.ErrNotFound)
	wrappedCallbackErr := fmt.Errorf("repo: %w", callbackErr)
	email := smartcache.AliasRef{Field: "email", Value: "a1@x.com"}
	user := func() *aliasUser { return &aliasUser{ID: "app-1::u1", Name: "Ada", Email: "a1@x.com"} }
	plain := func(t *testing.T, store smartcache.CacheStore, tolerate bool, negTTL bool) *smartcache.Cache[sample] {
		t.Helper()
		eo := &smartcache.EntityOptions{TTL: ptr(time.Minute)}
		if negTTL {
			eo.NegativeTTL = ptr(time.Minute)
		}
		c, err := smartcache.Register[sample](tolManager(t, store, tolerate), "m", eo)
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		return c
	}
	plainUser := func(t *testing.T, store smartcache.CacheStore, tolerate bool) *smartcache.Cache[aliasUser] {
		t.Helper()
		c, err := smartcache.Register[aliasUser](tolManager(t, store, tolerate), "mu", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		return c
	}
	alias := func(t *testing.T, store smartcache.AliasCacheStore, tolerate bool) *smartcache.Cache[aliasUser] {
		t.Helper()
		mgr := tolManager(t, store, tolerate)
		c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, "ma", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
		if err != nil {
			t.Fatalf("RegisterAliasGroup: %v", err)
		}
		return c
	}
	deleter := func(err error) smartcache.Deleter {
		return func(context.Context) error { return err }
	}
	writer := func(err error) func(context.Context) (*sample, error) {
		return func(context.Context) (*sample, error) {
			if err != nil {
				return nil, err
			}
			return &sample{N: 1}, nil
		}
	}
	cases := []tolCase{
		{name: "GetByKey read failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), getErr: cause}, tol, false)
			_, o, err := c.GetByKey(context.Background(), "k", func(context.Context) (*sample, error) { return &sample{N: 1}, nil })
			return o, err
		}},
		{name: "GetByKey not found: the source of truth answer wins over a failed negative write", kind: "notfound", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), setErr: cause}, tol, true)
			_, o, err := c.GetByKey(context.Background(), "k", func(context.Context) (*sample, error) { return nil, smartcache.ErrNotFound })
			return o, err
		}},
		{name: "GetByKey loader error", kind: "callback", cause: callbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, memstore.New(), tol, false)
			_, o, err := c.GetByKey(context.Background(), "k", func(context.Context) (*sample, error) { return nil, callbackErr })
			return o, err
		}},
		{name: "GetByKey wrapped not found with a failed read", kind: "callback", cause: wrappedNF, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), getErr: cause}, tol, false)
			_, o, err := c.GetByKey(context.Background(), "k", func(context.Context) (*sample, error) { return nil, wrappedNF })
			return o, err
		}},
		{name: "GetByKey wrapped Callback error with a failed write", kind: "callback", cause: wrappedCallbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), setErr: cause}, tol, false)
			_, o, err := c.GetByKey(context.Background(), "k", func(context.Context) (*sample, error) { return nil, wrappedCallbackErr })
			return o, err
		}},
		{name: "GetByAlias wrapped not found with a failed read", kind: "callback", cause: wrappedNF, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := alias(t, faultAliasStore{AliasCacheStore: delMemAliasStore(t), getErr: cause}, tol)
			_, o, err := c.GetByAlias(context.Background(), email, func(context.Context) (*aliasUser, error) { return nil, wrappedNF })
			return o, err
		}},
		{name: "GetByAlias wrapped Callback error with a failed write", kind: "callback", cause: wrappedCallbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := alias(t, faultAliasStore{AliasCacheStore: delMemAliasStore(t), putErr: cause}, tol)
			_, o, err := c.GetByAlias(context.Background(), email, func(context.Context) (*aliasUser, error) { return nil, wrappedCallbackErr })
			return o, err
		}},
		{name: "PutByKey wrapped Callback error with a failed write", kind: "callback", cause: wrappedCallbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), setErr: cause}, tol, false)
			_, o, err := c.PutByKey(context.Background(), "k", func(context.Context) (*sample, error) { return nil, wrappedCallbackErr })
			return o, err
		}},
		{name: "DeleteByKey wrapped Callback error with a failed eviction", kind: "callback", cause: wrappedCallbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), delErr: cause}, tol, false)
			return c.DeleteByKey(context.Background(), "k", deleter(wrappedCallbackErr))
		}},
		{name: "GetByKey success", kind: "ok", run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, memstore.New(), tol, false)
			_, o, err := c.GetByKey(context.Background(), "k", func(context.Context) (*sample, error) { return &sample{N: 1}, nil })
			return o, err
		}},
		{name: "GetByAlias write failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := alias(t, faultAliasStore{AliasCacheStore: delMemAliasStore(t), putErr: cause}, tol)
			_, o, err := c.GetByAlias(context.Background(), email, func(context.Context) (*aliasUser, error) { return user(), nil })
			return o, err
		}},
		{name: "GetManyByKey per-key read failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), getErr: cause}, tol, false)
			_, err := c.GetManyByKey(context.Background(), []string{"k"}, func(_ context.Context, m []string) (map[string]*sample, error) {
				return map[string]*sample{"k": {N: 1}}, nil
			})
			return smartcache.Loaded, err
		}},
		{name: "GetManyByKey loadMissing error", kind: "wrappedcallback", cause: callbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, memstore.New(), tol, false)
			_, err := c.GetManyByKey(context.Background(), []string{"k"}, func(context.Context, []string) (map[string]*sample, error) {
				return nil, callbackErr
			})
			return smartcache.Loaded, err
		}},
		{name: "PutByKey write failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), setErr: cause}, tol, false)
			_, o, err := c.PutByKey(context.Background(), "k", writer(nil))
			return o, err
		}},
		{name: "PutByKey writer error", kind: "callback", cause: callbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, memstore.New(), tol, false)
			_, o, err := c.PutByKey(context.Background(), "k", writer(callbackErr))
			return o, err
		}},
		{name: "Put underivable key", kind: "cache", cause: smartcache.ErrNotUniqueKeyed, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plainUser(t, memstore.New(), tol)
			_, o, err := c.Put(context.Background(), func(context.Context) (*aliasUser, error) { return &aliasUser{}, nil })
			return o, err
		}},
		{name: "PutAliased writer error", kind: "callback", cause: callbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := alias(t, delMemAliasStore(t), tol)
			_, o, err := c.PutAliased(context.Background(), "app-1::u1", email, func(context.Context) (*aliasUser, error) { return nil, callbackErr })
			return o, err
		}},
		{name: "PutAliased write failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := alias(t, faultAliasStore{AliasCacheStore: delMemAliasStore(t), putErr: cause}, tol)
			_, o, err := c.PutAliased(context.Background(), "app-1::u1", email, func(context.Context) (*aliasUser, error) { return user(), nil })
			return o, err
		}},
		{name: "SetByKey write failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plainUser(t, faultStore{CacheStore: memstore.New(), setErr: cause}, tol)
			return smartcache.Written, c.SetByKey(context.Background(), "app-1::u1", user())
		}},
		{name: "Set write failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plainUser(t, faultStore{CacheStore: memstore.New(), setErr: cause}, tol)
			return smartcache.Written, c.Set(context.Background(), user())
		}},
		{name: "SetAliased write failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := alias(t, faultAliasStore{AliasCacheStore: delMemAliasStore(t), putErr: cause}, tol)
			return smartcache.Written, c.SetAliased(context.Background(), "app-1::u1", email, user())
		}},
		{name: "Set nil value", kind: "callback", cause: smartcache.ErrNilValue, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plainUser(t, memstore.New(), tol)
			return smartcache.Written, c.Set(context.Background(), nil)
		}},
		{name: "DeleteByKey eviction failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), delErr: cause}, tol, false)
			o, err := c.DeleteByKey(context.Background(), "k", deleter(nil))
			return o, err
		}},
		{name: "DeleteByKey deleter error", kind: "callback", cause: callbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, memstore.New(), tol, false)
			return c.DeleteByKey(context.Background(), "k", deleter(callbackErr))
		}},
		{name: "Delete eviction failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plainUser(t, faultStore{CacheStore: memstore.New(), delErr: cause}, tol)
			return c.Delete(context.Background(), user(), deleter(nil))
		}},
		{name: "DeleteManyByKey eviction failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), delErr: cause}, tol, false)
			return c.DeleteManyByKey(context.Background(), func(context.Context) ([]string, error) { return []string{"k"}, nil })
		}},
		{name: "DeleteByAlias eviction failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := alias(t, faultAliasStore{AliasCacheStore: delMemAliasStore(t), evictErr: cause}, tol)
			return c.DeleteByAlias(context.Background(), email, deleter(nil))
		}},
		{name: "DeleteByKeyPrefix prefix eviction failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, evictPrefixFailingStore{CacheStore: memstore.New(), err: cause}, tol, false)
			_, o, err := c.DeleteByKeyPrefix(context.Background(), "app-1::", deleter(nil))
			return o, err
		}},
		{name: "DeleteByKeyPrefix deleter error", kind: "callback", cause: callbackErr, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, memstore.New(), tol, false)
			_, o, err := c.DeleteByKeyPrefix(context.Background(), "app-1::", deleter(callbackErr))
			return o, err
		}},
		{name: "EvictByKey delete failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), delErr: cause}, tol, false)
			return smartcache.Loaded, c.EvictByKey(context.Background(), "k")
		}},
		{name: "EvictManyByKey delete failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, faultStore{CacheStore: memstore.New(), delErr: cause}, tol, false)
			return smartcache.Loaded, c.EvictManyByKey(context.Background(), "k")
		}},
		{name: "Evict delete failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plainUser(t, faultStore{CacheStore: memstore.New(), delErr: cause}, tol)
			return smartcache.Loaded, c.Evict(context.Background(), user())
		}},
		{name: "EvictByAlias delete failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := alias(t, faultAliasStore{AliasCacheStore: delMemAliasStore(t), evictErr: cause}, tol)
			return smartcache.Loaded, c.EvictByAlias(context.Background(), email)
		}},
		{name: "EvictByKeyPrefix store failure", kind: "cache", cause: cause, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, evictPrefixFailingStore{CacheStore: memstore.New(), err: cause}, tol, false)
			_, err := c.EvictByKeyPrefix(context.Background(), "app-1::")
			return smartcache.Loaded, err
		}},
		{name: "EvictByKeyPrefix empty prefix", kind: "callback", cause: smartcache.ErrEmptyKeyPrefix, run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, memstore.New(), tol, false)
			_, err := c.EvictByKeyPrefix(context.Background(), "")
			return smartcache.Loaded, err
		}},
		{name: "success", kind: "ok", run: func(t *testing.T, tol bool) (smartcache.Outcome, error) {
			c := plain(t, memstore.New(), tol, false)
			return smartcache.Loaded, c.EvictByKey(context.Background(), "k")
		}},
	}
	for i := range cases {
		tc := &cases[i]
		t.Run(tc.name, func(t *testing.T) {
			outDefault, errDefault := tc.run(t, false)
			outTolerated, errTolerated := tc.run(t, true)
			if outDefault != outTolerated {
				t.Errorf("outcome differs by mode: default %v, tolerated %v; the outcome must not change", outDefault, outTolerated)
			}
			switch tc.kind {
			case "cache":
				checkErr(t, errDefault, &errContract{is: []error{smartcache.ErrCacheFailed, tc.cause}})
				checkErr(t, errTolerated, &errContract{nilErr: true})
			case "notfound":
				// The source of truth answer wins: the loader's not-found is returned exactly, in both modes.
				checkErr(t, errDefault, &errContract{same: smartcache.ErrNotFound, not: []error{smartcache.ErrCacheFailed}})
				checkErr(t, errTolerated, &errContract{same: smartcache.ErrNotFound, not: []error{smartcache.ErrCacheFailed}})
			case "wrappedcallback":
				// The Callback error is returned with added context (wrapped with %w), in both modes.
				checkErr(t, errDefault, &errContract{is: []error{tc.cause}, not: []error{smartcache.ErrCacheFailed}})
				checkErr(t, errTolerated, &errContract{is: []error{tc.cause}, not: []error{smartcache.ErrCacheFailed}})
			case "callback":
				// A Callback error or argument error is returned exactly as the Callback returned it, in both modes.
				checkErr(t, errDefault, &errContract{same: tc.cause, not: []error{smartcache.ErrCacheFailed}})
				checkErr(t, errTolerated, &errContract{same: tc.cause, not: []error{smartcache.ErrCacheFailed}})
			case "ok":
				checkErr(t, errDefault, &errContract{nilErr: true})
				checkErr(t, errTolerated, &errContract{nilErr: true})
			}
		})
	}
}
