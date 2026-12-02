package smartcache_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// existsSpy counts store calls (calls) and CacheStore.Exists calls (exists). It embeds the wrapped store, so every
// other method, including the batch and prefix ones, reaches memstore unchanged.
type existsSpy struct {
	smartcache.AliasCacheStore
	calls, exists *atomic.Int64
}

// Get counts the call and delegates it.
func (s existsSpy) Get(ctx context.Context, key string) ([]byte, error) {
	s.calls.Add(1)
	return s.AliasCacheStore.Get(ctx, key)
}

// AliasGroup counts the call and delegates it, so alias caches register through a counted call.
func (s existsSpy) AliasGroup(namespace string, mode smartcache.AliasMode) smartcache.AliasOps {
	s.calls.Add(1)
	return s.AliasCacheStore.AliasGroup(namespace, mode)
}

// Exists counts the call and delegates it.
func (s existsSpy) Exists(ctx context.Context, key string) (bool, error) {
	s.exists.Add(1)
	return s.AliasCacheStore.Exists(ctx, key)
}

// GetMany keeps the wrapped store's batch capability, so the spy is a BatchCacheStore.
func (s existsSpy) GetMany(ctx context.Context, keys []string) (map[string][]byte, error) {
	return s.AliasCacheStore.(smartcache.BatchCacheStore).GetMany(ctx, keys)
}

// DeleteByPrefix keeps the wrapped store's prefix capability, so the spy is a PrefixCacheStore.
func (s existsSpy) DeleteByPrefix(ctx context.Context, keyPrefix string) (int64, error) {
	return s.AliasCacheStore.(smartcache.PrefixCacheStore).DeleteByPrefix(ctx, keyPrefix)
}

// existsRow is one public Cache method. aliasOnly rows need an alias-group cache.
type existsRow struct {
	name      string
	aliasOnly bool
	run       func(ctx context.Context, c *smartcache.Cache[aliasUser]) error
}

// existsRows lists every public Cache method, run in order on one cache.
func existsRows() []existsRow {
	ref := smartcache.AliasRef{Field: "email", Value: "a@x.com"}
	u := func(id string) *aliasUser { return &aliasUser{ID: id} }
	load := func(context.Context) (*aliasUser, error) { return u("k1"), nil }
	none := func(context.Context, []string) (map[string]*aliasUser, error) { return nil, nil }
	del := func(context.Context) error { return nil }
	return []existsRow{
		{name: "GetByKey", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, _, err := c.GetByKey(ctx, "k1", load)
			return err
		}},
		{name: "PutByKey", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, _, err := c.PutByKey(ctx, "k2", writerUser(u("k2")))
			return err
		}},
		{name: "SetByKey", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error { return c.SetByKey(ctx, "k3", u("k3")) }},
		{name: "EvictByKey", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error { return c.EvictByKey(ctx, "k3") }},
		{name: "EvictManyByKey", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			return c.EvictManyByKey(ctx, "k1", "k2")
		}},
		{name: "EvictByKeyPrefix", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, err := c.EvictByKeyPrefix(ctx, "k")
			return err
		}},
		{name: "GetManyByKey", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, err := c.GetManyByKey(ctx, []string{"k1"}, none)
			return err
		}},
		{name: "Put", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, _, err := c.Put(ctx, writerUser(u("p1")))
			return err
		}},
		{name: "Set", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error { return c.Set(ctx, u("p1")) }},
		{name: "Evict", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error { return c.Evict(ctx, u("p1")) }},
		{name: "DeleteByKey", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, err := c.DeleteByKey(ctx, "d1", del)
			return err
		}},
		{name: "Delete", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, err := c.Delete(ctx, u("d1"), del)
			return err
		}},
		{name: "DeleteManyByKey", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, err := c.DeleteManyByKey(ctx, func(context.Context) ([]string, error) { return []string{"d1"}, nil })
			return err
		}},
		{name: "DeleteByKeyPrefix", run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, _, err := c.DeleteByKeyPrefix(ctx, "d", del)
			return err
		}},
		{name: "GetByAlias", aliasOnly: true, run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, _, err := c.GetByAlias(ctx, ref, load)
			return err
		}},
		{name: "PutAliased", aliasOnly: true, run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, _, err := c.PutAliased(ctx, "a1", ref, writerUser(u("a1")))
			return err
		}},
		{name: "SetAliased", aliasOnly: true, run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			return c.SetAliased(ctx, "a1", ref, u("a1"))
		}},
		{name: "EvictByAlias", aliasOnly: true, run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error { return c.EvictByAlias(ctx, ref) }},
		{name: "DeleteByAlias", aliasOnly: true, run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
			_, err := c.DeleteByAlias(ctx, ref, del)
			return err
		}},
	}
}

// TestCache_NeverCallsCacheStoreExists runs every public method on plain and alias caches and requires zero
// CacheStore.Exists calls. The store must also see traffic, so the zero count is not vacuous.
func TestCache_NeverCallsCacheStoreExists(t *testing.T) {
	kinds := []struct {
		name  string
		alias bool
		mode  smartcache.AliasMode
	}{{name: "plain"}, {name: "alias colocated", alias: true}, {name: "alias sharded", alias: true, mode: smartcache.AliasSharded}}
	for _, kind := range kinds {
		t.Run(kind.name, func(t *testing.T) {
			spy := existsSpy{AliasCacheStore: memstore.New().(smartcache.AliasCacheStore), calls: new(atomic.Int64), exists: new(atomic.Int64)}
			mgr, err := smartcache.NewManager(spy)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			opts := &smartcache.EntityOptions{TTL: ptr(time.Minute), AliasMode: ptr(kind.mode)}
			var c *smartcache.Cache[aliasUser]
			if kind.alias {
				c, err = smartcache.RegisterAliasGroup[aliasUser](mgr, "exists", opts)
			} else {
				c, err = smartcache.Register[aliasUser](mgr, "exists", opts)
			}
			if err != nil {
				t.Fatalf("register: %v", err)
			}
			for _, row := range existsRows() {
				if row.aliasOnly && !kind.alias {
					continue
				}
				if err := row.run(context.Background(), c); err != nil {
					t.Fatalf("%s: %v", row.name, err)
				}
			}
			if got := spy.exists.Load(); got != 0 {
				t.Errorf("CacheStore.Exists called %d times, want 0", got)
			}
			if spy.calls.Load() == 0 {
				t.Error("store saw no calls, so the zero Exists count proves nothing")
			}
		})
	}
}
