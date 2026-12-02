---
type: How-to
title: "smartcache: Write values through the cache"
---

# Write values through the cache

This page shows how to write values with a `smartcache.Cache[T]`. It covers `PutByKey`, `Put`, `SetByKey`, `Set`, `PutAliased`, and `SetAliased`.

A write method does one of two things. It runs your write function and then caches the result, or it only updates the cache.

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

// CacheUniqueKey makes *User a smartcache.UniqueKeyed. Put and Set need it.
func (u *User) CacheUniqueKey() string { return u.ID }

// db stands in for your source of truth.
var db = map[string]*User{}

// newUsers registers a cache with a one hour TTL.
func newUsers(mgr *smartcache.Manager) (*smartcache.Cache[User], error) {
	ttl := time.Hour
	return smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{TTL: &ttl})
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

	saved, err := createUser(ctx, users, "u_9", "Radia Perlman")
	if err != nil {
		panic(err)
	}
	fmt.Println(saved.Name)

	// The write cached the value, so this loader never runs.
	user, outcome, err := users.GetByKey(ctx, "u_9", func(context.Context) (*User, error) {
		return nil, errors.New("the loader must not run")
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(user.Name, outcome)

	if err := warm(ctx, users, &User{ID: "u_10", Name: "Margaret Hamilton"}); err != nil {
		panic(err)
	}
	if err := setUnkeyed(ctx, mgr); err != nil {
		panic(err)
	}
}
```

The program prints these lines:

```text
written Written
Radia Perlman
Radia Perlman Hit
true
```

## Write to the source of truth first with PutByKey

The signature is:

```go
func (c *Cache[T]) PutByKey(ctx context.Context, key string, writer smartcache.Writer[T]) (*T, smartcache.Outcome, error)
```

`Writer[T]` is `func(ctx context.Context) (*T, error)`. It persists the value to your source of truth, the system that holds the real data.

`PutByKey` works in this order.

1. If the writer is nil, it returns `smartcache.ErrNilCallback`. Nothing runs.
2. It calls your writer.
3. If the writer fails, it returns the writer's error unchanged. It does not touch the cache.
4. If the writer returns nil with no error, it returns `smartcache.ErrNilValue`.
5. It caches exactly the value the writer returned, under `key`.

```go
func createUser(ctx context.Context, users *smartcache.Cache[User], id, name string) (*User, error) {
	saved, outcome, err := users.PutByKey(ctx, id, func(context.Context) (*User, error) {
		user := &User{ID: id, Name: name}
		db[id] = user // your own INSERT
		return user, nil
	})
	switch {
	case err == nil:
		fmt.Println("written", outcome)
		return saved, nil
	case errors.Is(err, smartcache.ErrCacheFailed):
		// The write committed. saved is valid. Only the cache update failed.
		fmt.Println("saved but not cached:", outcome, err)
		return saved, nil
	case errors.Is(err, smartcache.ErrNilValue):
		return nil, fmt.Errorf("the writer returned nil: %w", err)
	default:
		return nil, err // the writer's own error
	}
}
```

### The writer contract

Return `(value, nil)` with a non-nil value when the write succeeds. Return exactly what you wrote, because smartcache caches that value. For example, return the row with the id and timestamps that your source of truth assigned.

Return `(nil, err)` when the write fails. smartcache returns your error unchanged. The cache is untouched. An older cached entry for the key stays until its TTL ends or you evict it.

Never return `(nil, nil)`. The call returns `ErrNilValue` and caches nothing. The writer has already run, so your change in the source of truth stands.

Do not return an error that wraps `smartcache.ErrCacheFailed` from a writer. smartcache returns your error unchanged, so the caller would misread it as a cache failure.

### Outcomes

Two `smartcache.Outcome` values apply to writes.

| Outcome | Meaning |
|---|---|
| `smartcache.Written` | The writer succeeded. The value is cached. |
| `smartcache.WrittenNotCached` | The writer succeeded. Caching the value failed. |

### What PutByKey returns

| Situation | Value | Outcome | Error |
|---|---|---|---|
| Writer succeeds, caching works | the value | `Written` | nil |
| Writer succeeds, encoding or caching fails | the value | `WrittenNotCached` | matches `ErrCacheFailed` |
| Writer returns an error | nil | `Written` (no meaning) | the writer's error, unchanged |
| Writer returns `(nil, nil)` | nil | `Written` (no meaning) | `ErrNilValue` |
| Writer is nil | nil | `Written` (no meaning) | `ErrNilCallback` |

The writer always runs first. When it fails, its error is returned alone. A writer error never matches `ErrCacheFailed`.

When caching fails after a successful write, smartcache returns the value with `WrittenNotCached`. The error matches `ErrCacheFailed` and wraps the cause. Check the error before the outcome, since the outcome has no meaning when the writer fails.

A failed cache update can leave an older entry in place. Call `EvictByKey` to remove it, or wait for the TTL. [deleting.md](deleting.md) covers eviction.

Pass `smartcache.WithTolerateCacheFailures(handler)` to the manager. The handler is required. It receives each cache failure once, and the call returns nil. The value and outcome stay the same. [configuration.md](configuration.md) covers manager options.

### Writes are never deduplicated

Reads share one loader call through singleflight. Writes never do. Two concurrent `PutByKey` calls for the same key run two writers. Sharing one would drop a write and lose data.

## Write to the source of truth first with Put

`Put` is the value-derived form of `PutByKey`.

```go
func (c *Cache[T]) Put(ctx context.Context, writer smartcache.Writer[T]) (*T, smartcache.Outcome, error)
```

It runs the writer and then reads the key from the returned value's `CacheUniqueKey()`. It caches the value under that key.

```go
func createUserDerived(ctx context.Context, users *smartcache.Cache[User], name string) (*User, error) {
	saved, outcome, err := users.Put(ctx, func(context.Context) (*User, error) {
		user := &User{ID: "u_11", Name: name}
		db[user.ID] = user // your own INSERT
		return user, nil
	})
	if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) {
		return nil, err // the writer's error, or ErrNilValue
	}
	fmt.Println("put", outcome)
	return saved, nil // valid when err is nil or matches ErrCacheFailed
}
```

A nil writer returns `ErrNilCallback`, the same as `PutByKey`. `Put` returns the same results as `PutByKey`, with one addition. The key can fail after the write has committed. This happens when `T` does not implement `smartcache.UniqueKeyed`, or when `CacheUniqueKey()` returns an empty string.

In that case `Put` returns the value with `WrittenNotCached`. The error matches both `ErrCacheFailed` and `ErrNotUniqueKeyed`. With `WithTolerateCacheFailures`, the handler receives this error and the call returns nil, so watch the outcome in that mode.

## Update only the cache with SetByKey and Set

`SetByKey` and `Set` update the cache and never call the source of truth. Use them when your own code already wrote the row and you want the cache to match.

```go
func (c *Cache[T]) SetByKey(ctx context.Context, key string, val *T) error
func (c *Cache[T]) Set(ctx context.Context, val *T) error
```

They return only an `error`. No external write happens, so there is no `Outcome`.

```go
func warm(ctx context.Context, users *smartcache.Cache[User], user *User) error {
	if err := users.SetByKey(ctx, user.ID, user); err != nil {
		return fmt.Errorf("set by key: %w", err)
	}
	// Set reads the key from user.CacheUniqueKey().
	if err := users.Set(ctx, user); err != nil {
		return fmt.Errorf("set: %w", err)
	}
	return nil
}
```

The rules are:

1. A nil value returns `ErrNilValue`. Nothing is cached.
2. A cache failure returns an error that matches `ErrCacheFailed`. With `WithTolerateCacheFailures` the handler receives it, and the call returns nil.
3. `Set` also returns `ErrNotUniqueKeyed` when `T` has no unique key or the key is empty. This error does not match `ErrCacheFailed`.
4. The new value replaces any entry under the key, including a cached not-found marker.

## Write an alias group entry with PutAliased and SetAliased

An alias group lets one cached value answer to several lookup keys. [alias-groups.md](alias-groups.md) explains groups and how to register one.

```go
func (c *Cache[T]) PutAliased(ctx context.Context, primaryKey string, alias smartcache.AliasRef, writer smartcache.Writer[T]) (*T, smartcache.Outcome, error)
func (c *Cache[T]) SetAliased(ctx context.Context, primaryKey string, alias smartcache.AliasRef, val *T) error
```

`PutAliased` is `PutByKey` plus one alias. It runs the writer and caches the value under `primaryKey`. It registers `alias` for that value.

`SetAliased` is `SetByKey` plus one alias. It never calls a writer.

```go
// saveByEmail saves to your source of truth, then to an alias-group cache registered with smartcache.RegisterAliasGroup.
func saveByEmail(ctx context.Context, accounts *smartcache.Cache[User], user *User) (*User, error) {
	ref := smartcache.AliasRef{Field: "email", Value: user.Email}
	saved, _, err := accounts.PutAliased(ctx, user.ID, ref, func(context.Context) (*User, error) {
		db[user.ID] = user // your own INSERT
		return user, nil
	})
	if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) {
		return nil, err
	}
	return saved, nil // valid when err is nil or matches ErrCacheFailed
}
```

Both methods share the error rules of their key-taking forms. Both return `ErrNotAliasGroup` when the cache came from `Register`. `PutAliased` returns it before the writer runs. A nil writer returns `ErrNilCallback`, checked first.
Both return `ErrEmptyAlias` when the alias field or value is empty. `PutAliased` checks it before the writer runs, so nothing is written. `SetAliased` checks it before the nil value.

## Key-taking and value-derived methods

smartcache offers two method families. They differ in how they get the cache key.

Key-taking methods have a `ByKey` suffix. You pass the key. They work for any `T`, including slices and maps.

Value-derived methods have no suffix. They read the key from the value. They need `T` to implement `smartcache.UniqueKeyed`.

```go
type UniqueKeyed interface {
	CacheUniqueKey() string
}
```

The unique key is a symbolic identity for the cached value. It does not have to equal the primary key of the source of truth. It may be a composite such as `"provider:subscriptionID"`.

smartcache checks the interface on `*T`. A method with a pointer receiver or a value receiver both work.

| Key-taking | Value-derived |
|---|---|
| `PutByKey(ctx, key, writer)` | `Put(ctx, writer)` |
| `SetByKey(ctx, key, val)` | `Set(ctx, val)` |

The delete family has the same split. [deleting.md](deleting.md) lists those methods.

A value-derived method returns `smartcache.ErrNotUniqueKeyed` when `T` does not implement `UniqueKeyed`, or when the key is an empty string. An empty key has no identity, so smartcache refuses it.

```go
// Tag does not implement UniqueKeyed.
type Tag struct {
	Name string
}

func setUnkeyed(ctx context.Context, mgr *smartcache.Manager) error {
	ttl := time.Hour
	tags, err := smartcache.Register[Tag](mgr, "tag", &smartcache.EntityOptions{TTL: &ttl})
	if err != nil {
		return err
	}
	err = tags.Set(ctx, &Tag{Name: "go"})
	fmt.Println(errors.Is(err, smartcache.ErrNotUniqueKeyed)) // true
	return tags.SetByKey(ctx, "go", &Tag{Name: "go"})         // key-taking methods work for any T
}
```

There is no value-derived read. A read needs the key before it can load, so use `GetByKey` or `GetByAlias`. [reading.md](reading.md) covers both.

## Through operation or cache-only operation

Each write and delete has a pair. One method is a Through operation: it runs your callback first. The other is a cache-only operation: it touches only the cache.

| Through operation (callback, then cache) | Cache-only operation |
|---|---|
| `PutByKey(key, writer)` | `SetByKey(key, val)` |
| `Put(writer)` | `Set(val)` |
| `PutAliased(primaryKey, alias, writer)` | `SetAliased(primaryKey, alias, val)` |
| `DeleteByKey(key, deleter)` | `EvictByKey(key)` |
| `Delete(val, deleter)` | `Evict(val)` |
| `DeleteManyByKey(keysDeleter)` | `EvictManyByKey(keys...)` |
| `DeleteByKeyPrefix(prefix, deleter)` | `EvictByKeyPrefix(prefix)` |
| `DeleteByAlias(alias, deleter)` | `EvictByAlias(alias)` |

Use the first column to run the change on your source of truth.
The callback runs first, so the cache changes only after it succeeds.

Use the second column when your own code already changed the source of truth, or when you only want to refresh or drop a cache entry.

Reads work the same way. `GetByKey`, `GetManyByKey`, and `GetByAlias` check the cache and call your loader on a miss. There is no cache-only read.

## Related

- [concepts.md](concepts.md)
- [reading.md](reading.md)
- [deleting.md](deleting.md)
- [alias-groups.md](alias-groups.md)
- [error-handling.md](error-handling.md)
- [configuration.md](configuration.md)
- [reference.md](reference.md)
