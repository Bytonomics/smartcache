---
type: Explanation
title: "smartcache: Error handling"
---

# Error handling

This page explains which error a smartcache method returns and why.
It also shows how to branch on those errors in your code.

A callback is a function you pass to a method.
The callback kinds are a loader, a writer, a deleter, a keys deleter, and a `loadMissing` function.
The cache layer is everything between smartcache and the store.
It reads, decodes, encodes, writes and evicts entries, and derives keys from values.

## The rule

Every method follows the same five rules.

1. Your callback runs first. If it fails, its error is returned alone. It never matches `smartcache.ErrCacheFailed`. The error is unchanged, except in `GetManyByKey`, which adds context with `%w`.
2. If the cache layer fails, the method returns an error that matches `smartcache.ErrCacheFailed`. The error wraps the real cause, so `errors.Is` also matches the cause.
3. If `errors.Is(err, smartcache.ErrCacheFailed)` is true, your callback succeeded. Any value the method returned is valid.
4. If you build the manager with `smartcache.WithTolerateCacheFailures(handler)`, the handler receives each cache failure, and the method returns `nil`. Callback errors and argument errors are still returned and never reach the handler.
5. The library never logs. You decide what to log.

An argument error is a bug in the calling code. Examples are a nil callback or an empty key prefix.
An argument error never matches `smartcache.ErrCacheFailed`.
It is returned bare. The exception is `ErrNilCallback`, which is wrapped with the argument and method name.

One more rule covers wiring. `redisstore.New` panics with `redisstore.ErrKeyScannerRequired` when the connection cannot scan keys.
See [stores.md](stores.md).

## Why it works this way

A cache is an optimization. A broken cache must never lose a write that the source of truth accepted.
It must also never fail a read that the source of truth can answer.

So the callback always runs first, and its result always reaches you.
The cache failure is reported after that, as a separate error.

Dropping the cache failure would hide an outage.
Returning it as a plain failure would make you discard a good value.
The `smartcache.ErrCacheFailed` tag solves both.
It tells you that the callback worked and only the cache failed.

The error text names the failed operation and the cause.
For example, a failed write reads `smartcache: cache layer failed: write: <cause>`.
The operation is one of the `smartcache.CacheOperation` constants: `OperationRead`, `OperationWrite`, `OperationEvict`, `OperationEncode`, `OperationDecode` or `OperationKey`.

## What to do with an error

Check the error in this order.

1. If `err` is `nil`, use the value. Use the `Outcome` only for metrics.
2. If `errors.Is(err, smartcache.ErrNotFound)` is true, the row does not exist. The value is `nil`. Handle it as you handle a missing row without a cache.
3. If `errors.Is(err, smartcache.ErrCacheFailed)` is true, your callback succeeded. Use the value, then log the error or count it. For a delete, the row is gone. Do not run the deleter again.
4. If the error is one of the argument errors in the list below, fix the calling code. Retrying cannot help.
5. Any other error came from your callback. Handle it as you would without a cache.

When `err` is not `nil` and does not match `smartcache.ErrCacheFailed`, ignore the `Outcome`. It is a placeholder.

## Branching with errors.Is

This program reads a user and branches on each case.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

type User struct {
	ID   string
	Name string
}

// queryUser stands in for your source of truth read.
func queryUser(_ context.Context, id string) (*User, error) {
	return &User{ID: id, Name: "Ada"}, nil
}

func getUser(ctx context.Context, users *smartcache.Cache[User], id string) (*User, error) {
	user, outcome, err := users.GetByKey(ctx, id, func(ctx context.Context) (*User, error) {
		return queryUser(ctx, id)
	})
	switch {
	case err == nil:
		return user, nil
	case errors.Is(err, smartcache.ErrNotFound):
		return nil, fmt.Errorf("user %q does not exist: %w", id, err)
	case errors.Is(err, smartcache.ErrCacheFailed):
		// The loader succeeded, so user is valid. Only the cache failed.
		log.Printf("cache failed, outcome %s: %v", outcome, err)
		return user, nil
	default:
		return nil, fmt.Errorf("load user %q: %w", id, err)
	}
}

func main() {
	ctx := context.Background()
	mgr, err := smartcache.NewManager(memstore.New(), smartcache.WithDefaultTTL(time.Minute))
	if err != nil {
		log.Fatal(err)
	}
	users, err := smartcache.Register[User](mgr, "user", nil)
	if err != nil {
		log.Fatal(err)
	}
	user, err := getUser(ctx, users, "u1")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(user.Name)
}
```

## Tolerating cache failures

Some callers only care about the result of the source of truth.
`smartcache.WithTolerateCacheFailures(handler)` is off by default.
It applies to every cache registered on that manager, and you cannot set it per cache.
The `handler` is a `smartcache.CacheFailureHandler` and is required.
A nil handler makes `NewManager` return `smartcache.ErrNilCacheFailureHandler`.

With the option on, the manager calls `handler` once for each call that has a cache failure.
The handler gets a `smartcache.CacheFailure` with the cache name, the failed `Operation` and the error.
The method then returns `nil`. The returned value and the `Outcome` do not change.

When one call has several cache failures, the handler still runs once.
`CacheFailure.Operation` names the first failed operation, and `CacheFailure.Err` holds every failure, joined.
For example, a `GetByKey` whose read and write both fail reports `OperationRead`.

The handler runs on your goroutine, before the method returns.
It must be fast and must not panic, because the library does not recover from a panic.
Callback errors and argument errors never reach the handler.
`EvictByKeyPrefix` on a store that cannot delete by prefix returns `ErrPrefixEvictNotSupported` and does not call the handler.
`DeleteByKeyPrefix` on the same store does call the handler, because its deleter already ran. See [Prefix eviction errors](#prefix-eviction-errors).

```go
package main

import (
	"context"
	"fmt"
	"log"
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
	mgr, err := smartcache.NewManager(
		memstore.New(),
		smartcache.WithDefaultTTL(time.Minute),
		smartcache.WithTolerateCacheFailures(func(_ context.Context, f smartcache.CacheFailure) {
			log.Printf("cache %s failed at %s: %v", f.CacheName, f.Operation, f.Err)
		}),
	)
	if err != nil {
		log.Fatal(err)
	}
	users, err := smartcache.Register[User](mgr, "user", nil)
	if err != nil {
		log.Fatal(err)
	}
	user, outcome, err := users.PutByKey(ctx, "u1", func(context.Context) (*User, error) {
		return &User{ID: "u1", Name: "Ada"}, nil // your source of truth write
	})
	if err != nil {
		log.Fatal(err) // a writer error or an argument error
	}
	if outcome == smartcache.WrittenNotCached {
		log.Printf("write committed but not cached: %s", user.ID)
	}
	fmt.Println(user.Name, outcome)
}
```

## Outcomes and errors

An `Outcome` says how the cache served a call.
Three outcomes mean the callback worked and the cache did not.

| Outcome | Returned by | Error by default | Error when tolerated |
|---|---|---|---|
| `LoadedNotCached` | `GetByKey`, `GetByAlias` | matches `ErrCacheFailed` | `nil` |
| `WrittenNotCached` | `PutByKey`, `Put`, `PutAliased` | matches `ErrCacheFailed` | `nil` |
| `DeletedNotEvicted` | `DeleteByKey`, `Delete`, `DeleteManyByKey`, `DeleteByAlias`, `DeleteByKeyPrefix` | matches `ErrCacheFailed` | `nil` |

The other outcomes carry no cache failure.
`Hit`, `Written` and `Deleted` return `nil`.
`NegativeHit` returns `smartcache.ErrNotFound`.

`Loaded` can also come with an `ErrCacheFailed` error.
This happens when the read or decode failed, but the value was cached again afterwards.
The loader ran, so the value is valid.

`GetManyByKey` returns no `Outcome`. It reports cache failures through its error only.

## Behavior by method

The tests in `failure_contract_test.go` and `tolerate_test.go` check every rule below.
In each list, "matches `ErrCacheFailed`" means the error is `nil` when tolerated.

### Reads

- `GetByKey`, `GetByAlias` and `GetManyByKey` return `ErrNilCallback` for a nil loader or `loadMissing`. This check comes first. `GetManyByKey` returns a `nil` map, even when `keys` is empty.
- `GetByKey` runs the loader on a miss. It also runs the loader when the read fails or the cached bytes cannot be decoded. The cache failure is reported after the loader succeeds.
- `GetByKey` returns a loader error unchanged. The loader error wins over a failed read. A not-found error, even a wrapped one, is returned unchanged. A failed negative-cache write does not change it.
- `GetByKey` returns `ErrNilValue` when the loader returns `(nil, nil)`. It caches nothing.
- `GetByKey` returns the loaded value with an `ErrCacheFailed` error when a read, decode, encode or write fails. The outcome is `LoadedNotCached` if the encode or write failed, and `Loaded` otherwise.
- `GetByAlias` follows the same rules. A loaded value with an empty `CacheUniqueKey()` is returned with `LoadedNotCached`. The error matches both `ErrCacheFailed` and `ErrNotUniqueKeyed`.
- `GetByAlias` on a cache built with `Register` returns `ErrNotAliasGroup` bare.
- `GetByAlias` returns `ErrEmptyAlias` bare when the alias field or value is empty. It runs before the loader.
- `GetManyByKey` treats a key that cannot be read or decoded as a miss. It loads that key with `loadMissing`.
- `GetManyByKey` returns the full map and an `ErrCacheFailed` error when a read, decode or populate step fails.
- `GetManyByKey` returns a `loadMissing` error with added context and a `nil` map. The error matches the original with `errors.Is` and never matches `ErrCacheFailed`.
- `GetManyByKey` returns `ErrNilValue` and a `nil` map when `loadMissing` returns a `nil` entry. It caches nothing. A key that is absent from the returned map is a normal not-found answer.

### Writes

- `PutByKey`, `Put` and `PutAliased` return `ErrNilCallback` for a nil writer. This check comes first, before `ErrNotAliasGroup`. The writer does not run.
- `PutByKey` runs the writer first. A writer error is returned unchanged and nothing is cached.
- `PutByKey` returns `ErrNilValue` when the writer returns `(nil, nil)`.
- `PutByKey` returns the written value, the outcome `WrittenNotCached` and an `ErrCacheFailed` error when encoding or caching fails.
- `Put` derives the key from the value after the writer succeeds. If the key cannot be derived, the write has already committed. `Put` returns the value with `WrittenNotCached`. The error matches both `ErrCacheFailed` and `ErrNotUniqueKeyed`.
- `PutAliased` returns `ErrNotAliasGroup` bare on a plain cache. Otherwise it follows `PutByKey`.
- `PutAliased` returns `ErrEmptyAlias` bare when the alias field or value is empty. It checks before the writer runs, so nothing is written.
- `SetByKey`, `Set` and `SetAliased` return `ErrNilValue` for a `nil` value. They write nothing.
- `Set` also returns `ErrNotUniqueKeyed` bare when it cannot derive a key.
- `SetAliased` returns `ErrNotAliasGroup` bare on a plain cache.
- `SetAliased` returns `ErrEmptyAlias` bare when the alias field or value is empty. It writes nothing.
- A failed encode or write in the three `Set` methods returns an error that matches `ErrCacheFailed`.

### Evictions

- `EvictByKey`, `EvictManyByKey`, `Evict` and `EvictByAlias` return an error that matches `ErrCacheFailed` when the store fails.
- `EvictManyByKey` tries every key. It joins the failures into one error.
- `Evict` returns `ErrNilValue` or `ErrNotUniqueKeyed` bare when it cannot derive a key.
- `EvictByAlias` returns `ErrNotAliasGroup` bare on a plain cache.
- `EvictByAlias` returns `ErrEmptyAlias` bare when the alias field or value is empty. It evicts nothing.
- `EvictByKeyPrefix` returns `ErrEmptyKeyPrefix` or `ErrWildcardKeyPrefix` bare, before it does any work.
- `EvictByKeyPrefix` returns `ErrPrefixEvictNotSupported` bare when the store cannot delete by prefix. A refused or unknown Redis `SCAN` gives the same bare error. It does not match `ErrCacheFailed`.
- `EvictByKeyPrefix` returns the count removed so far and an `ErrCacheFailed` error. This happens when the store fails partway with any other error.

### Deletes

- Every delete method returns `ErrNilCallback` for a nil deleter or keys deleter. This check comes first. The deleter does not run.
- `DeleteByKey` runs the deleter. A deleter error is returned unchanged and the cache entry stays.
- `DeleteByKey` returns `DeletedNotEvicted` and an `ErrCacheFailed` error when the deleter succeeded but the eviction failed. The stale entry expires with its TTL.
- `Delete` derives the key first. If it cannot, it returns `ErrNilValue` or `ErrNotUniqueKeyed` bare and does not run the deleter.
- `DeleteManyByKey` returns a keys deleter error unchanged. It evicts nothing, even if the keys deleter also returned keys.
- `DeleteManyByKey` evicts every other key when one eviction fails. It then returns `DeletedNotEvicted` and an `ErrCacheFailed` error. An empty key list returns `Deleted`.
- `DeleteByAlias` returns `ErrNotAliasGroup` bare before the deleter runs.
- `DeleteByAlias` returns `ErrEmptyAlias` bare when the alias field or value is empty. It checks before the deleter runs.
- `DeleteByKeyPrefix` checks its arguments first. A nil deleter, an empty prefix and a wildcard prefix return their errors before the deleter runs.
- `DeleteByKeyPrefix` runs the deleter even when the store cannot delete by prefix. It does the same when Redis refuses `SCAN`. It then returns `DeletedNotEvicted`. The error matches both `ErrCacheFailed` and `ErrPrefixEvictNotSupported`.
- `DeleteByKeyPrefix` returns the count removed so far when the eviction fails partway.

## Argument errors

These errors are bugs in the calling code.
They never match `ErrCacheFailed`. Tolerating cache failures does not hide them, and the handler never receives them.

- `ErrNilCallback`: a callback argument is `nil`. See the three kinds of nil below.
- `ErrNilValue`: a value you pass is `nil`, or a callback returned no value. This includes a loader or writer that returns `(nil, nil)`.
- `ErrNotUniqueKeyed`: a value-derived method needs a key, but the type has no usable `CacheUniqueKey()`. `Put` and `GetByAlias` are the exception. After a successful Callback, they report this as a cache failure with `OperationKey`.
- `ErrNotAliasGroup`: an alias method ran on a cache built with `Register`.
- `ErrEmptyAlias`: the alias field or value is empty. `GetByAlias`, `PutAliased`, `SetAliased`, `EvictByAlias` and `DeleteByAlias` return it.
- `ErrEmptyKeyPrefix`: the key prefix is empty.
- `ErrWildcardKeyPrefix`: the key prefix contains `*`.
- `ErrPrefixEvictNotSupported`: a direct `EvictByKeyPrefix` call ran on a store that cannot delete by prefix. Redis refusing `SCAN` also gives this error. See [Prefix eviction errors](#prefix-eviction-errors).

### Three kinds of nil

| What is nil | Result |
|---|---|
| A value (`*T`), or a callback that returns no value | `ErrNilValue` |
| A callback (a function argument) | `ErrNilCallback` |
| The receiver (`*Cache` or `*Manager`) | The library does not check it. The call is a programming error and normally panics. |

`ErrNilCallback` covers every callback argument.

| Argument | Methods |
|---|---|
| `loader` | `GetByKey`, `GetByAlias` |
| `loadMissing` | `GetManyByKey` |
| `writer` | `PutByKey`, `Put`, `PutAliased` |
| `deleter` | `DeleteByKey`, `Delete`, `DeleteByAlias`, `DeleteByKeyPrefix` |
| `keysDeleter` | `DeleteManyByKey` |

The error wraps `ErrNilCallback`. Its text names the argument and the method.
For example: `smartcache: nil callback: loader passed to GetByKey`.

The library returns it before any callback or cache work.
It never matches `ErrCacheFailed`.
Tolerating cache failures does not change it.
The check comes first, before every other argument error.
It also runs before the `GetManyByKey` empty-keys shortcut.

## Prefix eviction errors

Redis prefix eviction scans keys with `SCAN`.
`redisstore` classifies a failed `SCAN`.
These two failures mean the connection cannot scan at all:

- Redis refuses the command with `NOPERM`. The ACL user lacks the `SCAN` command.
- The reply is `unknown command 'scan'`. A proxy does not forward `SCAN`.

Both match `ErrPrefixEvictNotSupported`.
The original Redis error stays reachable with `errors.Is`.
Any other `SCAN` error stays a plain cache failure. Examples are a timeout, a node that is down, or a canceled context.
This rule also holds for a `KeyScanner` that your own code wrote.

| Method | `SCAN` refused or unknown | Other `SCAN` error |
|---|---|---|
| `EvictByKeyPrefix` | `ErrPrefixEvictNotSupported`. Not `ErrCacheFailed`. | `ErrCacheFailed` |
| `DeleteByKeyPrefix` | `DeletedNotEvicted`. Matches `ErrPrefixEvictNotSupported` and `ErrCacheFailed`. | `DeletedNotEvicted`. Matches `ErrCacheFailed`. |

`DeleteByKeyPrefix` runs your deleter first.
So the row is already deleted from the source of truth.
The cached entries stay until their TTL ends.
With `WithTolerateCacheFailures`, the handler receives the `DeleteByKeyPrefix` error and the call returns `nil`. The outcome stays `DeletedNotEvicted`.
The `EvictByKeyPrefix` unsupported error is not tolerated.

Use `errors.Is(err, smartcache.ErrPrefixEvictNotSupported)` to tell two cases apart.
A match means fix the Redis ACL or the proxy.
No match means the failure may be transient.

A mid-scan failure on a plain cache keeps the keys already deleted from earlier pages.
The call returns the count so far with the error.
An alias group aborts before it evicts any record, and the count is 0.
[deleting.md](deleting.md) has the full rules.

## Writing callbacks

Do not return an error that wraps `smartcache.ErrCacheFailed` from a callback.
smartcache returns a callback error unchanged.
Your caller would then see `ErrCacheFailed` and wrongly conclude that the callback succeeded.

This can happen when a loader calls another smartcache cache.
The inner call may return an `ErrCacheFailed` error with a valid value.
Handle that error inside the loader. Log it or drop it, and return the value.

You can wrap your own errors with `%w` as usual.
The wrapped error is returned as you built it.

## Construction errors

Setup problems are returned or raised when you build the manager and the caches.

- `smartcache.NewManager` returns `ErrNilStore` for a `nil` store.
- `smartcache.NewManager` returns `ErrNilClock` for a `nil` clock, `ErrNilRandomSource` for a `nil` random source and `ErrNilCacheFailureHandler` for a `nil` handler.
- `smartcache.Register` returns `ErrEmptyName`, `ErrEmptyNamespace`, `ErrDuplicateName`, `ErrInvalidTTL` or `ErrInvalidJitterFraction` for invalid input.
- `smartcache.Register` and `smartcache.RegisterAliasGroup` panic with `ErrPointerType` when `T` is a pointer type. Use `Register[User]`, not `Register[*User]`.
- `smartcache.RegisterAliasGroup` panics when the store does not implement `AliasCacheStore`. The panic wraps `ErrAliasingNotSupported`. It also panics when `T` does not implement `UniqueKeyed`.
- `redisstore.New` panics with `redisstore.ErrKeyScannerRequired` when the connection cannot scan keys or is `nil`.
- `memstore.WithClock` panics with `ErrNilClock` for a `nil` clock.

## Related

- [concepts.md](concepts.md)
- [reading.md](reading.md)
- [writing.md](writing.md)
- [deleting.md](deleting.md)
- [alias-groups.md](alias-groups.md)
- [configuration.md](configuration.md)
- [stores.md](stores.md)
- [reference.md](reference.md)
