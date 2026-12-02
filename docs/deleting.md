---
type: How-to
title: "smartcache: Deleting and evicting entries"
---

# Deleting and evicting entries

This guide shows how to remove entries from a `smartcache.Cache[T]`.
It covers the methods that touch only the cache, and the methods that delete your row first.

## Two families of removal

Every removal method belongs to one of two families.

| Family | What it does | Methods |
|---|---|---|
| Evict | Cache-only operation. Removes entries from the cache. Your source of truth is not touched. | `EvictByKey`, `EvictManyByKey`, `Evict`, `EvictByKeyPrefix` |
| Delete | Through operation. Runs your deleter first, then evicts the matching entries. | `DeleteByKey`, `Delete`, `DeleteManyByKey`, `DeleteByKeyPrefix`, `DeleteByAlias` |

Use an Evict method when the row changed somewhere your code does not control.
Use a Delete method when your code deletes the row and the cache must follow.
`DeleteByAlias` is shown in [alias-groups.md](./alias-groups.md).

## The deleter types

A deleter removes rows from your source of truth.
smartcache calls it once.
It never retries it.

```go
// Deleter removes a row from the source of truth.
type Deleter func(ctx context.Context) error

// KeysDeleter removes rows from the source of truth
// and returns the cache keys of the removed rows.
type KeysDeleter func(ctx context.Context) ([]string, error)
```

A `KeysDeleter` fits a statement such as `DELETE ... RETURNING id`.
Only the keys it returns are evicted.

## Setup for the snippets

Put this setup and every snippet below in one `main` package.
The setup uses the in-memory store, so it needs no infrastructure.
The three `delete` functions stand in for your own calls to the source of truth.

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

// CacheUniqueKey lets the value-derived methods find the cache key.
func (u *User) CacheUniqueKey() string { return u.ID }

func deleteUser(ctx context.Context, id string) error { return nil }

func deleteTenant(ctx context.Context, tenant string) error { return nil }

func deleteUsersOfTenant(ctx context.Context, tenant string) ([]string, error) {
	return []string{tenant + "::u_1", tenant + "::u_2"}, nil
}

func main() {
	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		panic(err)
	}
	ttl := time.Hour
	users, err := smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{TTL: &ttl})
	if err != nil {
		panic(err)
	}
	if err := deleteOne(context.Background(), users); err != nil {
		panic(err)
	}
}
```

## Evict methods: cache-only operations

An Evict method returns only an `error`.
It reports no `Outcome`, because no deleter runs.

### EvictByKey

`EvictByKey` removes the entry for one key.
It also removes a cached not-found marker under that key.

```go
func evictOne(ctx context.Context, users *smartcache.Cache[User]) error {
	return users.EvictByKey(ctx, "u_123")
}
```

If the store fails, the error matches `smartcache.ErrCacheFailed`.
The TTL backstop bounds how long the stale entry can live.

### EvictManyByKey

`EvictManyByKey` removes several keys.
It tries every key, even after one fails, and joins the errors.

```go
func evictMany(ctx context.Context, users *smartcache.Cache[User]) error {
	return users.EvictManyByKey(ctx, "u_1", "u_2", "u_3")
}
```

### Evict

`Evict` takes a value and derives the key from `CacheUniqueKey()`.
A nil value returns `smartcache.ErrNilValue`.
A type without `UniqueKeyed`, or an empty key, returns `smartcache.ErrNotUniqueKeyed`.
In both cases nothing is evicted.

```go
func evictValue(ctx context.Context, users *smartcache.Cache[User]) error {
	return users.Evict(ctx, &User{ID: "u_123"})
}
```

### EvictByKeyPrefix

`EvictByKeyPrefix` removes every entry whose key starts with a prefix.
It returns the number of entries removed.
The prefix rules are in [Prefix rules](#prefix-rules).

```go
func evictTenant(ctx context.Context, users *smartcache.Cache[User]) error {
	removed, err := users.EvictByKeyPrefix(ctx, "tenant-a::")
	switch {
	case errors.Is(err, smartcache.ErrEmptyKeyPrefix), errors.Is(err, smartcache.ErrWildcardKeyPrefix):
		return err // the prefix is a bug in your code
	case errors.Is(err, smartcache.ErrPrefixEvictNotSupported):
		return err // the store cannot delete by prefix, or Redis refused SCAN
	case errors.Is(err, smartcache.ErrCacheFailed):
		fmt.Println("partial failure, removed so far:", removed)
		return err
	case err != nil:
		return err
	}
	fmt.Println("removed", removed)
	return nil
}
```

## Delete methods: deleter first, then evict

Each Delete method runs your deleter first.
If it succeeds, the method evicts the matching cache entries.
Each one returns an `Outcome` that says what happened.

### DeleteByKey

```go
func deleteOne(ctx context.Context, users *smartcache.Cache[User]) error {
	outcome, err := users.DeleteByKey(ctx, "u_123", func(ctx context.Context) error {
		return deleteUser(ctx, "u_123")
	})
	switch {
	case errors.Is(err, smartcache.ErrCacheFailed):
		// The row is deleted. Only the eviction failed.
		fmt.Println("row deleted, entry stays until its TTL ends:", outcome)
		return nil
	case err != nil:
		return err // the deleter failed, or an argument was invalid
	}
	fmt.Println(outcome)
	return nil
}
```

### Delete

`Delete` is the value-derived form of `DeleteByKey`.
It takes the key from `CacheUniqueKey()` before it runs the deleter.
If the key cannot be derived, the deleter does not run.
That way a committed delete is never left without an eviction.

```go
func deleteValue(ctx context.Context, users *smartcache.Cache[User]) error {
	u := &User{ID: "u_123"}
	outcome, err := users.Delete(ctx, u, func(ctx context.Context) error {
		return deleteUser(ctx, u.ID)
	})
	if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) {
		return err
	}
	fmt.Println(outcome)
	return nil
}
```

### DeleteManyByKey

`DeleteManyByKey` runs a `KeysDeleter`, then evicts the keys it returns.
An empty key list evicts nothing and returns `Deleted`.
If some keys fail to evict, the others are still evicted.

```go
func deleteMany(ctx context.Context, users *smartcache.Cache[User]) error {
	outcome, err := users.DeleteManyByKey(ctx, func(ctx context.Context) ([]string, error) {
		return deleteUsersOfTenant(ctx, "tenant-a")
	})
	if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) {
		return err
	}
	fmt.Println(outcome)
	return nil
}
```

If the keys deleter returns both keys and an error, the error wins and nothing is evicted.

### DeleteByKeyPrefix

`DeleteByKeyPrefix` runs the deleter, then evicts every entry under a prefix.
It returns the number of entries removed, an `Outcome`, and an `error`.

```go
func deleteTenantEntries(ctx context.Context, users *smartcache.Cache[User]) error {
	removed, outcome, err := users.DeleteByKeyPrefix(ctx, "tenant-a::", func(ctx context.Context) error {
		return deleteTenant(ctx, "tenant-a")
	})
	if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) {
		return err
	}
	fmt.Println("removed", removed, "entries, outcome", outcome)
	return nil
}
```

### DeleteByAlias

`DeleteByAlias` works on alias-group caches.
It runs the deleter, then evicts the record and all its aliases.
See [alias-groups.md](./alias-groups.md) for a snippet.

## Outcomes

A Delete method reports one of two `smartcache.Outcome` values.

| Outcome | Meaning |
|---|---|
| `Deleted` | The deleter succeeded and the cache entry was evicted. |
| `DeletedNotEvicted` | The deleter succeeded, but evicting from the store failed. The stale entry stays until its TTL ends. |

When a Delete method fails before or inside the deleter, it still returns `Deleted`.
That value is a placeholder.
Read the `Outcome` only when `err` is nil or matches `smartcache.ErrCacheFailed`.

## Error behaviour

The deleter always runs before any eviction.
If the deleter fails, the method returns its error alone and unchanged.
Nothing is evicted, and the error never matches `smartcache.ErrCacheFailed`.

If the deleter succeeds but eviction fails, the result is `DeletedNotEvicted`.
The error wraps `smartcache.ErrCacheFailed` and the real cause.
A manager built with `smartcache.WithTolerateCacheFailures(handler)` passes this error to the handler once and returns a nil error.
The `Outcome` is `DeletedNotEvicted` either way.

| Situation | Deleter runs | Outcome | Error |
|---|---|---|---|
| Nil deleter or nil keys deleter | No | `Deleted` (placeholder) | Wraps `smartcache.ErrNilCallback` |
| `Delete` with a nil value | No | `Deleted` (placeholder) | `smartcache.ErrNilValue` |
| `Delete` with an underivable key | No | `Deleted` (placeholder) | `smartcache.ErrNotUniqueKeyed` |
| `DeleteByKeyPrefix` with an empty prefix | No | `Deleted` (placeholder), count 0 | `smartcache.ErrEmptyKeyPrefix` |
| `DeleteByKeyPrefix` with a prefix containing `*` | No | `Deleted` (placeholder), count 0 | `smartcache.ErrWildcardKeyPrefix` |
| `DeleteByAlias` on a cache from `Register` | No | `Deleted` (placeholder) | `smartcache.ErrNotAliasGroup` |
| `DeleteByAlias` with an empty alias field or value | No | `Deleted` (placeholder) | `smartcache.ErrEmptyAlias` |
| The deleter fails | Yes | `Deleted` (placeholder) | The deleter's own error |
| Deleter succeeds, eviction succeeds | Yes | `Deleted` | nil |
| Deleter succeeds, eviction fails | Yes | `DeletedNotEvicted` | Matches `smartcache.ErrCacheFailed`, or nil with `WithTolerateCacheFailures(handler)`, which also calls the handler |

`DeleteByKeyPrefix` checks its arguments before it runs the deleter.
A nil deleter, an empty prefix, and a prefix with `*` all fail first.
The nil deleter check comes before the prefix checks.
The error text names the argument and the method:
`smartcache: nil callback: deleter passed to DeleteByKeyPrefix`.

## Prefix rules

These rules apply to `EvictByKeyPrefix` and `DeleteByKeyPrefix`.

- The prefix is literal. It is matched against the key you pass to `GetByKey` and `PutByKey`.
- An empty prefix would match every entry, so it returns `smartcache.ErrEmptyKeyPrefix`.
- A prefix containing `*` returns `smartcache.ErrWildcardKeyPrefix`. The characters `?`, `[`, `]`, and `\` match themselves.
- The match covers only this cache. Other caches on the same manager are not touched.
- End the prefix with your own separator, such as `tenant-a::`, so that `tenant-a` never matches `tenant-ab`.
- A plain cache also loses cached not-found markers under a matching key.
- On an alias-group cache, the prefix matches the primary key. Each match is removed with its aliases. The count is records, not keys.

The count is the number of entries removed.
The in-memory store counts only entries that had not expired.

### When the store cannot delete by prefix

A custom store that does not implement `smartcache.PrefixCacheStore` cannot delete by prefix.
An alias-group cache needs `smartcache.PrefixAliasOps` instead.
`memstore` and `redisstore` support both.

| Method | Result on a store without prefix support |
|---|---|
| `EvictByKeyPrefix` | Count 0 and `smartcache.ErrPrefixEvictNotSupported`. This error is returned even with `WithTolerateCacheFailures(handler)`, and the handler is not called. |
| `DeleteByKeyPrefix` | The deleter still runs. The result is count 0, `DeletedNotEvicted`, and an error that matches both `smartcache.ErrCacheFailed` and `smartcache.ErrPrefixEvictNotSupported`. With `WithTolerateCacheFailures(handler)` the handler receives the error and the call returns nil. |

The `DeleteByKeyPrefix` case commits the delete without any eviction.
Check store support at startup if you rely on it.

### When Redis refuses SCAN

`redisstore` classifies a failed `SCAN`.
Two failures mean the connection cannot scan at all:

- Redis answers `NOPERM`. The ACL user lacks the `SCAN` command.
- Redis answers `unknown command 'scan'`. A proxy in front of Redis does not forward `SCAN`.

Both match `smartcache.ErrPrefixEvictNotSupported`.
The original Redis error stays reachable with `errors.Is`.
Any other `SCAN` error stays a plain cache failure.
Examples are a timeout, a node that is down, or a canceled context.

| Method | Result when `SCAN` is refused or unknown |
|---|---|
| `EvictByKeyPrefix` | Count 0. The error matches `smartcache.ErrPrefixEvictNotSupported`, not `smartcache.ErrCacheFailed`. |
| `DeleteByKeyPrefix` | The deleter runs first. Count 0 and `DeletedNotEvicted`. The error matches both `smartcache.ErrPrefixEvictNotSupported` and `smartcache.ErrCacheFailed`. |

With `DeleteByKeyPrefix`, the row is already deleted from the source of truth.
The cached entries stay until their TTL ends.
With `WithTolerateCacheFailures(handler)` the handler receives the `DeleteByKeyPrefix` error, and the call returns nil.
The `EvictByKeyPrefix` error is never tolerated.

Use `errors.Is(err, smartcache.ErrPrefixEvictNotSupported)` to tell two cases apart.
A match means fix the Redis ACL or the proxy.
No match means the failure may be transient, so you can retry.

### Partial failure

If the store fails partway, the call returns the count removed so far and a joined error.
The error matches `smartcache.ErrCacheFailed`.
You can repeat the call.
Entries that a failed call left behind expire when their TTL ends.

On `redisstore`, the rules depend on the cache kind.

- A plain cache deletes keys as it scans. A `SCAN` failure after some pages keeps the keys already deleted. The call returns the count so far and the error. A failure on the first page deletes nothing.
- A failed `DEL` of one key does not stop the sweep. The other keys are still deleted, and the errors are joined.
- An alias-group cache collects the records from the scan first. A failed `SCAN` aborts the call before any record is evicted. The count is then 0.
- A failure while evicting one alias-group record is joined, and the other records are still evicted.

On a Redis Cluster, the `SCAN` error names the failing node: `redisstore: scan node <addr>: <cause>`.
A single node keeps `redisstore: scan: <cause>`.

### Prefix eviction scans the keyspace

On Redis, prefix eviction walks the keyspace with `SCAN`.
It deletes each key with its own `DEL`.
The Redis user needs the `SCAN` command in its ACL.
The cost grows with the number of keys in Redis, not only with the number of matches.
Use it for rare bulk operations, such as erasing one tenant.
Never call it on the request path.

## Why a failed deleter evicts nothing

smartcache evicts only after the deleter succeeds.
If the deleter fails, the row may still exist.
The cached copy is then still the right answer, and evicting it would only cost a reload.
smartcache also returns the deleter's error alone.
So `errors.Is(err, smartcache.ErrCacheFailed)` tells you the delete in your source of truth worked and only the cache failed.

## Related

- [concepts.md](./concepts.md)
- [reading.md](./reading.md)
- [writing.md](./writing.md)
- [alias-groups.md](./alias-groups.md)
- [error-handling.md](./error-handling.md)
- [configuration.md](./configuration.md)
- [stores.md](./stores.md)
- [reference.md](./reference.md)
