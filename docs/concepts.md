---
type: Explanation
title: "smartcache: Concepts"
---

# Concepts

smartcache puts a typed cache in front of your source of truth.
This page explains the ideas behind it.
Each term appears once, with its Go identifier next to it.

## Manager and Register

A `smartcache.Manager` owns one store, a set of defaults, a `Clock`, a `RandomSource`, the cache failure handler, and an optional metrics exporter.
You build it with `smartcache.NewManager(store, options...)`.
`NewManager` returns `smartcache.ErrNilStore` when the store is nil.

`smartcache.Register[T](mgr, name, opts)` creates a `*smartcache.Cache[T]` on the manager.
`Register` is a package-level function because Go methods cannot take type parameters.
The `name` must be unique on the manager.
It is also the metric name and the default namespace.

`T` is a plain value type, such as `User`.
`T` is the cached entity of that cache.
`Register[*User]` panics with `smartcache.ErrPointerType`, because every method already returns `*T`.

`opts` is a `*smartcache.EntityOptions`.
A nil field inherits the manager default.
A non-nil field overrides it for this one cache.
You may pass nil for `opts` when the manager supplies every setting.
[configuration.md](configuration.md) lists every field.

`smartcache.RegisterAliasGroup` is a second constructor for a value that has several lookup keys.
[alias-groups.md](alias-groups.md) covers it.

## The store

`smartcache.CacheStore` is the store interface.
It has four methods: `Get`, `Set`, `Delete`, and `Exists`.
All of them work on raw bytes.
The cache encodes values with a `smartcache.Codec`, which is JSON by default.
So the store never sees your type `T`.

The store holds cache entries, never the source of truth.
A store reports an absent key with `smartcache.ErrStoreMiss`.
The cache handles that signal itself, and callers never see it.
Stores can add optional abilities: `BatchCacheStore`, `PrefixCacheStore`, and `AliasCacheStore`.
The `memstore` and `redisstore` packages ship with the library.
[stores.md](stores.md) has the details.

## Through operation and cache-only operation

The methods come in two kinds.
A Through operation runs a callback against the source of truth first.
Then it updates the cache. Its names start with `Get`, `Put`, or `Delete`.
A cache-only operation touches only the cache.
Its names start with `Set` or `Evict`.

| Through operation | Cache-only operation |
|---|---|
| `GetByKey(key, loader)` | none |
| `GetManyByKey(keys, loadMissing)` | none |
| `GetByAlias(alias, loader)` | none |
| `PutByKey(key, writer)` | `SetByKey(key, val)` |
| `Put(writer)` | `Set(val)` |
| `PutAliased(primaryKey, alias, writer)` | `SetAliased(primaryKey, alias, val)` |
| `DeleteByKey(key, deleter)` | `EvictByKey(key)` |
| `Delete(val, deleter)` | `Evict(val)` |
| `DeleteManyByKey(keysDeleter)` | `EvictManyByKey(keys...)` |
| `DeleteByKeyPrefix(prefix, deleter)` | `EvictByKeyPrefix(prefix)` |
| `DeleteByAlias(alias, deleter)` | `EvictByAlias(alias)` |

Use a cache-only operation when you already did the real write yourself.
For example, you ran the `INSERT` and now want the cache to match.
Methods without a `ByKey` or `ByAlias` suffix, such as `Put` and `Evict`, take the key from `val.CacheUniqueKey()`.
That needs `T` to implement `smartcache.UniqueKeyed`.
Otherwise they report an error that matches `smartcache.ErrNotUniqueKeyed`.

### Order of operations

A read goes to the cache first.
On a hit, it returns the cached value and never calls your loader.
On a miss, it calls your `smartcache.Loader`, stores the result, and returns it.
A cache read that fails also falls through to the loader, so you still get the answer from the source of truth.

A write runs your `smartcache.Writer` against the source of truth first.
Only after the writer succeeds does the cache store the value the writer returned.
If the writer fails, its error is returned and the cache is untouched.
So a write changes the source of truth first, then the cache.

A delete runs your `smartcache.Deleter` against the source of truth first.
Only after the deleter succeeds does the cache evict the entry.
If the deleter fails, its error is returned and the cache is untouched.

The code below shows all three.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

type User struct {
	ID   string
	Name string
}

func main() {
	ctx := context.Background()

	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		panic(err)
	}

	ttl := time.Hour
	negativeTTL := 30 * time.Second
	users, err := smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{
		TTL:         &ttl,
		NegativeTTL: &negativeTTL,
	})
	if err != nil {
		panic(err)
	}

	// Read through: the cache is empty, so the loader runs and its result is cached.
	user, outcome, err := users.GetByKey(ctx, "u_1", func(context.Context) (*User, error) {
		return &User{ID: "u_1", Name: "Ada Lovelace"}, nil // your source of truth read
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(user.Name, outcome) // Ada Lovelace Loaded

	// A missing row is signalled with ErrNotFound.
	_, _, err = users.GetByKey(ctx, "u_404", func(context.Context) (*User, error) {
		return nil, smartcache.ErrNotFound
	})
	fmt.Println(errors.Is(err, smartcache.ErrNotFound)) // true

	// Write: the writer runs first, then the cache stores what it returned.
	saved, outcome, err := users.PutByKey(ctx, "u_1", func(context.Context) (*User, error) {
		return &User{ID: "u_1", Name: "Ada King"}, nil // your source of truth write
	})
	if errors.Is(err, smartcache.ErrCacheFailed) {
		fmt.Println("saved, but the cache write failed")
	} else if err != nil {
		panic(err)
	}
	fmt.Println(saved.Name, outcome) // Ada King Written

	// Delete: the deleter runs first, then the cache entry is evicted.
	outcome, err = users.DeleteByKey(ctx, "u_1", func(context.Context) error {
		return nil // your source of truth delete
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(outcome) // Deleted
}
```

## TTL backstop

Every cached value expires after a time to live (TTL).
You set it with `EntityOptions.TTL` or the manager option `smartcache.WithDefaultTTL`.
`Register` returns `smartcache.ErrInvalidTTL` when the resolved TTL is zero or negative.

The TTL is a backstop.
If an eviction is missed or fails, the stale entry still disappears when its TTL ends.
So a TTL bounds how stale a value can get.
A required TTL means no value is cached forever by accident.

You can opt out per cache with `EntityOptions.AllowInfinite` set to true.
Then a TTL of zero means the entry never expires.
A negative TTL goes to the store as is. `redisstore` reads `-1` as `KEEPTTL`, which keeps the current expiry of an existing key. See [stores.md](stores.md).
When `AllowInfinite` is true, jitter is not applied to the positive TTL.

## TTL jitter

Jitter shortens each TTL by a random amount.
It never lengthens one.
The effective TTL falls between `(1 - fraction) * TTL` and `TTL`.

The fraction is `EntityOptions.JitterFraction`, or `smartcache.WithDefaultJitterFraction` for the manager.
The default is 0.10.
A fraction of 0 turns jitter off.
`Register` returns `smartcache.ErrInvalidJitterFraction` for a fraction below 0 or at 1 and above.

Jitter keeps keys that were written together from expiring together.
Without it, they would all miss at once and hit your source of truth at once.
Jitter also applies to the negative TTL.
The configured TTL always stays the upper bound on staleness.

## Singleflight

A cache stampede happens when a hot key is missing and many callers miss it at the same moment.
All of them then query your source of truth together.

smartcache uses singleflight to prevent this on reads.
When several `GetByKey` calls miss the same key on the same cache, only one runs your loader.
The other callers wait and share its result.
Only the first caller's loader and context run.
Singleflight is on by default.

A shared result may be the same `*T` that every waiting caller receives.
Treat a `Loaded` or `LoadedNotCached` value as read-only, and copy it before you change it.
A `Hit` value is decoded fresh on each call, so it is never shared.
The counter `smartcache.<name>.load_shared` counts the callers whose load was shared.

Singleflight covers `GetByKey` and `GetByAlias`.
It never applies to writers or deleters, because each write is a separate intended action.
It does not apply to `GetManyByKey` either.

To turn it off for one cache, set `EntityOptions.DisableSingleflight` to a pointer to true.
To turn it off for every cache on a manager, pass `smartcache.WithDefaultDisableSingleflight(true)`.
Then every caller that misses runs its own loader.

## Negative caching

Negative caching remembers "not found" for a short time.
It protects your source of truth from repeated lookups of ids that do not exist.

Your loader signals a missing row by returning `smartcache.ErrNotFound`.
When `EntityOptions.NegativeTTL` is above zero, the cache stores a not-found marker for that long.
Later reads return `smartcache.ErrNotFound` with the outcome `NegativeHit`, and the loader does not run.

Negative caching is off by default.
`NegativeTTL` has no default duration, so nothing is cached until you set one.
You can set a manager-wide value with `smartcache.WithDefaultNegativeTTL`.
It applies to `GetByKey` and `GetManyByKey`.
For `GetManyByKey`, a key that `loadMissing` leaves out of its map counts as not found.

Any other loader error is treated as transient and is never cached.
A loader that returns a nil value with a nil error breaks the contract.
That returns `smartcache.ErrNilValue`, and nothing is cached, not even a marker.
A nil callback is a different mistake. It returns `smartcache.ErrNilCallback`.

## Outcome

Most `Get`, `Put`, and `Delete` methods return a `smartcache.Outcome` next to the error.
It says how the call was served.
Examples are `Hit`, `Loaded`, `Written`, and `Deleted`.
Each has a variant for a failed cache step: `LoadedNotCached`, `WrittenNotCached`, and `DeletedNotEvicted`.
[reference.md](reference.md) has the full table.

## Cache failures

The callback always runs first.
If it fails, its error is returned alone and unchanged.

A cache failure is different.
The call returns an error that matches `smartcache.ErrCacheFailed` and wraps the cause.
The callback already succeeded, so the returned value is still valid.

The manager option `smartcache.WithTolerateCacheFailures(handler)` changes this.
The handler is required. It receives each cache failure once, and the call returns nil.
The value and the `Outcome` stay the same either way.
Callback errors and argument errors never reach the handler.
[error-handling.md](error-handling.md) covers the full rules.

## Clock and random source

A `smartcache.Clock` supplies the current time through `Now() time.Time`.
A `smartcache.RandomSource` supplies the jitter draw through `Float64() float64`.
The defaults are `smartcache.SystemClock` and the operating system's secure random source (`crypto/rand`).

Pass `smartcache.WithClock` to time Loader and Load-missing calls with your own clock.
Pass `smartcache.WithRandomSource` to fix each jitter in a test.
`NewManager` returns `ErrNilClock` or `ErrNilRandomSource` for a nil argument.

`memstore.New(memstore.WithClock(clock))` expires entries by that clock.
Without it, `memstore` uses `smartcache.SystemClock`.
A fake clock then makes expiry tests deterministic.
`memstore.WithClock` panics with `ErrNilClock` for a nil clock.

## Related

- [reading.md](reading.md)
- [writing.md](writing.md)
- [deleting.md](deleting.md)
- [alias-groups.md](alias-groups.md)
- [error-handling.md](error-handling.md)
- [configuration.md](configuration.md)
- [stores.md](stores.md)
- [reference.md](reference.md)
- [1-alias-cache-design.md](1-alias-cache-design.md)
