package smartcache_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// delCountingDeleter returns a Deleter that counts its calls in *calls and returns err.
func delCountingDeleter(calls *int, err error) smartcache.Deleter {
	return func(context.Context) error {
		*calls++
		return err
	}
}

// delKeysDeleter returns a KeysDeleter that counts its calls in *calls and returns keys and err.
func delKeysDeleter(calls *int, keys []string, err error) smartcache.KeysDeleter {
	return func(context.Context) ([]string, error) {
		*calls++
		return keys, err
	}
}

// delSelectiveStore fails Delete for every key that ends with failSuffix and delegates every other key.
type delSelectiveStore struct {
	smartcache.CacheStore
	failSuffix string
}

// Delete fails for keys that end with failSuffix and delegates the rest to the embedded store.
func (s delSelectiveStore) Delete(ctx context.Context, key string) error {
	if strings.HasSuffix(key, s.failSuffix) {
		return errors.New("forced selective delete failure")
	}
	return s.CacheStore.Delete(ctx, key)
}

// deleteAssertErr fails unless got matches want. A nil want requires a nil got. Any other want must be the very
// same error value, which proves the error was returned unchanged.
func deleteAssertErr(t *testing.T, got, want error) {
	t.Helper()
	if errors.Is(want, smartcache.ErrCacheFailed) {
		// A cache failure wraps the real cause, so the message is not compared, only the sentinel.
		if !errors.Is(got, smartcache.ErrCacheFailed) {
			t.Errorf("error = %v, want a cache-layer failure (ErrCacheFailed)", got)
		}
		return
	}
	if errors.Is(want, smartcache.ErrNilCallback) {
		// A nil callback error wraps the argument and method names, so it is matched with errors.Is. The exact text is
		// checked in nil_callback_test.go.
		if !errors.Is(got, smartcache.ErrNilCallback) || errors.Is(got, smartcache.ErrCacheFailed) {
			t.Errorf("error = %v, want ErrNilCallback and not ErrCacheFailed", got)
		}
		return
	}
	if want == nil {
		if got != nil {
			t.Errorf("error = %v, want nil", got)
		}
		return
	}
	if !sameError(got, want) {
		t.Errorf("error = %v, want %v returned unchanged", got, want)
	}
}

// delAssertHit fails unless key is served from c without running a loader.
func delAssertHit(t *testing.T, c *smartcache.Cache[sample], key string) {
	t.Helper()
	if _, outcome, err := c.GetByKey(context.Background(), key, evictPrefixFailLoader(t)); err != nil || outcome != smartcache.Hit {
		t.Errorf("GetByKey(%q): outcome=%v err=%v, want Hit", key, outcome, err)
	}
}

// delAssertMiss fails unless key is absent from c: the loader must run once and the result is Loaded.
// It reloads key, so call it at most once per key.
func delAssertMiss(t *testing.T, c *smartcache.Cache[sample], key string) {
	t.Helper()
	var calls int
	if _, outcome, err := c.GetByKey(context.Background(), key, evictPrefixCountingLoader(&calls)); err != nil || outcome != smartcache.Loaded || calls != 1 {
		t.Errorf("GetByKey(%q): outcome=%v err=%v loader calls=%d, want Loaded via loader", key, outcome, err, calls)
	}
}

// delEmail builds an email alias reference.
func delEmail(email string) smartcache.AliasRef {
	return smartcache.AliasRef{Field: "email", Value: email}
}

// delAssertRefHit fails unless the record behind ref resolves from c without running a loader.
func delAssertRefHit(t *testing.T, c *smartcache.Cache[aliasUser], ref smartcache.AliasRef) {
	t.Helper()
	if _, outcome, err := c.GetByAlias(context.Background(), ref, failLoaderUser(t)); err != nil || outcome != smartcache.Hit {
		t.Errorf("GetByAlias(%s=%q): outcome=%v err=%v, want Hit", ref.Field, ref.Value, outcome, err)
	}
}

// delAssertRefMiss fails unless ref no longer resolves: the loader must run once and return ErrNotFound.
func delAssertRefMiss(t *testing.T, c *smartcache.Cache[aliasUser], ref smartcache.AliasRef) {
	t.Helper()
	var calls int
	loader := func(context.Context) (*aliasUser, error) {
		calls++
		return nil, smartcache.ErrNotFound
	}
	if _, _, err := c.GetByAlias(context.Background(), ref, loader); !errors.Is(err, smartcache.ErrNotFound) || calls != 1 {
		t.Errorf("GetByAlias(%s=%q): err=%v loader calls=%d, want ErrNotFound via loader", ref.Field, ref.Value, err, calls)
	}
}

// delAssertAliasHit fails unless the email alias resolves from c without running a loader.
func delAssertAliasHit(t *testing.T, c *smartcache.Cache[aliasUser], email string) {
	t.Helper()
	delAssertRefHit(t, c, delEmail(email))
}

// delAssertAliasMiss fails unless the email alias no longer resolves.
func delAssertAliasMiss(t *testing.T, c *smartcache.Cache[aliasUser], email string) {
	t.Helper()
	delAssertRefMiss(t, c, delEmail(email))
}

// delMemAliasStore returns a fresh in-memory store that implements AliasCacheStore.
func delMemAliasStore(t *testing.T) smartcache.AliasCacheStore {
	t.Helper()
	s, ok := memstore.New().(smartcache.AliasCacheStore)
	if !ok {
		t.Fatal("memstore must implement smartcache.AliasCacheStore")
	}
	return s
}

// delFailingEvictAliasStore is an AliasCacheStore whose AliasGroup returns ops that fail EvictByAlias.
type delFailingEvictAliasStore struct {
	smartcache.AliasCacheStore
}

// AliasGroup returns an AliasOps whose EvictByAlias always fails.
func (s delFailingEvictAliasStore) AliasGroup(namespace string, mode smartcache.AliasMode) smartcache.AliasOps {
	return delFailingEvictAliasOps{AliasOps: s.AliasCacheStore.AliasGroup(namespace, mode)}
}

// delFailingEvictAliasOps embeds AliasOps and overrides EvictByAlias to fail.
type delFailingEvictAliasOps struct {
	smartcache.AliasOps
}

// EvictByAlias always fails, so a delete that committed cannot evict its alias group.
func (o delFailingEvictAliasOps) EvictByAlias(context.Context, smartcache.AliasRef) error {
	return errors.New("forced alias eviction failure")
}

// delAssertNegativeRemoved caches a not-found marker for key, deletes key with DeleteByKey, then proves
// the marker is gone: the next read runs the loader again instead of returning NegativeHit.
func delAssertNegativeRemoved[T any](t *testing.T, c *smartcache.Cache[T], key string) {
	t.Helper()
	ctx := context.Background()
	var loads int
	notFound := func(context.Context) (*T, error) {
		loads++
		return nil, smartcache.ErrNotFound
	}
	if _, _, err := c.GetByKey(ctx, key, notFound); !errors.Is(err, smartcache.ErrNotFound) {
		t.Fatalf("seed GetByKey(%q): err = %v, want ErrNotFound", key, err)
	}
	if _, outcome, err := c.GetByKey(ctx, key, notFound); !errors.Is(err, smartcache.ErrNotFound) || outcome != smartcache.NegativeHit {
		t.Fatalf("precondition GetByKey(%q): outcome=%v err=%v, want NegativeHit", key, outcome, err)
	}
	outcome, err := c.DeleteByKey(ctx, key, func(context.Context) error { return nil })
	if outcome != smartcache.Deleted || err != nil {
		t.Fatalf("DeleteByKey(%q) = (%v, %v), want (Deleted, nil)", key, outcome, err)
	}
	before := loads
	if _, outcome, err := c.GetByKey(ctx, key, notFound); !errors.Is(err, smartcache.ErrNotFound) || outcome != smartcache.Loaded || loads != before+1 {
		t.Errorf("GetByKey(%q) after delete: outcome=%v err=%v loader runs=%d, want Loaded via loader", key, outcome, err, loads-before)
	}
}

// delNegativeAliasCache builds an alias-group cache with negative caching enabled in the given mode.
func delNegativeAliasCache(t *testing.T, mode smartcache.AliasMode) *smartcache.Cache[aliasUser] {
	t.Helper()
	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, "user-neg-delete", &smartcache.EntityOptions{
		TTL:         ptr(time.Minute),
		NegativeTTL: ptr(time.Minute),
		AliasMode:   ptr(mode),
	})
	if err != nil {
		t.Fatalf("RegisterAliasGroup: %v", err)
	}
	return c
}

// TestS6_DeleteByKey_PlainCache verifies the deleter-first contract of DeleteByKey on a plain cache: the
// deleter runs before any eviction, its error is returned unchanged with nothing evicted, and a failed
// eviction after a successful delete is reported as DeletedNotEvicted with a nil error.
func TestS6_DeleteByKey_PlainCache(t *testing.T) {
	errBoom := errors.New("forced deleter failure")
	tests := []struct {
		name        string
		store       smartcache.CacheStore
		nilDeleter  bool
		deleterErr  error
		wantOutcome smartcache.Outcome
		wantErr     error
		wantRuns    int
		wantEvicted bool
	}{
		{name: "deleter error keeps the entry", store: memstore.New(), deleterErr: errBoom, wantOutcome: smartcache.Deleted, wantErr: errBoom, wantRuns: 1},
		{name: "success evicts the entry", store: memstore.New(), wantOutcome: smartcache.Deleted, wantRuns: 1, wantEvicted: true},
		{name: "nil deleter is rejected and evicts nothing", store: memstore.New(), nilDeleter: true, wantOutcome: smartcache.Deleted, wantErr: smartcache.ErrNilCallback},
		{name: "eviction failure reports DeletedNotEvicted with ErrCacheFailed", store: failDeleteStore{CacheStore: memstore.New()}, wantOutcome: smartcache.DeletedNotEvicted, wantRuns: 1, wantErr: smartcache.ErrCacheFailed},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newEvictPrefixPlain(t, tc.store, "delete-key")
			evictPrefixSeed(t, c, "app-1::a")

			var calls int
			var deleter smartcache.Deleter
			if !tc.nilDeleter {
				deleter = delCountingDeleter(&calls, tc.deleterErr)
			}
			outcome, err := c.DeleteByKey(ctx, "app-1::a", deleter)
			if outcome != tc.wantOutcome {
				t.Errorf("DeleteByKey outcome = %v, want %v", outcome, tc.wantOutcome)
			}
			deleteAssertErr(t, err, tc.wantErr)
			if calls != tc.wantRuns {
				t.Errorf("deleter calls = %d, want %d", calls, tc.wantRuns)
			}
			if tc.wantEvicted {
				delAssertMiss(t, c, "app-1::a")
			} else {
				delAssertHit(t, c, "app-1::a")
			}
		})
	}
}

// TestDeleteByKey_AliasGroup_CascadesToAliases verifies that deleting by primary key removes the record
// and every alias pointer, in both alias modes.
func TestDeleteByKey_AliasGroup_CascadesToAliases(t *testing.T) {
	bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
		ctx := context.Background()
		seedAlias(t, c, "app-1::u1", "Ada", "a1@x.com")

		var calls int
		outcome, err := c.DeleteByKey(ctx, "app-1::u1", delCountingDeleter(&calls, nil))
		if outcome != smartcache.Deleted || err != nil || calls != 1 {
			t.Errorf("DeleteByKey = (%v, %v) after %d deleter calls, want (Deleted, nil) after 1", outcome, err, calls)
		}
		delAssertAliasMiss(t, c, "a1@x.com")
		if _, _, getErr := c.GetByKey(ctx, "app-1::u1", notFoundLoader); !errors.Is(getErr, smartcache.ErrNotFound) {
			t.Errorf("GetByKey(primary) after delete: err = %v, want ErrNotFound via loader", getErr)
		}
	})
}

// TestDeleteByKey_RemovesNegativeMarker verifies that DeleteByKey removes a cached not-found marker on
// a plain cache and on an alias-group cache in both modes.
func TestDeleteByKey_RemovesNegativeMarker(t *testing.T) {
	t.Run("Plain", func(t *testing.T) {
		mgr, err := smartcache.NewManager(memstore.New())
		if err != nil {
			t.Fatalf("NewManager: %v", err)
		}
		c, err := smartcache.Register[sample](mgr, "neg-delete", &smartcache.EntityOptions{
			TTL:         ptr(time.Minute),
			NegativeTTL: ptr(time.Minute),
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		delAssertNegativeRemoved(t, c, "app-1::missing")
	})
	t.Run("AliasGroup/Colocated", func(t *testing.T) {
		delAssertNegativeRemoved(t, delNegativeAliasCache(t, smartcache.AliasColocated), "app-1::missing")
	})
	t.Run("AliasGroup/Sharded", func(t *testing.T) {
		delAssertNegativeRemoved(t, delNegativeAliasCache(t, smartcache.AliasSharded), "app-1::missing")
	})
}

// TestR15_Delete_AliasGroup verifies that Delete derives the key from CacheUniqueKey, runs the
// deleter only after the key is derived, and cascades to the record's aliases.
func TestR15_Delete_AliasGroup(t *testing.T) {
	errBoom := errors.New("forced deleter failure")
	tests := []struct {
		name        string
		val         *aliasUser
		nilDeleter  bool
		deleterErr  error
		wantErr     error
		wantRuns    int
		wantEvicted bool
	}{
		{name: "derives key from CacheUniqueKey and evicts the record", val: &aliasUser{ID: "app-1::u1"}, wantRuns: 1, wantEvicted: true},
		{name: "deleter error keeps the record", val: &aliasUser{ID: "app-1::u1"}, deleterErr: errBoom, wantErr: errBoom, wantRuns: 1},
		{name: "nil value runs no deleter", val: nil, wantErr: smartcache.ErrNilValue},
		{name: "empty unique key runs no deleter", val: &aliasUser{ID: ""}, wantErr: smartcache.ErrNotUniqueKeyed},
		{name: "nil deleter is rejected", val: &aliasUser{ID: "app-1::u1"}, nilDeleter: true, wantErr: smartcache.ErrNilCallback},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
				ctx := context.Background()
				seedAlias(t, c, "app-1::u1", "Ada", "a1@x.com")

				var calls int
				var deleter smartcache.Deleter
				if !tc.nilDeleter {
					deleter = delCountingDeleter(&calls, tc.deleterErr)
				}
				outcome, err := c.Delete(ctx, tc.val, deleter)
				if outcome != smartcache.Deleted {
					t.Errorf("Delete outcome = %v, want Deleted", outcome)
				}
				deleteAssertErr(t, err, tc.wantErr)
				if calls != tc.wantRuns {
					t.Errorf("deleter calls = %d, want %d", calls, tc.wantRuns)
				}
				if tc.wantEvicted {
					delAssertAliasMiss(t, c, "a1@x.com")
				} else {
					delAssertAliasHit(t, c, "a1@x.com")
				}
			})
		})
	}
}

// TestR15_Delete_NotUniqueKeyed_RunsNoDeleter verifies that a type without CacheUniqueKey is rejected
// with ErrNotUniqueKeyed before the deleter runs, so a committed delete is never left unevicted.
func TestR15_Delete_NotUniqueKeyed_RunsNoDeleter(t *testing.T) {
	ctx := context.Background()
	c := newEvictPrefixPlain(t, memstore.New(), "delete-value-not-keyed")
	evictPrefixSeed(t, c, "app-1::a")

	var calls int
	outcome, err := c.Delete(ctx, &sample{N: 1}, delCountingDeleter(&calls, nil))
	if outcome != smartcache.Deleted {
		t.Errorf("Delete outcome = %v, want Deleted", outcome)
	}
	deleteAssertErr(t, err, smartcache.ErrNotUniqueKeyed)
	if calls != 0 {
		t.Errorf("deleter calls = %d, want 0", calls)
	}
	delAssertHit(t, c, "app-1::a")
}

// TestS6_DeleteManyByKey verifies that DeleteManyByKey evicts exactly the keys its deleter returns, that a
// deleter error evicts nothing even when keys came back, and that a partial eviction failure still
// evicts the other keys and reports DeletedNotEvicted with a nil error.
func TestS6_DeleteManyByKey(t *testing.T) {
	errBoom := errors.New("forced deleter failure")
	tests := []struct {
		name        string
		store       smartcache.CacheStore
		seed        []string
		keys        []string
		keysErr     error
		nilDeleter  bool
		wantOutcome smartcache.Outcome
		wantErr     error
		evicted     []string
		kept        []string
	}{
		{
			name:        "returned keys are evicted and others kept",
			store:       memstore.New(),
			seed:        []string{"app-1::a", "app-1::b", "app-1::c"},
			keys:        []string{"app-1::a", "app-1::c"},
			wantOutcome: smartcache.Deleted,
			evicted:     []string{"app-1::a", "app-1::c"},
			kept:        []string{"app-1::b"},
		},
		{
			name:        "deleter error ignores returned keys and evicts nothing",
			store:       memstore.New(),
			seed:        []string{"app-1::a", "app-1::b"},
			keys:        []string{"app-1::a"},
			keysErr:     errBoom,
			wantOutcome: smartcache.Deleted,
			wantErr:     errBoom,
			kept:        []string{"app-1::a", "app-1::b"},
		},
		{
			name:        "empty key list evicts nothing",
			store:       memstore.New(),
			seed:        []string{"app-1::a"},
			wantOutcome: smartcache.Deleted,
			kept:        []string{"app-1::a"},
		},
		{
			name:        "nil keys deleter is rejected and evicts nothing",
			store:       memstore.New(),
			seed:        []string{"app-1::a"},
			nilDeleter:  true,
			wantOutcome: smartcache.Deleted,
			wantErr:     smartcache.ErrNilCallback,
			kept:        []string{"app-1::a"},
		},
		{
			name:        "partial eviction failure evicts the others and reports DeletedNotEvicted",
			store:       delSelectiveStore{CacheStore: memstore.New(), failSuffix: "::bad"},
			seed:        []string{"app-1::ok-1", "app-1::bad", "app-1::ok-2"},
			keys:        []string{"app-1::ok-1", "app-1::bad", "app-1::ok-2"},
			wantOutcome: smartcache.DeletedNotEvicted,
			wantErr:     smartcache.ErrCacheFailed,
			evicted:     []string{"app-1::ok-1", "app-1::ok-2"},
			kept:        []string{"app-1::bad"},
		},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newEvictPrefixPlain(t, tc.store, "delete-many")
			evictPrefixSeed(t, c, tc.seed...)

			var calls int
			var keysDeleter smartcache.KeysDeleter
			if !tc.nilDeleter {
				keysDeleter = delKeysDeleter(&calls, tc.keys, tc.keysErr)
			}
			outcome, err := c.DeleteManyByKey(ctx, keysDeleter)
			if outcome != tc.wantOutcome {
				t.Errorf("DeleteManyByKey outcome = %v, want %v", outcome, tc.wantOutcome)
			}
			deleteAssertErr(t, err, tc.wantErr)
			if !tc.nilDeleter && calls != 1 {
				t.Errorf("keys deleter calls = %d, want 1", calls)
			}
			for _, key := range tc.evicted {
				delAssertMiss(t, c, key)
			}
			for _, key := range tc.kept {
				delAssertHit(t, c, key)
			}
		})
	}
}

// TestS9_DeleteByKeyPrefix_PlainCache verifies that DeleteByKeyPrefix runs the deleter, removes only the
// matching keys, returns the count, and reports DeletedNotEvicted with the partial count on a failed
// prefix eviction.
func TestS9_DeleteByKeyPrefix_PlainCache(t *testing.T) {
	errBoom := errors.New("forced deleter failure")
	errPrefix := errors.New("forced prefix eviction failure")
	seeds := []string{"app-1::a", "app-1::b", "app-2::a"}
	tests := []struct {
		name        string
		store       smartcache.CacheStore
		deleterErr  error
		wantN       int64
		wantOutcome smartcache.Outcome
		wantErr     error
		evicted     []string
		kept        []string
	}{
		{
			name:        "removes matching keys and returns the count",
			store:       memstore.New(),
			wantN:       2,
			wantOutcome: smartcache.Deleted,
			evicted:     []string{"app-1::a", "app-1::b"},
			kept:        []string{"app-2::a"},
		},
		{
			name:        "deleter error keeps every entry",
			store:       memstore.New(),
			deleterErr:  errBoom,
			wantOutcome: smartcache.Deleted,
			wantErr:     errBoom,
			kept:        seeds,
		},
		{
			name:        "partial eviction failure reports the count and DeletedNotEvicted",
			store:       evictPrefixFailingStore{CacheStore: memstore.New(), err: errPrefix},
			wantN:       3,
			wantOutcome: smartcache.DeletedNotEvicted,
			wantErr:     smartcache.ErrCacheFailed,
			kept:        seeds,
		},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newEvictPrefixPlain(t, tc.store, "delete-prefix")
			evictPrefixSeed(t, c, seeds...)

			var calls int
			n, outcome, err := c.DeleteByKeyPrefix(ctx, "app-1::", delCountingDeleter(&calls, tc.deleterErr))
			if n != tc.wantN || outcome != tc.wantOutcome {
				t.Errorf("DeleteByKeyPrefix = (%d, %v), want (%d, %v)", n, outcome, tc.wantN, tc.wantOutcome)
			}
			deleteAssertErr(t, err, tc.wantErr)
			if calls != 1 {
				t.Errorf("deleter calls = %d, want 1", calls)
			}
			for _, key := range tc.evicted {
				delAssertMiss(t, c, key)
			}
			for _, key := range tc.kept {
				delAssertHit(t, c, key)
			}
		})
	}
}

// TestDeleteByKeyPrefix_AliasGroup_RemovesMatchingRecords verifies that DeleteByKeyPrefix removes the
// matching alias-group records, and keeps the others, in both alias modes.
func TestDeleteByKeyPrefix_AliasGroup_RemovesMatchingRecords(t *testing.T) {
	errBoom := errors.New("forced deleter failure")
	tests := []struct {
		name       string
		deleterErr error
		wantN      int64
		wantErr    error
		evicted    []string
		kept       []string
	}{
		{name: "removes matching records", wantN: 1, evicted: []string{"a1@x.com"}, kept: []string{"a2@x.com"}},
		{name: "deleter error keeps every record", deleterErr: errBoom, wantErr: errBoom, kept: []string{"a1@x.com", "a2@x.com"}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
				ctx := context.Background()
				seedAlias(t, c, "app-1::u1", "Ada", "a1@x.com")
				seedAlias(t, c, "app-2::u1", "Bob", "a2@x.com")

				var calls int
				n, outcome, err := c.DeleteByKeyPrefix(ctx, "app-1::", delCountingDeleter(&calls, tc.deleterErr))
				if n != tc.wantN || outcome != smartcache.Deleted {
					t.Errorf("DeleteByKeyPrefix = (%d, %v), want (%d, Deleted)", n, outcome, tc.wantN)
				}
				deleteAssertErr(t, err, tc.wantErr)
				if calls != 1 {
					t.Errorf("deleter calls = %d, want 1", calls)
				}
				for _, email := range tc.evicted {
					delAssertAliasMiss(t, c, email)
				}
				for _, email := range tc.kept {
					delAssertAliasHit(t, c, email)
				}
			})
		})
	}
}

// TestDeleteByKeyPrefix_PlainCache_RejectsBeforeDeleting verifies that every caller or configuration
// error is reported before the deleter runs, so a committed delete is never left unevictable.
func TestDeleteByKeyPrefix_PlainCache_RejectsBeforeDeleting(t *testing.T) {
	tests := []struct {
		name       string
		store      smartcache.CacheStore
		prefix     string
		nilDeleter bool
		wantErr    error
	}{
		{name: "empty prefix", store: memstore.New(), prefix: "", wantErr: smartcache.ErrEmptyKeyPrefix},
		{name: "wildcard prefix", store: memstore.New(), prefix: "app-1::*", wantErr: smartcache.ErrWildcardKeyPrefix},
		{name: "nil deleter", store: memstore.New(), prefix: "app-1::", nilDeleter: true, wantErr: smartcache.ErrNilCallback},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newEvictPrefixPlain(t, tc.store, "reject-prefix")
			evictPrefixSeed(t, c, "app-1::a")

			var calls int
			var deleter smartcache.Deleter
			if !tc.nilDeleter {
				deleter = delCountingDeleter(&calls, nil)
			}
			n, outcome, err := c.DeleteByKeyPrefix(ctx, tc.prefix, deleter)
			if n != 0 || outcome != smartcache.Deleted {
				t.Errorf("DeleteByKeyPrefix = (%d, %v), want (0, Deleted)", n, outcome)
			}
			deleteAssertErr(t, err, tc.wantErr)
			if calls != 0 {
				t.Errorf("deleter calls = %d, want 0", calls)
			}
			delAssertHit(t, c, "app-1::a")
		})
	}
}

// TestDeleteByKeyPrefix_AliasGroup_RejectsBeforeDeleting verifies the same pre-delete validation on an
// alias-group cache, in both alias modes.
func TestDeleteByKeyPrefix_AliasGroup_RejectsBeforeDeleting(t *testing.T) {
	tests := []struct {
		name       string
		prefix     string
		nilDeleter bool
		wantErr    error
	}{
		{name: "empty prefix", prefix: "", wantErr: smartcache.ErrEmptyKeyPrefix},
		{name: "wildcard prefix", prefix: "app-1::*", wantErr: smartcache.ErrWildcardKeyPrefix},
		{name: "nil deleter", prefix: "app-1::", nilDeleter: true, wantErr: smartcache.ErrNilCallback},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
				ctx := context.Background()
				seedAlias(t, c, "app-1::u1", "Ada", "a1@x.com")

				var calls int
				var deleter smartcache.Deleter
				if !tc.nilDeleter {
					deleter = delCountingDeleter(&calls, nil)
				}
				n, outcome, err := c.DeleteByKeyPrefix(ctx, tc.prefix, deleter)
				if n != 0 || outcome != smartcache.Deleted {
					t.Errorf("DeleteByKeyPrefix = (%d, %v), want (0, Deleted)", n, outcome)
				}
				deleteAssertErr(t, err, tc.wantErr)
				if calls != 0 {
					t.Errorf("deleter calls = %d, want 0", calls)
				}
				delAssertAliasHit(t, c, "a1@x.com")
			})
		})
	}
}

// TestDeleteByKeyPrefix_AliasGroup_UnsupportedAliasOps_StillDeletes verifies that an alias-group cache whose
// AliasOps lacks prefix eviction still runs the deleter, and reports the unsupported eviction as a cache failure.
func TestDeleteByKeyPrefix_AliasGroup_UnsupportedAliasOps_StillDeletes(t *testing.T) {
	ctx := context.Background()
	base, ok := memstore.New().(smartcache.AliasCacheStore)
	if !ok {
		t.Fatal("memstore must implement smartcache.AliasCacheStore")
	}
	mgr, err := smartcache.NewManager(evictPrefixNoPrefixAliasStore{AliasCacheStore: base})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, "no-prefix-alias-delete", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
	if err != nil {
		t.Fatalf("RegisterAliasGroup: %v", err)
	}
	seedAlias(t, c, "app-1::u1", "Ada", "a1@x.com")

	var calls int
	n, outcome, delErr := c.DeleteByKeyPrefix(ctx, "app-1::", delCountingDeleter(&calls, nil))
	if n != 0 || outcome != smartcache.DeletedNotEvicted {
		t.Errorf("DeleteByKeyPrefix = (%d, %v), want (0, DeletedNotEvicted)", n, outcome)
	}
	deleteAssertErr(t, delErr, smartcache.ErrCacheFailed)
	if !errors.Is(delErr, smartcache.ErrPrefixEvictNotSupported) {
		t.Errorf("error %v must also match ErrPrefixEvictNotSupported", delErr)
	}
	if calls != 1 {
		t.Errorf("deleter calls = %d, want 1: the delete commits even when prefix eviction is unsupported", calls)
	}
	delAssertAliasHit(t, c, "a1@x.com")
}

// TestR4_Delete_NilDeleter_ReturnsErrNilCallback verifies that every key-taking Delete method rejects a nil
// deleter with ErrNilCallback and evicts nothing.
func TestR4_Delete_NilDeleter_ReturnsErrNilCallback(t *testing.T) {
	tests := []struct {
		name string
		run  func(ctx context.Context, c *smartcache.Cache[sample]) (smartcache.Outcome, error)
	}{
		{name: "DeleteByKey", run: func(ctx context.Context, c *smartcache.Cache[sample]) (smartcache.Outcome, error) {
			return c.DeleteByKey(ctx, "app-1::a", nil)
		}},
		{name: "DeleteManyByKey", run: func(ctx context.Context, c *smartcache.Cache[sample]) (smartcache.Outcome, error) {
			return c.DeleteManyByKey(ctx, nil)
		}},
		{name: "DeleteByKeyPrefix", run: func(ctx context.Context, c *smartcache.Cache[sample]) (smartcache.Outcome, error) {
			_, outcome, err := c.DeleteByKeyPrefix(ctx, "app-1::", nil)
			return outcome, err
		}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newEvictPrefixPlain(t, memstore.New(), "nil-deleter")
			evictPrefixSeed(t, c, "app-1::a")

			outcome, err := tc.run(ctx, c)
			if outcome != smartcache.Deleted {
				t.Errorf("outcome = %v, want Deleted", outcome)
			}
			deleteAssertErr(t, err, smartcache.ErrNilCallback)
			delAssertHit(t, c, "app-1::a")
		})
	}
}

// TestOutcome_String_DeleteOutcomes verifies the names of the two Delete outcomes.
func TestOutcome_String_DeleteOutcomes(t *testing.T) {
	tests := []struct {
		name    string
		outcome smartcache.Outcome
		want    string
	}{
		{name: "Deleted", outcome: smartcache.Deleted, want: "Deleted"},
		{name: "DeletedNotEvicted", outcome: smartcache.DeletedNotEvicted, want: "DeletedNotEvicted"},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.outcome.String(); got != tc.want {
				t.Errorf("Outcome.String() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestDeleteByAlias_AliasGroup verifies that DeleteByAlias evicts the record and every alias of it in both
// alias modes, keeps the group when the deleter fails, and rejects a nil deleter without evicting.
func TestDeleteByAlias_AliasGroup(t *testing.T) {
	errBoom := errors.New("forced deleter failure")
	slug := smartcache.AliasRef{Field: "slug", Value: "ada"}
	tests := []struct {
		name       string
		nilDeleter bool
		deleterErr error
		wantErr    error
		wantRuns   int
		wantGone   bool
	}{
		{name: "evicts the record and every alias", wantRuns: 1, wantGone: true},
		{name: "deleter error keeps the group", deleterErr: errBoom, wantErr: errBoom, wantRuns: 1},
		{name: "nil deleter is rejected and evicts nothing", nilDeleter: true, wantErr: smartcache.ErrNilCallback},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
				ctx := context.Background()
				seedAlias(t, c, "app-1::u1", "Ada", "a1@x.com")
				if _, _, err := c.PutAliased(ctx, "app-1::u1", slug, writerUser(&aliasUser{ID: "app-1::u1", Name: "Ada"})); err != nil {
					t.Fatalf("PutAliased slug: %v", err)
				}

				var calls int
				var deleter smartcache.Deleter
				if !tc.nilDeleter {
					deleter = delCountingDeleter(&calls, tc.deleterErr)
				}
				outcome, err := c.DeleteByAlias(ctx, delEmail("a1@x.com"), deleter)
				if outcome != smartcache.Deleted {
					t.Errorf("DeleteByAlias outcome = %v, want Deleted", outcome)
				}
				deleteAssertErr(t, err, tc.wantErr)
				if calls != tc.wantRuns {
					t.Errorf("deleter calls = %d, want %d", calls, tc.wantRuns)
				}
				if tc.wantGone {
					delAssertRefMiss(t, c, delEmail("a1@x.com"))
					delAssertRefMiss(t, c, slug)
					if _, _, getErr := c.GetByKey(ctx, "app-1::u1", notFoundLoader); !errors.Is(getErr, smartcache.ErrNotFound) {
						t.Errorf("GetByKey(primary) after delete: err = %v, want ErrNotFound via loader", getErr)
					}
					return
				}
				delAssertRefHit(t, c, delEmail("a1@x.com"))
				delAssertRefHit(t, c, slug)
			})
		})
	}
}

// TestR4_DeleteByAlias_PlainCache_RejectsBeforeDeleting verifies that a cache without alias groups returns
// ErrNotAliasGroup before the deleter runs. A nil deleter is reported first, as ErrNilCallback, because the nil
// callback is checked before every other argument error.
func TestR4_DeleteByAlias_PlainCache_RejectsBeforeDeleting(t *testing.T) {
	tests := []struct {
		name       string
		nilDeleter bool
		wantErr    error
	}{
		{name: "with a deleter", wantErr: smartcache.ErrNotAliasGroup},
		{name: "with a nil deleter", nilDeleter: true, wantErr: smartcache.ErrNilCallback},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newEvictPrefixPlain(t, memstore.New(), "alias-plain")
			evictPrefixSeed(t, c, "app-1::a")

			var calls int
			var deleter smartcache.Deleter
			if !tc.nilDeleter {
				deleter = delCountingDeleter(&calls, nil)
			}
			outcome, err := c.DeleteByAlias(ctx, delEmail("a1@x.com"), deleter)
			if outcome != smartcache.Deleted {
				t.Errorf("DeleteByAlias outcome = %v, want Deleted", outcome)
			}
			deleteAssertErr(t, err, tc.wantErr)
			if calls != 0 {
				t.Errorf("deleter calls = %d, want 0", calls)
			}
			delAssertHit(t, c, "app-1::a")
		})
	}
}

// TestDeleteByAlias_EvictionFailure_ReturnsDeletedNotEvicted verifies that a failed alias-group eviction
// after a committed delete is reported as DeletedNotEvicted with a nil error, in both alias modes.
func TestDeleteByAlias_EvictionFailure_ReturnsDeletedNotEvicted(t *testing.T) {
	tests := []struct {
		name string
		mode smartcache.AliasMode
	}{
		{name: "Colocated", mode: smartcache.AliasColocated},
		{name: "Sharded", mode: smartcache.AliasSharded},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			mgr, err := smartcache.NewManager(delFailingEvictAliasStore{AliasCacheStore: delMemAliasStore(t)})
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, "alias-evict-fail", &smartcache.EntityOptions{
				TTL:       ptr(time.Minute),
				AliasMode: ptr(tc.mode),
			})
			if err != nil {
				t.Fatalf("RegisterAliasGroup: %v", err)
			}
			seedAlias(t, c, "app-1::u1", "Ada", "a1@x.com")

			var calls int
			outcome, deleteErr := c.DeleteByAlias(ctx, delEmail("a1@x.com"), delCountingDeleter(&calls, nil))
			if outcome != smartcache.DeletedNotEvicted {
				t.Errorf("DeleteByAlias outcome = %v, want DeletedNotEvicted", outcome)
			}
			deleteAssertErr(t, deleteErr, smartcache.ErrCacheFailed)
			if calls != 1 {
				t.Errorf("deleter calls = %d, want 1", calls)
			}
			delAssertAliasHit(t, c, "a1@x.com")
		})
	}
}

// TestDeleteByAlias_Telemetry_CountsOutcomes verifies the deleted, deleted_not_evicted and evict counters
// for each DeleteByAlias path on an alias-group cache.
func TestDeleteByAlias_Telemetry_CountsOutcomes(t *testing.T) {
	errBoom := errors.New("forced deleter failure")
	const name = "delete-alias-telemetry"
	tests := []struct {
		label        string
		store        smartcache.AliasCacheStore
		deleterErr   error
		wantErr      bool
		wantDeleted  int64
		wantNotEvict int64
		wantEvict    int64
	}{
		{label: "success", store: delMemAliasStore(t), wantDeleted: 1, wantEvict: 1},
		{label: "deleter error records nothing", store: delMemAliasStore(t), deleterErr: errBoom, wantErr: true},
		{label: "eviction failure", store: delFailingEvictAliasStore{AliasCacheStore: delMemAliasStore(t)}, wantNotEvict: 1, wantEvict: 1, wantErr: true},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.label, func(t *testing.T) {
			ctx := context.Background()
			reader, opt := newTestMeter()
			mgr, err := smartcache.NewManager(tc.store, opt)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, name, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			if err != nil {
				t.Fatalf("RegisterAliasGroup: %v", err)
			}
			seedAlias(t, c, "app-1::u1", "Ada", "a1@x.com")

			var calls int
			_, runErr := c.DeleteByAlias(ctx, delEmail("a1@x.com"), delCountingDeleter(&calls, tc.deleterErr))
			if (runErr != nil) != tc.wantErr {
				t.Fatalf("DeleteByAlias error = %v, want error present: %v", runErr, tc.wantErr)
			}
			if got := counterValue(t, reader, "smartcache."+name+".deleted"); got != tc.wantDeleted {
				t.Errorf("deleted counter = %d, want %d", got, tc.wantDeleted)
			}
			if got := counterValue(t, reader, "smartcache."+name+".deleted_not_evicted"); got != tc.wantNotEvict {
				t.Errorf("deleted_not_evicted counter = %d, want %d", got, tc.wantNotEvict)
			}
			if got := counterValue(t, reader, "smartcache."+name+".evict"); got != tc.wantEvict {
				t.Errorf("evict counter = %d, want %d", got, tc.wantEvict)
			}
		})
	}
}

// TestDelete_Telemetry_CountsOutcomes verifies the deleted, deleted_not_evicted and evict counters after
// each Delete path. A deleter error or a nil deleter records no Delete outcome and no eviction.
func TestDelete_Telemetry_CountsOutcomes(t *testing.T) {
	errBoom := errors.New("forced deleter failure")
	const name = "delete-telemetry"
	tests := []struct {
		label        string
		store        smartcache.CacheStore
		run          func(ctx context.Context, c *smartcache.Cache[sample]) error
		wantErr      bool
		wantDeleted  int64
		wantNotEvict int64
		wantEvict    int64
	}{
		{
			label: "DeleteByKey success",
			store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[sample]) error {
				var calls int
				_, err := c.DeleteByKey(ctx, "app-1::a", delCountingDeleter(&calls, nil))
				return err
			},
			wantDeleted: 1,
			wantEvict:   1,
		},
		{
			label: "DeleteByKey deleter error records nothing",
			store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[sample]) error {
				var calls int
				_, err := c.DeleteByKey(ctx, "app-1::a", delCountingDeleter(&calls, errBoom))
				return err
			},
			wantErr: true,
		},
		{
			label: "DeleteByKey eviction failure",
			store: failDeleteStore{CacheStore: memstore.New()},
			run: func(ctx context.Context, c *smartcache.Cache[sample]) error {
				var calls int
				_, err := c.DeleteByKey(ctx, "app-1::a", delCountingDeleter(&calls, nil))
				return err
			},
			wantNotEvict: 1,
			wantEvict:    1,
			wantErr:      true,
		},
		{
			label: "DeleteByKey nil deleter records nothing",
			store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[sample]) error {
				_, err := c.DeleteByKey(ctx, "app-1::a", nil)
				return err
			},
			wantErr: true,
		},
		{
			label: "DeleteManyByKey success",
			store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[sample]) error {
				var calls int
				_, err := c.DeleteManyByKey(ctx, delKeysDeleter(&calls, []string{"app-1::a", "app-1::b"}, nil))
				return err
			},
			wantDeleted: 1,
			wantEvict:   2,
		},
		{
			label: "DeleteByKeyPrefix success",
			store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[sample]) error {
				var calls int
				_, _, err := c.DeleteByKeyPrefix(ctx, "app-1::", delCountingDeleter(&calls, nil))
				return err
			},
			wantDeleted: 1,
			wantEvict:   2,
		},
		{
			label: "DeleteByKeyPrefix deleter error records nothing",
			store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[sample]) error {
				var calls int
				_, _, err := c.DeleteByKeyPrefix(ctx, "app-1::", delCountingDeleter(&calls, errBoom))
				return err
			},
			wantErr: true,
		},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.label, func(t *testing.T) {
			ctx := context.Background()
			reader, opt := newTestMeter()
			mgr, err := smartcache.NewManager(tc.store, opt)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			c, err := smartcache.Register[sample](mgr, name, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			evictPrefixSeed(t, c, "app-1::a", "app-1::b")

			if runErr := tc.run(ctx, c); (runErr != nil) != tc.wantErr {
				t.Fatalf("run error = %v, want error present: %v", runErr, tc.wantErr)
			}
			if got := counterValue(t, reader, "smartcache."+name+".deleted"); got != tc.wantDeleted {
				t.Errorf("deleted counter = %d, want %d", got, tc.wantDeleted)
			}
			if got := counterValue(t, reader, "smartcache."+name+".deleted_not_evicted"); got != tc.wantNotEvict {
				t.Errorf("deleted_not_evicted counter = %d, want %d", got, tc.wantNotEvict)
			}
			if got := counterValue(t, reader, "smartcache."+name+".evict"); got != tc.wantEvict {
				t.Errorf("evict counter = %d, want %d", got, tc.wantEvict)
			}
		})
	}
}
