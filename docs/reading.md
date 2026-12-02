---
type: How-to
title: "smartcache: Read values through the cache"
---

# Read values through the cache

This page shows how to read values with a `smartcache.Cache[T]`. It covers `GetByKey`, `GetManyByKey`, and `GetByAlias`.

A read asks the cache first. On a miss, smartcache calls a function you pass in, caches the result, and returns it. That function is your loader.

The type parameter `T` is a value type. Register `Cache[User]`, not `Cache[*User]`. Every method takes and returns `*T`.

## Set up the examples

The Go blocks on this page form one program. Paste them into one `main.go`.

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

// User is the cached type.
type User struct {
	ID    string
	Name  string
	Email string
}

// CacheUniqueKey makes *User a smartcache.UniqueKeyed. Only alias reads need it.
func (u *User) CacheUniqueKey() string { return u.ID }

// db stands in for your source of truth.
var db = map[string]*User{
	"u_1": {ID: "u_1", Name: "Ada Lovelace", Email: "ada@example.com"},
	"u_2": {ID: "u_2", Name: "Grace Hopper", Email: "grace@example.com"},
}

// loadUser stands in for a SELECT. A missing row is smartcache.ErrNotFound.
func loadUser(_ context.Context, id string) (*User, error) {
	user, ok := db[id]
	if !ok {
		return nil, smartcache.ErrNotFound
	}
	return user, nil
}

// newUsers registers a cache with a one hour TTL and 30 second negative caching.
func newUsers(mgr *smartcache.Manager) (*smartcache.Cache[User], error) {
	ttl := time.Hour
	negativeTTL := 30 * time.Second
	return smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{
		TTL:         &ttl,
		NegativeTTL: &negativeTTL,
	})
}

func main() {
	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		panic(err)
	}
	users, err := newUsers(mgr)
	if err != nil {
		panic(err)
	}
	ctx := context.Background()

	for _, id := range []string{"u_1", "u_1", "u_404", "u_404"} {
		readUser(ctx, users, id)
	}
	if _, err := readManyUsers(ctx, users, []string{"u_1", "u_2", "u_404"}); err != nil {
		panic(err)
	}
}
```

`NegativeTTL` turns on negative caching. A later section explains it.

## Read one value with GetByKey

The signature is:

```go
func (c *Cache[T]) GetByKey(ctx context.Context, key string, loader smartcache.Loader[T]) (*T, smartcache.Outcome, error)
```

`Loader[T]` is `func(ctx context.Context) (*T, error)`. smartcache calls it only when the cache has no answer.

```go
func readUser(ctx context.Context, users *smartcache.Cache[User], id string) {
	user, outcome, err := users.GetByKey(ctx, id, func(ctx context.Context) (*User, error) {
		return loadUser(ctx, id)
	})
	switch {
	case err == nil:
		fmt.Printf("%s: %s (%s)\n", id, user.Name, outcome)
	case errors.Is(err, smartcache.ErrNotFound):
		fmt.Printf("%s: not found (%s)\n", id, outcome)
	case errors.Is(err, smartcache.ErrNilValue):
		fmt.Printf("%s: the loader returned nil with no error\n", id)
	case errors.Is(err, smartcache.ErrCacheFailed):
		// The loader worked. user is valid. Only the cache failed.
		fmt.Printf("%s: %s, but the cache failed: %v\n", id, user.Name, err)
	default:
		fmt.Printf("%s: loader error: %v\n", id, err)
	}
}
```

The program prints these lines for the first loop:

```text
u_1: Ada Lovelace (Loaded)
u_1: Ada Lovelace (Hit)
u_404: not found (Loaded)
u_404: not found (NegativeHit)
```

### The loader contract

Your loader returns one of three results.

| Loader returns | Meaning | Cached |
|---|---|---|
| `(value, nil)` | The row exists. | The value |
| `(nil, smartcache.ErrNotFound)` | The row does not exist. | A not-found marker, if negative caching is on |
| `(nil, err)` for any other error | A transient failure. | Nothing |

A loader that returns `(nil, nil)` breaks the contract. The call returns `smartcache.ErrNilValue` and caches nothing. Signal a missing row with `ErrNotFound`, never with nil.

A nil loader is a different mistake. The call returns an error that wraps `smartcache.ErrNilCallback` before any work. The cache is not read.

The loader may wrap `ErrNotFound`. smartcache matches it with `errors.Is`. The caller gets your wrapped error back unchanged.

Do not return an error that wraps `smartcache.ErrCacheFailed` from a loader. smartcache returns your error unchanged, so the caller would misread it as a cache failure.

### Outcomes

`Outcome` is an `int` type. It tells you how smartcache served the read. Four values apply to reads.

| Outcome | Meaning |
|---|---|
| `smartcache.Hit` | The value came from the cache. The loader did not run. |
| `smartcache.Loaded` | The cache missed. The loader ran. The value is cached. |
| `smartcache.LoadedNotCached` | The loader ran. Caching the value failed. The value is still returned. |
| `smartcache.NegativeHit` | The cache held a not-found marker. The loader did not run. |

Check the error before you use the outcome. When the loader fails, the outcome is `Loaded`, but it carries no meaning.

### What GetByKey returns

| Situation | Value | Outcome | Error |
|---|---|---|---|
| Cached value found | the value | `Hit` | nil |
| Cached not-found marker found | nil | `NegativeHit` | `ErrNotFound` |
| Miss, loader returns a value, caching works | the value | `Loaded` | nil |
| Miss, loader returns a value, writing to the cache fails | the value | `LoadedNotCached` | matches `ErrCacheFailed` |
| Cache read or decode fails, loader returns a value, writing works | the value | `Loaded` | matches `ErrCacheFailed` |
| Loader returns `ErrNotFound` | nil | `Loaded` | the loader's error, unchanged |
| Loader returns any other error | nil | `Loaded` (no meaning) | the loader's error, unchanged |
| Loader returns `(nil, nil)` | nil | `Loaded` (no meaning) | `ErrNilValue` |
| Loader is nil | nil | `Loaded` (no meaning) | wraps `ErrNilCallback` |

A cache failure never stops the loader. A failed cache read or an undecodable cached entry counts as a miss, and the loader runs.

The loader always has the final word. When the loader returns an error, smartcache returns that error alone. It never joins it with a cache failure. A loader error never matches `ErrCacheFailed`.

When a cache failure happens after a successful load, smartcache returns the error as `ErrCacheFailed` wrapping the cause. The value is still valid.

Pass `smartcache.WithTolerateCacheFailures(handler)` to the manager. The handler is required. It receives these cache failures once, and the call returns nil. The value and outcome stay the same. [configuration.md](configuration.md) covers manager options.

### Branch on the error

Use `errors.Is` to branch. Test these cases in this order.

| Test | What it means | Value |
|---|---|---|
| `errors.Is(err, smartcache.ErrNotFound)` | The row does not exist. | nil |
| `errors.Is(err, smartcache.ErrNilValue)` | Your loader returned `(nil, nil)`. Fix the loader. | nil |
| `errors.Is(err, smartcache.ErrCacheFailed)` | A cache failure. The loader succeeded. | valid |
| any other non-nil error | Your loader failed. Treat it as transient. | nil |

[error-handling.md](error-handling.md) explains the full error model.

### Negative caching

Negative caching remembers that a row does not exist. It protects the source of truth from repeated lookups of missing keys.

Set `NegativeTTL` in `smartcache.EntityOptions`, or use the manager option `smartcache.WithDefaultNegativeTTL`. A zero value turns it off.

With negative caching on, the first not-found read runs the loader and returns `ErrNotFound`. The cache stores a marker. Later reads return `ErrNotFound` with outcome `NegativeHit`, and the loader does not run.

With negative caching off, every not-found read runs the loader again.

smartcache caches only `ErrNotFound`. It never caches other loader errors. It never caches a `(nil, nil)` result.

### Concurrent reads share one load

By default, smartcache uses singleflight. Concurrent `GetByKey` calls for the same key on one cache run the loader once. Every waiting caller gets the same result or error.

A `Loaded` or `LoadedNotCached` result may be the same `*T` that other callers received. Treat it as read-only. Copy it before you change it.

```go
// renamed returns a changed copy and leaves the shared value alone.
func renamed(user *User, name string) *User {
	copied := *user
	copied.Name = name
	return &copied
}
```

A `Hit` result is different. Each call decodes a fresh value, so no other caller shares it.

To turn singleflight off, set `DisableSingleflight` in `EntityOptions`, or use `smartcache.WithDefaultDisableSingleflight`.

## Read many values with GetManyByKey

The signature is:

```go
func (c *Cache[T]) GetManyByKey(
	ctx context.Context,
	keys []string,
	loadMissing func(ctx context.Context, missing []string) (map[string]*T, error),
) (map[string]*T, error)
```

`GetManyByKey` returns no `Outcome`. It returns a map from key to value. Telemetry records the per-key outcomes.

```go
func readManyUsers(ctx context.Context, users *smartcache.Cache[User], ids []string) (map[string]*User, error) {
	found, err := users.GetManyByKey(ctx, ids, func(ctx context.Context, missing []string) (map[string]*User, error) {
		fmt.Println("loading", missing)
		out := make(map[string]*User, len(missing))
		for _, id := range missing {
			user, lErr := loadUser(ctx, id)
			if errors.Is(lErr, smartcache.ErrNotFound) {
				continue // leave the key out of the map
			}
			if lErr != nil {
				return nil, lErr
			}
			out[id] = user
		}
		return out, nil
	})
	switch {
	case err == nil:
	case errors.Is(err, smartcache.ErrCacheFailed):
		// found is valid. Only the cache failed.
		fmt.Println("cache problem, values are still valid:", err)
	case errors.Is(err, smartcache.ErrNilValue):
		return nil, fmt.Errorf("batch loader returned a nil entry: %w", err)
	default:
		return nil, err // your loader failed. found is nil.
	}

	for _, id := range ids {
		if user, ok := found[id]; ok {
			fmt.Println(id, user.Name)
		} else {
			fmt.Println(id, "not found")
		}
	}
	return found, nil
}
```

### How GetManyByKey works

1. smartcache removes duplicate keys. It keeps the order of first appearance.
2. It reads all keys from the cache. A plain cache uses one batch read when the store supports it. An alias-group cache reads one key at a time.
3. Cached values are served. Cached not-found markers are served as "not found".
4. It collects every other key into one slice. A key that fails to decode counts as a miss.
5. It calls `loadMissing` once with that slice. It never calls it once per key.
6. It caches each returned value. It ignores entries for keys it did not ask for.
7. It negative-caches each asked-for key that is absent from the returned map, when `NegativeTTL` is on.

If every key is cached, `loadMissing` does not run. An empty `keys` slice returns an empty map and a nil error.

A nil `loadMissing` is checked first, even when `keys` is empty. The call returns a nil map and an error that wraps `smartcache.ErrNilCallback`.

### Absent keys

`GetManyByKey` never returns `ErrNotFound`. A key that does not exist is simply missing from the result map. Your `loadMissing` signals "does not exist" by leaving the key out of the map it returns.

A nil map from `loadMissing` also means that no requested key exists.

### What GetManyByKey returns

| Situation | Map | Error |
|---|---|---|
| Every key cached, or loaded and cached | the found values | nil |
| Cache read, decode, or write fails | the found values | matches `ErrCacheFailed` |
| `loadMissing` returns an error | nil | the loader's error, wrapped with `%w` |
| `loadMissing` returns a nil entry for a key | nil | wraps `ErrNilValue` |
| `loadMissing` is nil | nil | wraps `ErrNilCallback` |

The loader's error comes back wrapped, so `errors.Is` and `errors.As` still match your own error. It never matches `ErrCacheFailed`, even if the cache failed too.

When `loadMissing` fails, the call returns a nil map. The keys that were already cached are discarded. A nil entry caches nothing, so the keys load again on the next call.

`GetManyByKey` is not deduplicated by singleflight. Two concurrent calls with overlapping missing keys can each call `loadMissing`.

## Read by alias with GetByAlias

An alias group lets one cached value answer to several lookup keys, such as an id and an email. [alias-groups.md](alias-groups.md) explains groups and how to register one.

The signature is:

```go
func (c *Cache[T]) GetByAlias(ctx context.Context, alias smartcache.AliasRef, loader smartcache.Loader[T]) (*T, smartcache.Outcome, error)
```

`smartcache.AliasRef` has two string fields, `Field` and `Value`. For example, `Field: "email"` and `Value: "ada@example.com"`.

```go
// readByEmail reads through an alias-group cache registered with smartcache.RegisterAliasGroup.
func readByEmail(ctx context.Context, accounts *smartcache.Cache[User], email string) (*User, error) {
	ref := smartcache.AliasRef{Field: "email", Value: email}
	user, _, err := accounts.GetByAlias(ctx, ref, func(context.Context) (*User, error) {
		for _, candidate := range db { // your own lookup by email
			if candidate.Email == email {
				return candidate, nil
			}
		}
		return nil, smartcache.ErrNotFound
	})
	if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) {
		return nil, err
	}
	return user, nil // valid when err is nil or matches ErrCacheFailed
}
```

`GetByAlias` follows the same contract as `GetByKey`, with these differences.

1. It returns `ErrNotAliasGroup` when the cache came from `Register` and not from `RegisterAliasGroup`. A nil loader returns `ErrNilCallback` before that check.
2. It returns `ErrEmptyAlias` when `Field` or `Value` is empty. The check runs after the two above and before the cache and the loader.
3. After a load, it reads the value's `CacheUniqueKey()` and registers the alias for that key.
4. If the loaded type has no unique key, the value is returned with `LoadedNotCached`. The error matches both `ErrCacheFailed` and `ErrNotUniqueKeyed`.
5. It does not write a not-found marker. A missing row runs the loader again on the next call.

## Related

- [concepts.md](concepts.md)
- [writing.md](writing.md)
- [deleting.md](deleting.md)
- [alias-groups.md](alias-groups.md)
- [error-handling.md](error-handling.md)
- [configuration.md](configuration.md)
- [reference.md](reference.md)
