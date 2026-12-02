---
type: How-to
title: "smartcache: Alias groups"
---

# Alias groups

This guide shows how to cache one value that callers look up by several keys.
It covers registering the cache, writing and reading aliases, and removing a record with all its aliases.

## When to use an alias group

Some records have more than one lookup key.
A user can be found by id, by email, and by slug.
With a plain cache you would store the value under three keys.
You would also have to evict all three on every change.
Forget one, and a lookup by that key serves stale data until the TTL ends.

An alias group stores the value once and tracks the lookup keys for you.
Each extra lookup key is an alias, described by a `smartcache.AliasRef`.
A write, evict, or delete through any key of the record keeps the others consistent.
Evicting through the email also removes the id and slug views.

Use a plain cache from `smartcache.Register` when a value has one lookup key.
Use an alias group when a value has several.

## Register an alias group

`smartcache.RegisterAliasGroup` builds the cache.
It takes the same arguments as `smartcache.Register`.

```go
func RegisterAliasGroup[T any](m *Manager, name string, opts *EntityOptions) (*Cache[T], error)
```

The type `T` must implement `smartcache.UniqueKeyed`.
This interface has one method.

```go
type UniqueKeyed interface {
	CacheUniqueKey() string
}
```

`CacheUniqueKey()` returns the primary key of the record.
The key can be composite, such as `provider:subscriptionID`.
It does not have to equal the primary key of your source of truth.
The library reads it when it must learn the primary key from a value, for example on a `GetByAlias` miss.

`RegisterAliasGroup` panics at startup, not at first use, for three mistakes.

| Mistake | Panic value |
|---|---|
| `T` is a pointer type, such as `RegisterAliasGroup[*User]` | An error that wraps `smartcache.ErrPointerType` |
| The manager's store does not support alias groups | An error that wraps `smartcache.ErrAliasingNotSupported` |
| `T` does not implement `UniqueKeyed` | An error with a message that names `CacheUniqueKey() string` |

`memstore` and `redisstore` both support alias groups.
For a custom store, see [stores.md](./stores.md).

`smartcache.ErrNotUniqueKeyed` is a returned error, not a panic.
It appears when a value reaches the cache with an empty `CacheUniqueKey()`.
It also appears when a value-derived method such as `Evict` or `Delete` cannot derive a key.

## Setup for the snippets

Put this setup and every snippet below in one `main` package.
The three source-of-truth functions stand in for your own code.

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
	ID    string
	Name  string
	Email string
}

func (u *User) CacheUniqueKey() string { return u.ID }

func saveUser(ctx context.Context, u *User) error { return nil }

func deleteUser(ctx context.Context, id string) error { return nil }

func loadUserByEmail(ctx context.Context, email string) (*User, error) {
	return nil, smartcache.ErrNotFound
}

func main() {
	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		panic(err)
	}
	ttl := time.Hour
	users, err := smartcache.RegisterAliasGroup[User](mgr, "user", &smartcache.EntityOptions{TTL: &ttl})
	if err != nil {
		panic(err)
	}
	if err := putUser(context.Background(), users, &User{ID: "u_123", Name: "Ada", Email: "ada@example.com"}); err != nil {
		panic(err)
	}
}
```

## Name an alias

An `AliasRef` has two fields.
`Field` names the kind of lookup key, such as `email`.
`Value` is the key itself, such as `ada@example.com`.
Both must be non-empty, or every alias method returns `ErrEmptyAlias`.

```go
type AliasRef struct {
	Field string
	Value string
}
```

## One alias per field

A record holds at most one value for each field.
If you register `email` again for the same primary key, the new value replaces the old one.
The old email then stops resolving.

If an alias value already belongs to a different record, it moves to the new record.
Take two users who share one email.
The second `PutAliased` call takes the email.
Evicting the first user later does not remove the alias from the second.

To give one record several aliases, use a different field for each.
A record can have an `email` alias and a `slug` alias at once.

## Write an alias

### PutAliased

`PutAliased` runs your writer, caches the value under the primary key, and registers one alias.
It is the alias-aware form of `PutByKey`.
Call it once for each alias, as your code first needs each lookup path.

```go
func putUser(ctx context.Context, users *smartcache.Cache[User], u *User) error {
	email := smartcache.AliasRef{Field: "email", Value: u.Email}
	_, outcome, err := users.PutAliased(ctx, u.ID, email, func(ctx context.Context) (*User, error) {
		if err := saveUser(ctx, u); err != nil {
			return nil, err
		}
		return u, nil
	})
	if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) {
		return err
	}
	fmt.Println(outcome)
	return nil
}
```

The outcome is `Written` or `WrittenNotCached`.
A writer error is returned unchanged and nothing is cached.
A writer that returns `(nil, nil)` gives `smartcache.ErrNilValue`.
A nil writer gives `smartcache.ErrNilCallback`, before the alias check and before any work.
An empty alias field or value gives `smartcache.ErrEmptyAlias` before the writer runs, so nothing is written.
The library uses the `primaryKey` you pass.
It does not compare it with `CacheUniqueKey()`, so pass the same string.

### SetAliased

`SetAliased` registers an alias for a value you already hold.
It runs no writer and returns only an `error`.

```go
func setUser(ctx context.Context, users *smartcache.Cache[User], u *User) error {
	email := smartcache.AliasRef{Field: "email", Value: u.Email}
	return users.SetAliased(ctx, u.ID, email, u)
}
```

An empty alias field or value returns `smartcache.ErrEmptyAlias`.
A nil value returns `smartcache.ErrNilValue`, after the alias check.

## Read through an alias

`GetByAlias` is the alias-aware form of `GetByKey`.
On a hit it returns the cached value.
On a miss it runs your loader, reads `CacheUniqueKey()` from the result, and registers the alias for it.
A first lookup by email warms the cache the way a first `GetByKey` by id would.

```go
func readByEmail(ctx context.Context, users *smartcache.Cache[User], email string) (*User, error) {
	ref := smartcache.AliasRef{Field: "email", Value: email}
	user, outcome, err := users.GetByAlias(ctx, ref, func(ctx context.Context) (*User, error) {
		return loadUserByEmail(ctx, email)
	})
	if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) {
		return nil, err // includes smartcache.ErrNotFound
	}
	fmt.Println(user.Name, outcome)
	return user, nil
}
```

The outcomes are the read outcomes from [reading.md](./reading.md): `Hit`, `Loaded`, `LoadedNotCached`, and `NegativeHit`.
Signal "does not exist" by returning `smartcache.ErrNotFound` from the loader.
A nil loader returns `smartcache.ErrNilCallback`, before the alias check.
An empty alias field or value returns `smartcache.ErrEmptyAlias` before the loader runs.

If the loaded value has an empty `CacheUniqueKey()`, the value is still returned.
The outcome is `LoadedNotCached`.
The error matches both `smartcache.ErrCacheFailed` and `smartcache.ErrNotUniqueKeyed`.

Primary-key methods still work on an alias group.
`GetByKey`, `PutByKey`, and `SetByKey` take the primary key.
A value cached under the primary key is what every alias reads next.
There is no separate update-by-alias method.

## Evict through an alias

`EvictByAlias` removes the record and every alias of it.
It touches only the cache.

```go
func evictByEmail(ctx context.Context, users *smartcache.Cache[User], email string) error {
	return users.EvictByAlias(ctx, smartcache.AliasRef{Field: "email", Value: email})
}
```

If the alias is not cached, nothing is evicted and the error is nil.
`EvictByKey` and `Evict` on an alias group also remove the whole record with all its aliases.

## Delete through an alias

`DeleteByAlias` runs your deleter first.
If the deleter succeeds, it evicts the record and all its aliases.
It is the alias-aware form of `DeleteByKey`.

```go
func deleteByEmail(ctx context.Context, users *smartcache.Cache[User], id, email string) error {
	ref := smartcache.AliasRef{Field: "email", Value: email}
	outcome, err := users.DeleteByAlias(ctx, ref, func(ctx context.Context) error {
		return deleteUser(ctx, id)
	})
	if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) {
		return err
	}
	fmt.Println(outcome)
	return nil
}
```

The checks run in this order.
A nil deleter returns an error that wraps `smartcache.ErrNilCallback`.
A cache from `Register` returns `smartcache.ErrNotAliasGroup`.
An empty alias field or value returns `smartcache.ErrEmptyAlias`.
All three return before the deleter runs.
A deleter error is returned alone and nothing is evicted.
A failed eviction after a successful delete gives `DeletedNotEvicted` with an error that matches `smartcache.ErrCacheFailed`.
With `smartcache.WithTolerateCacheFailures(handler)` the handler receives that error once, and the call returns nil.
The full rules are in [deleting.md](./deleting.md).

## Choose a slot mode

On Redis Cluster, each key lives in a hash slot, and each slot lives on one node.
`smartcache.AliasMode` decides how the keys of an alias group spread over the slots.
Set it per cache with `EntityOptions.AliasMode`.
When it is nil, the cache uses `smartcache.AliasColocated`.
The mode is fixed when you register the cache.

```go
func registerSharded(mgr *smartcache.Manager) (*smartcache.Cache[User], error) {
	mode := smartcache.AliasSharded
	ttl := time.Hour
	return smartcache.RegisterAliasGroup[User](mgr, "user", &smartcache.EntityOptions{
		TTL:       &ttl,
		AliasMode: &mode,
	})
}
```

The public methods behave the same in both modes.
Only slot placement, round trips, and atomicity differ.

| | `AliasColocated` (default) | `AliasSharded` |
|---|---|---|
| Slots | One slot for the whole cache | One slot per record and one per alias |
| `GetByAlias` | One atomic server script | Two steps: resolve the alias, then a validated read |
| Writes and evicts | One atomic script for the whole cascade | The record changes atomically. Alias pointers are best effort and heal themselves. |
| Stale reads | None | None, because each alias read is validated |
| Hot spot on a cluster | Yes, the whole cache sits on one node | No |
| Best for | Single-instance Redis, or small or low-traffic caches | A cluster with a large or busy cache |

Use `AliasColocated` on a single Redis instance.
Use `AliasSharded` on Redis Cluster when the cache is large or busy.
`AliasColocated` is still correct on a cluster.
It only concentrates that cache's traffic on one node.

`memstore` runs in one process and has no slots.
Both modes behave the same there.

## Errors

| Error | When |
|---|---|
| `smartcache.ErrNotAliasGroup` | An alias method (`GetByAlias`, `PutAliased`, `SetAliased`, `EvictByAlias`, `DeleteByAlias`) is called on a cache built with `Register`. |
| `smartcache.ErrEmptyAlias` | An alias method got an `AliasRef` with an empty `Field` or `Value`. It is returned bare, before any callback or store work. |
| `smartcache.ErrAliasingNotSupported` | The panic value of `RegisterAliasGroup` when the store has no alias support. |
| `smartcache.ErrNotUniqueKeyed` | A value has an empty `CacheUniqueKey()`, or a value-derived method cannot derive a key. |
| `smartcache.ErrNilValue` | A writer or loader returned `(nil, nil)`, or you passed a nil value to `SetAliased`. |
| `smartcache.ErrNilCallback` | `GetByAlias`, `PutAliased` or `DeleteByAlias` got a nil loader, writer or deleter. The check runs first. |

Use `errors.Is` to test each one.

## Design details

For the full design, including the key layout and the trade-offs between the two modes, read [1-alias-cache-design.md](./1-alias-cache-design.md).

## Related

- [concepts.md](./concepts.md)
- [reading.md](./reading.md)
- [writing.md](./writing.md)
- [deleting.md](./deleting.md)
- [error-handling.md](./error-handling.md)
- [configuration.md](./configuration.md)
- [stores.md](./stores.md)
- [reference.md](./reference.md)
- [1-alias-cache-design.md](./1-alias-cache-design.md)
