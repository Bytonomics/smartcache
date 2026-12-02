package smartcache_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// TestAliasContract_PrimaryKeyIsUsedAsGiven checks that a write stores under the primary key it is given, and that a
// GetByAlias read-through fills under the value's CacheUniqueKey.
func TestAliasContract_PrimaryKeyIsUsedAsGiven(t *testing.T) {
	writes := []struct {
		name  string
		write func(ctx context.Context, c *smartcache.Cache[aliasUser], pk string, u *aliasUser) error
	}{
		{name: "PutAliased", write: func(ctx context.Context, c *smartcache.Cache[aliasUser], pk string, u *aliasUser) error {
			_, _, err := c.PutAliased(ctx, pk, smartcache.AliasRef{Field: "email", Value: "a@x.com"}, writerUser(u))
			return err
		}},
		{name: "SetAliased", write: func(ctx context.Context, c *smartcache.Cache[aliasUser], pk string, u *aliasUser) error {
			return c.SetAliased(ctx, pk, smartcache.AliasRef{Field: "email", Value: "a@x.com"}, u)
		}},
	}
	for _, w := range writes {
		for _, mode := range []smartcache.AliasMode{smartcache.AliasColocated, smartcache.AliasSharded} {
			t.Run(w.name, func(t *testing.T) {
				ctx := context.Background()
				c := newMemAliasCache(t, &smartcache.EntityOptions{TTL: ptr(time.Minute), AliasMode: ptr(mode)})
				if err := w.write(ctx, c, "p1", &aliasUser{ID: "u1", Name: "Ada", Email: "a@x.com"}); err != nil {
					t.Fatalf("write: %v", err)
				}
				if got, outcome, err := c.GetByKey(ctx, "p1", failLoaderUser(t)); err != nil || outcome != smartcache.Hit || got.Name != "Ada" {
					t.Fatalf("GetByKey(p1) = (%+v, %v, %v), want Hit Ada", got, outcome, err)
				}
				filled := func(context.Context) (*aliasUser, error) { return &aliasUser{ID: "u1", Name: "Filled"}, nil }
				if _, outcome, err := c.GetByAlias(ctx, smartcache.AliasRef{Field: "email", Value: "b@x.com"}, filled); err != nil || outcome != smartcache.Loaded {
					t.Fatalf("GetByAlias = (%v, %v), want Loaded", outcome, err)
				}
				if got, outcome, err := c.GetByKey(ctx, "u1", failLoaderUser(t)); err != nil || outcome != smartcache.Hit || got.Name != "Filled" {
					t.Errorf("GetByKey(u1) = (%+v, %v, %v), want Hit Filled", got, outcome, err)
				}
			})
		}
	}
}

// batchCountStore counts GetMany calls on the wrapped alias-capable store.
type batchCountStore struct {
	smartcache.AliasCacheStore
	batchCalls *int
}

// GetMany counts the call and delegates it to the wrapped store's batch read.
func (s batchCountStore) GetMany(ctx context.Context, keys []string) (map[string][]byte, error) {
	*s.batchCalls++
	return s.AliasCacheStore.(smartcache.BatchCacheStore).GetMany(ctx, keys)
}

// TestGetManyByKey_AliasCacheReadsKeyByKey checks which caches use the store's batch read in GetManyByKey.
func TestGetManyByKey_AliasCacheReadsKeyByKey(t *testing.T) {
	tests := []struct {
		name      string
		alias     bool
		mode      smartcache.AliasMode
		wantBatch int
	}{
		{name: "plain cache uses one batch read", wantBatch: 1},
		{name: "alias colocated reads key by key", alias: true, mode: smartcache.AliasColocated},
		{name: "alias sharded reads key by key", alias: true, mode: smartcache.AliasSharded},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			batchCalls := 0
			store := batchCountStore{AliasCacheStore: memstore.New().(smartcache.AliasCacheStore), batchCalls: &batchCalls}
			mgr, err := smartcache.NewManager(store)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			opts := &smartcache.EntityOptions{TTL: ptr(time.Minute), AliasMode: ptr(tc.mode)}
			var c *smartcache.Cache[aliasUser]
			if tc.alias {
				c, err = smartcache.RegisterAliasGroup[aliasUser](mgr, "many", opts)
			} else {
				c, err = smartcache.Register[aliasUser](mgr, "many", opts)
			}
			if err != nil {
				t.Fatalf("register: %v", err)
			}
			if err := c.SetByKey(ctx, "k1", &aliasUser{ID: "k1", Name: "Ada"}); err != nil {
				t.Fatalf("SetByKey: %v", err)
			}
			got, err := c.GetManyByKey(ctx, []string{"k1", "k2"}, func(_ context.Context, missing []string) (map[string]*aliasUser, error) {
				return map[string]*aliasUser{"k2": {ID: "k2", Name: "Bo"}}, nil
			})
			if err != nil || got["k1"] == nil || got["k1"].Name != "Ada" || got["k2"] == nil || got["k2"].Name != "Bo" {
				t.Errorf("GetManyByKey = (%+v, %v), want k1 Ada and k2 Bo", got, err)
			}
			if batchCalls != tc.wantBatch {
				t.Errorf("GetMany batch calls = %d, want %d", batchCalls, tc.wantBatch)
			}
		})
	}
}

// TestS8_GetByAlias_PlainCacheOutcomeIsHit checks the placeholder outcome GetByAlias returns with ErrNotAliasGroup.
func TestS8_GetByAlias_PlainCacheOutcomeIsHit(t *testing.T) {
	c := newMemCache[aliasUser](t, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
	got, outcome, err := c.GetByAlias(context.Background(), smartcache.AliasRef{Field: "email", Value: "x"}, failLoaderUser(t))
	if !errors.Is(err, smartcache.ErrNotAliasGroup) || outcome != smartcache.Hit || got != nil {
		t.Errorf("GetByAlias = (%+v, %v, %v), want nil, Hit, ErrNotAliasGroup", got, outcome, err)
	}
}
