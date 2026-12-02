package smartcache_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// aliasUser is a UniqueKeyed test value; its unique key is ID.
type aliasUser struct {
	ID    string
	Name  string
	Email string
}

func (u aliasUser) CacheUniqueKey() string { return u.ID }

func newAliasCache(t *testing.T, mode smartcache.AliasMode) *smartcache.Cache[aliasUser] {
	t.Helper()
	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, "user", &smartcache.EntityOptions{TTL: ptr(time.Minute), AliasMode: ptr(mode)})
	if err != nil {
		t.Fatalf("RegisterAliasGroup: %v", err)
	}
	return c
}

func failLoaderUser(t *testing.T) smartcache.Loader[aliasUser] {
	return func(context.Context) (*aliasUser, error) {
		t.Helper()
		t.Fatal("loader must not be called on a cache hit")
		return nil, nil
	}
}

func writerUser(u *aliasUser) smartcache.Writer[aliasUser] {
	return func(context.Context) (*aliasUser, error) { return u, nil }
}

func notFoundLoader(context.Context) (*aliasUser, error) { return nil, smartcache.ErrNotFound }

// seedAlias caches u under primaryKey with one email alias, failing the test on error.
func seedAlias(t *testing.T, c *smartcache.Cache[aliasUser], primaryKey, name, email string) {
	t.Helper()
	if _, _, err := c.PutAliased(context.Background(), primaryKey, smartcache.AliasRef{Field: "email", Value: email}, writerUser(&aliasUser{ID: primaryKey, Name: name})); err != nil {
		t.Fatalf("PutAliased %s: %v", primaryKey, err)
	}
}

// getMany404Loader is a GetMany loadMissing that supplies only id "404"; it records how many times
// it ran and which keys it was asked for.
func getMany404Loader(calls *int, asked *[]string) func(context.Context, []string) (map[string]*aliasUser, error) {
	return func(_ context.Context, missing []string) (map[string]*aliasUser, error) {
		*calls++
		*asked = append(*asked, missing...)
		out := make(map[string]*aliasUser, len(missing))
		for _, id := range missing {
			if id == "404" {
				out[id] = &aliasUser{ID: "404", Name: "Zoe"}
			}
		}
		return out, nil
	}
}

// failGetMany is a loadMissing that fails the test if invoked (used to prove a cache hit).
func failGetMany(t *testing.T) func(context.Context, []string) (map[string]*aliasUser, error) {
	return func(_ context.Context, missing []string) (map[string]*aliasUser, error) {
		t.Helper()
		t.Errorf("loadMissing must not be called: missing=%v", missing)
		return nil, nil
	}
}

// wantName asserts got[key] is present with the given Name.
func wantName(t *testing.T, got map[string]*aliasUser, key, name string) {
	t.Helper()
	if got[key] == nil || got[key].Name != name {
		t.Errorf("GetMany[%s]: got %+v, want Name=%q", key, got[key], name)
	}
}

// bothModes runs fn for AliasColocated and AliasSharded, proving identical visible results in each
// (memstore is mode-agnostic in one process).
func bothModes(t *testing.T, fn func(t *testing.T, c *smartcache.Cache[aliasUser])) {
	t.Helper()
	for _, m := range []struct {
		name string
		mode smartcache.AliasMode
	}{{"Colocated", smartcache.AliasColocated}, {"Sharded", smartcache.AliasSharded}} {
		t.Run(m.name, func(t *testing.T) { fn(t, newAliasCache(t, m.mode)) })
	}
}

func TestS8_Alias_PutAndReadByPrimaryAndAlias(t *testing.T) {
	bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
		ctx := context.Background()
		if _, _, err := c.PutAliased(ctx, "5", smartcache.AliasRef{Field: "email", Value: "ada@x.com"}, writerUser(&aliasUser{ID: "5", Name: "Ada"})); err != nil {
			t.Fatalf("PutAliased: %v", err)
		}
		if got, oc, err := c.GetByKey(ctx, "5", failLoaderUser(t)); err != nil || oc != smartcache.Hit || got.Name != "Ada" {
			t.Fatalf("Get primary: %+v oc=%v err=%v", got, oc, err)
		}
		if got, oc, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "ada@x.com"}, failLoaderUser(t)); err != nil || oc != smartcache.Hit || got.Name != "Ada" {
			t.Fatalf("GetByAlias: %+v oc=%v err=%v", got, oc, err)
		}
	})
}

func TestAlias_EvictByAlias_Cascades(t *testing.T) {
	bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
		ctx := context.Background()
		if _, _, err := c.PutAliased(ctx, "5", smartcache.AliasRef{Field: "email", Value: "ada@x.com"}, writerUser(&aliasUser{ID: "5", Name: "Ada"})); err != nil {
			t.Fatalf("PutAliased email: %v", err)
		}
		if _, _, err := c.PutAliased(ctx, "5", smartcache.AliasRef{Field: "slug", Value: "ada"}, writerUser(&aliasUser{ID: "5", Name: "Ada"})); err != nil {
			t.Fatalf("PutAliased slug: %v", err)
		}
		if err := c.EvictByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "ada@x.com"}); err != nil {
			t.Fatalf("EvictByAlias: %v", err)
		}
		if _, _, err := c.GetByKey(ctx, "5", notFoundLoader); !errors.Is(err, smartcache.ErrNotFound) {
			t.Error("primary must miss")
		}
		if _, _, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "slug", Value: "ada"}, notFoundLoader); !errors.Is(err, smartcache.ErrNotFound) {
			t.Error("slug alias must miss")
		}
	})
}

func TestAlias_EvictPrimary_Cascades(t *testing.T) {
	bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
		ctx := context.Background()
		if _, _, err := c.PutAliased(ctx, "5", smartcache.AliasRef{Field: "email", Value: "ada@x.com"}, writerUser(&aliasUser{ID: "5", Name: "Ada"})); err != nil {
			t.Fatalf("PutAliased: %v", err)
		}
		if err := c.EvictByKey(ctx, "5"); err != nil {
			t.Fatalf("Evict: %v", err)
		}
		if _, _, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "ada@x.com"}, notFoundLoader); !errors.Is(err, smartcache.ErrNotFound) {
			t.Error("alias must miss after primary evict")
		}
	})
}

func TestAlias_OnePerFieldReplace(t *testing.T) {
	bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
		ctx := context.Background()
		if _, _, err := c.PutAliased(ctx, "5", smartcache.AliasRef{Field: "slug", Value: "ada"}, writerUser(&aliasUser{ID: "5", Name: "Ada"})); err != nil {
			t.Fatalf("PutAliased ada: %v", err)
		}
		if _, _, err := c.PutAliased(ctx, "5", smartcache.AliasRef{Field: "slug", Value: "ada2"}, writerUser(&aliasUser{ID: "5", Name: "Ada"})); err != nil {
			t.Fatalf("PutAliased ada2: %v", err)
		}
		if _, _, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "slug", Value: "ada"}, notFoundLoader); !errors.Is(err, smartcache.ErrNotFound) {
			t.Error("old slug must be dropped")
		}
		if got, _, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "slug", Value: "ada2"}, failLoaderUser(t)); err != nil || got.ID != "5" {
			t.Errorf("new slug must resolve: %+v err=%v", got, err)
		}
	})
}

func TestAlias_CrossPrimarySteal(t *testing.T) {
	bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
		ctx := context.Background()
		if _, _, err := c.PutAliased(ctx, "5", smartcache.AliasRef{Field: "email", Value: "shared@x.com"}, writerUser(&aliasUser{ID: "5", Name: "Ada"})); err != nil {
			t.Fatalf("PutAliased 5: %v", err)
		}
		if _, _, err := c.PutAliased(ctx, "9", smartcache.AliasRef{Field: "email", Value: "shared@x.com"}, writerUser(&aliasUser{ID: "9", Name: "Bob"})); err != nil {
			t.Fatalf("PutAliased 9: %v", err)
		}
		if got, _, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "shared@x.com"}, failLoaderUser(t)); err != nil || got.ID != "9" {
			t.Fatalf("email must resolve to 9: %+v err=%v", got, err)
		}
		if err := c.EvictByKey(ctx, "5"); err != nil {
			t.Fatalf("Evict 5: %v", err)
		}
		if got, _, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "shared@x.com"}, failLoaderUser(t)); err != nil || got.ID != "9" {
			t.Errorf("email pointer must survive evicting old owner 5: %+v err=%v", got, err)
		}
	})
}

func TestAlias_GetByAlias_ReadThroughRebuild(t *testing.T) {
	bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
		ctx := context.Background()
		calls := 0
		loader := func(context.Context) (*aliasUser, error) {
			calls++
			return &aliasUser{ID: "7", Name: "Grace", Email: "grace@x.com"}, nil
		}
		if got, oc, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "grace@x.com"}, loader); err != nil || got.ID != "7" || oc != smartcache.Loaded {
			t.Fatalf("cold GetByAlias: %+v oc=%v err=%v", got, oc, err)
		}
		if got, oc, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "grace@x.com"}, failLoaderUser(t)); err != nil || oc != smartcache.Hit || got.ID != "7" {
			t.Fatalf("warm GetByAlias: %+v oc=%v err=%v", got, oc, err)
		}
		if _, oc, err := c.GetByKey(ctx, "7", failLoaderUser(t)); err != nil || oc != smartcache.Hit {
			t.Fatalf("primary populated: oc=%v err=%v", oc, err)
		}
		if calls != 1 {
			t.Errorf("loader called %d times, want 1", calls)
		}
	})
}

func TestAlias_SetAliased(t *testing.T) {
	bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
		ctx := context.Background()
		if err := c.SetAliased(ctx, "5", smartcache.AliasRef{Field: "email", Value: "ada@x.com"}, &aliasUser{ID: "5", Name: "Ada"}); err != nil {
			t.Fatalf("SetAliased: %v", err)
		}
		if got, _, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "ada@x.com"}, failLoaderUser(t)); err != nil || got.Name != "Ada" {
			t.Errorf("SetAliased then GetByAlias: %+v err=%v", got, err)
		}
	})
}

// TestAlias_GetMany_PrimaryKeys exercises GetMany on an alias-group cache. GetMany is primary-only:
// every requested key is a primary key, read via a per-key aliasOps.GetValue (no alias resolution,
// no MGET); the misses are batched into one loadMissing call, and each loaded value is populated
// back through the alias store (setValue -> SetValue). It runs in both modes.
func TestAlias_GetMany_PrimaryKeys(t *testing.T) {
	bothModes(t, func(t *testing.T, c *smartcache.Cache[aliasUser]) {
		ctx := context.Background()
		seedAlias(t, c, "5", "Ada", "ada@x.com")
		seedAlias(t, c, "9", "Bob", "bob@x.com")

		var loadCalls int
		var loadedMissing []string
		got, err := c.GetManyByKey(ctx, []string{"5", "9", "404"}, getMany404Loader(&loadCalls, &loadedMissing))
		if err != nil {
			t.Fatalf("GetMany: %v", err)
		}
		// 5 and 9 are cache hits; only 404 falls through to loadMissing, exactly once.
		if loadCalls != 1 || len(loadedMissing) != 1 || loadedMissing[0] != "404" {
			t.Errorf("loadMissing: calls=%d keys=%v, want 1 call for [404]", loadCalls, loadedMissing)
		}
		wantName(t, got, "5", "Ada")
		wantName(t, got, "9", "Bob")
		wantName(t, got, "404", "Zoe")

		// The loaded 404 was populated back through the alias store, so a second GetMany serves it
		// from cache without loading.
		got2, err := c.GetManyByKey(ctx, []string{"404"}, failGetMany(t))
		if err != nil {
			t.Fatalf("second GetMany: %v", err)
		}
		wantName(t, got2, "404", "Zoe")
	})
}

// aliasCall runs one alias method of an alias-group cache with ref and returns its error. calls counts the runs of
// the method's Callback. EvictByAlias and SetAliased take no Callback, so they never change calls.
type aliasCall struct {
	name string
	run  func(ctx context.Context, c *smartcache.Cache[aliasUser], ref smartcache.AliasRef, calls *int) error
}

// aliasCalls lists the five alias methods. Each takes an AliasRef, so each must reject an empty one.
func aliasCalls() []aliasCall {
	return []aliasCall{
		{name: "GetByAlias", run: callGetByAlias},
		{name: "PutAliased", run: callPutAliased},
		{name: "SetAliased", run: callSetAliased},
		{name: "EvictByAlias", run: callEvictByAlias},
		{name: "DeleteByAlias", run: callDeleteByAlias},
	}
}

// emptyAliasShape is one zero AliasRef shape: both fields empty, an empty Field, or an empty Value.
type emptyAliasShape struct {
	name string
	ref  smartcache.AliasRef
}

// emptyAliasShapes lists the three zero AliasRef shapes.
func emptyAliasShapes() []emptyAliasShape {
	return []emptyAliasShape{
		{name: "both fields empty", ref: smartcache.AliasRef{}},
		{name: "empty field", ref: smartcache.AliasRef{Field: "", Value: "ada@x.com"}},
		{name: "empty value", ref: smartcache.AliasRef{Field: "email", Value: ""}},
	}
}

func callGetByAlias(ctx context.Context, c *smartcache.Cache[aliasUser], ref smartcache.AliasRef, calls *int) error {
	loader := func(context.Context) (*aliasUser, error) {
		*calls++
		return &aliasUser{ID: "9", Name: "Bob"}, nil
	}
	_, _, err := c.GetByAlias(ctx, ref, loader)
	return err
}

func callPutAliased(ctx context.Context, c *smartcache.Cache[aliasUser], ref smartcache.AliasRef, calls *int) error {
	writer := func(context.Context) (*aliasUser, error) {
		*calls++
		return &aliasUser{ID: "9", Name: "Bob"}, nil
	}
	_, _, err := c.PutAliased(ctx, "9", ref, writer)
	return err
}

func callSetAliased(ctx context.Context, c *smartcache.Cache[aliasUser], ref smartcache.AliasRef, _ *int) error {
	return c.SetAliased(ctx, "9", ref, &aliasUser{ID: "9", Name: "Bob"})
}

func callEvictByAlias(ctx context.Context, c *smartcache.Cache[aliasUser], ref smartcache.AliasRef, _ *int) error {
	return c.EvictByAlias(ctx, ref)
}

func callDeleteByAlias(ctx context.Context, c *smartcache.Cache[aliasUser], ref smartcache.AliasRef, calls *int) error {
	deleter := func(context.Context) error {
		*calls++
		return nil
	}
	_, err := c.DeleteByAlias(ctx, ref, deleter)
	return err
}

// TestR19_EmptyAlias_IsRejected checks that every alias method rejects an empty alias with ErrEmptyAlias before any
// Callback or Store work. A record seeded under a valid alias must survive each rejected call.
func TestR19_EmptyAlias_IsRejected(t *testing.T) {
	for _, call := range aliasCalls() {
		for _, shape := range emptyAliasShapes() {
			t.Run(call.name+" / "+shape.name, func(t *testing.T) {
				c := newMemAliasCache(t, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
				seedAlias(t, c, "5", "Ada", "ada@x.com")
				checkEmptyAliasRejected(t, c, call, shape.ref)
			})
		}
	}
}

// checkEmptyAliasRejected runs call with ref and checks the argument error, the Callback count and the seeded record.
func checkEmptyAliasRejected(t *testing.T, c *smartcache.Cache[aliasUser], call aliasCall, ref smartcache.AliasRef) {
	t.Helper()
	ctx := context.Background()
	calls := 0
	err := call.run(ctx, c, ref, &calls)
	if !errors.Is(err, smartcache.ErrEmptyAlias) {
		t.Errorf("%s(%+v): err = %v, want ErrEmptyAlias", call.name, ref, err)
	}
	if errors.Is(err, smartcache.ErrCacheFailed) {
		t.Errorf("%s(%+v): err matches ErrCacheFailed, want an argument error", call.name, ref)
	}
	if calls != 0 {
		t.Errorf("%s(%+v): Callback ran %d times, want 0", call.name, ref, calls)
	}
	email := smartcache.AliasRef{Field: "email", Value: "ada@x.com"}
	if got, oc, err := c.GetByAlias(ctx, email, failLoaderUser(t)); err != nil || oc != smartcache.Hit || got.ID != "5" {
		t.Errorf("GetByAlias(email) after %s(%+v): got %+v, outcome %v, err %v; want ID 5, Hit and nil", call.name, ref, got, oc, err)
	}
}

// TestR19_EmptyAlias_NotHiddenByTolerateCacheFailures checks that tolerating cache failures does not hide ErrEmptyAlias.
func TestR19_EmptyAlias_NotHiddenByTolerateCacheFailures(t *testing.T) {
	for _, call := range aliasCalls() {
		for _, shape := range emptyAliasShapes() {
			t.Run(call.name+" / "+shape.name, func(t *testing.T) {
				mgr, err := smartcache.NewManager(memstore.New(), smartcache.WithTolerateCacheFailures(ignoreCacheFailure))
				if err != nil {
					t.Fatalf("NewManager: %v", err)
				}
				c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, "tolerant", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
				if err != nil {
					t.Fatalf("RegisterAliasGroup: %v", err)
				}
				calls := 0
				if err := call.run(context.Background(), c, shape.ref, &calls); !errors.Is(err, smartcache.ErrEmptyAlias) {
					t.Errorf("%s(%+v): err = %v, want ErrEmptyAlias", call.name, shape.ref, err)
				}
				if calls != 0 {
					t.Errorf("%s(%+v): Callback ran %d times, want 0", call.name, shape.ref, calls)
				}
			})
		}
	}
}

// TestR19_AliasRef_Validate checks that AliasRef.Validate rejects an empty field or value with ErrEmptyAlias and
// accepts a complete alias.
func TestR19_AliasRef_Validate(t *testing.T) {
	cases := []struct {
		name    string
		ref     smartcache.AliasRef
		wantErr error
	}{
		{name: "both empty", ref: smartcache.AliasRef{}, wantErr: smartcache.ErrEmptyAlias},
		{name: "empty field", ref: smartcache.AliasRef{Field: "", Value: "ada@x.com"}, wantErr: smartcache.ErrEmptyAlias},
		{name: "empty value", ref: smartcache.AliasRef{Field: "email", Value: ""}, wantErr: smartcache.ErrEmptyAlias},
		{name: "both set", ref: smartcache.AliasRef{Field: "email", Value: "ada@x.com"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.ref.Validate()
			if tc.wantErr == nil {
				if err != nil {
					t.Errorf("Validate(%+v) = %v, want nil", tc.ref, err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("Validate(%+v) = %v, want %v", tc.ref, err, tc.wantErr)
			}
		})
	}
}

func TestR10_Alias_NotAliasGroup_Errors(t *testing.T) {
	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[aliasUser](mgr, "plain", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	ctx := context.Background()
	if _, _, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "x"}, failLoaderUser(t)); !errors.Is(err, smartcache.ErrNotAliasGroup) {
		t.Errorf("GetByAlias: want ErrNotAliasGroup, got %v", err)
	}
	if _, _, err := c.PutAliased(ctx, "5", smartcache.AliasRef{Field: "email", Value: "x"}, writerUser(&aliasUser{ID: "5"})); !errors.Is(err, smartcache.ErrNotAliasGroup) {
		t.Errorf("PutAliased: want ErrNotAliasGroup, got %v", err)
	}
	if err := c.SetAliased(ctx, "5", smartcache.AliasRef{Field: "email", Value: "x"}, &aliasUser{ID: "5"}); !errors.Is(err, smartcache.ErrNotAliasGroup) {
		t.Errorf("SetAliased: want ErrNotAliasGroup, got %v", err)
	}
	if err := c.EvictByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "x"}); !errors.Is(err, smartcache.ErrNotAliasGroup) {
		t.Errorf("EvictByAlias: want ErrNotAliasGroup, got %v", err)
	}
}

func TestR10_RegisterAliasGroup_PanicsWhenStoreNotAlias(t *testing.T) {
	mgr, err := smartcache.NewManager(&countingStore{CacheStore: memstore.New()})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic when store lacks AliasCacheStore")
		}
	}()
	if _, err := smartcache.RegisterAliasGroup[aliasUser](mgr, "user", nil); err != nil {
		t.Fatalf("RegisterAliasGroup: %v", err)
	}
}

func TestR10_RegisterAliasGroup_PanicsWhenTNotUniqueKeyed(t *testing.T) {
	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic when T is not UniqueKeyed")
		}
	}()
	if _, err := smartcache.RegisterAliasGroup[sample](mgr, "sample", &smartcache.EntityOptions{TTL: ptr(time.Minute)}); err != nil {
		t.Fatalf("RegisterAliasGroup: %v", err)
	}
}
