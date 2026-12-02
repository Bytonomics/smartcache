---
type: How-to
title: "smartcache: Stores"
---

# Stores

A store is the key-value service that holds cached bytes.
It is never your source of truth.
`smartcache.Cache[T]` encodes and decodes your values, so a store only sees keys and bytes.

This page shows how to pick a store, wire Redis, set a codec, and write your own store.

## The CacheStore interface

Every store implements `smartcache.CacheStore`.
You pass the store to `smartcache.NewManager`.

```go
type CacheStore interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	Exists(ctx context.Context, key string) (bool, error)
}
```

Each method has a contract.

- `Get` returns the stored bytes. It returns `smartcache.ErrStoreMiss` when the key is absent or expired. Any other error counts as a cache failure.
- `Set` stores `val` under `key`. A `ttl` above zero expires the key after `ttl`. A `ttl` of zero means no expiry. A negative `ttl` is up to the store. `memstore` treats it as no expiry. `redisstore` sends `-1` as `KEEPTTL`, which keeps the current expiry of an existing key, and sends any other negative value with no expiry option.
- `Delete` removes `key`. Deleting an absent key is not an error.
- `Exists` reports whether `key` is present and not expired.

`smartcache.ErrStoreMiss` is the only error that means a plain miss.
If `Get` returns a different error for a missing key, smartcache reports a cache failure.
See [error-handling.md](error-handling.md).

Treat keys as opaque strings.
Many goroutines share one store, so make it safe for concurrent use.
`memstore` copies bytes on `Set` and `Get`.
Do the same if your store shares memory.

## Optional interfaces

A store can add more capabilities.
smartcache detects each one with a type assertion.
You do not configure anything.
`smartcache.Register` checks for `BatchCacheStore` and `PrefixCacheStore`.
`smartcache.RegisterAliasGroup` checks for `AliasCacheStore`.

| Interface | Extra method | What it enables | Without it |
|---|---|---|---|
| `BatchCacheStore` | `GetMany` | `GetManyByKey` on a plain cache reads all keys in one round trip. An alias-group cache always reads one key at a time | `GetManyByKey` reads one key at a time |
| `PrefixCacheStore` | `DeleteByPrefix` | `EvictByKeyPrefix` and `DeleteByKeyPrefix` on plain caches | These methods report `ErrPrefixEvictNotSupported` |
| `AliasCacheStore` | `AliasGroup` | `RegisterAliasGroup` | `RegisterAliasGroup` panics with `ErrAliasingNotSupported` |
| `PrefixAliasOps` | `EvictByPrimaryPrefix` | `EvictByKeyPrefix` and `DeleteByKeyPrefix` on alias-group caches | These methods report `ErrPrefixEvictNotSupported` |

### BatchCacheStore

```go
type BatchCacheStore interface {
	CacheStore
	GetMany(ctx context.Context, keys []string) (map[string][]byte, error)
}
```

`GetMany` returns the bytes of the keys that are present.
It omits absent and expired keys from the map.
A miss is never an error here.
If `GetMany` returns an error, `GetManyByKey` treats every key as a miss and returns an `ErrCacheFailed` error.

### PrefixCacheStore

```go
type PrefixCacheStore interface {
	CacheStore
	DeleteByPrefix(ctx context.Context, keyPrefix string) (int64, error)
}
```

`DeleteByPrefix` removes every key that starts with `keyPrefix`.
It returns how many keys it removed.
The prefix is literal.
Treat every character in it as plain text, never as a glob pattern.
Implementations often scan the keyspace, so use prefix deletion for rare bulk work only.

A store can fail to scan at run time.
It can then return an error that wraps `smartcache.ErrPrefixEvictNotSupported`.
The cache then returns that error without the `ErrCacheFailed` tag.
`DeleteByKeyPrefix` still runs your deleter first and adds the tag.
`redisstore` does this for a refused `SCAN`. See [redisstore](#redisstore).

### AliasCacheStore

An alias-group cache holds one value that you can look up by several keys.
See [alias-groups.md](alias-groups.md) and [1-alias-cache-design.md](1-alias-cache-design.md).

```go
type AliasCacheStore interface {
	CacheStore
	AliasGroup(namespace string, mode AliasMode) AliasOps
}
```

`AliasGroup` is a factory.
It receives the namespace of the cache and the slot mode.
It returns an `AliasOps` handle.
The handle owns all key math for that cache.

`smartcache.AliasMode` has two values.
`smartcache.AliasColocated` is the default.
`smartcache.AliasSharded` is the other.

`AliasOps` has six methods.
A miss is signalled with `smartcache.ErrStoreMiss`.

```go
type AliasOps interface {
	GetValue(ctx context.Context, primary string) ([]byte, error)
	SetValue(ctx context.Context, primary string, val []byte, ttl time.Duration) error
	EvictByPrimary(ctx context.Context, primary string) error
	GetByAlias(ctx context.Context, ref AliasRef) ([]byte, error)
	SetByAlias(ctx context.Context, primary string, ref AliasRef, val []byte, ttl time.Duration) error
	EvictByAlias(ctx context.Context, ref AliasRef) error
}
```

An `AliasRef` has a non-empty field and a non-empty value.
`Cache` rejects an empty one with `smartcache.ErrEmptyAlias` before it calls the handle.
Call `ref.Validate()` first in `GetByAlias`, `SetByAlias` and `EvictByAlias`, so a caller who uses the handle directly gets the same error.
`memstore` and both `redisstore` modes do this.

The handle can also implement `smartcache.PrefixAliasOps`.
It embeds `AliasOps` and adds one method.

```go
type PrefixAliasOps interface {
	AliasOps
	EvictByPrimaryPrefix(ctx context.Context, primaryPrefix string) (int64, error)
}
```

`EvictByPrimaryPrefix` removes every record whose primary key starts with the literal prefix.
It also removes the alias pointers of each record.
It returns the number of records removed.

## memstore

`memstore.New(opts ...memstore.Option)` returns an in-process store.
Use it for tests and light use.
It does not share entries between processes.

`memstore.WithClock(clock)` sets the `smartcache.Clock` that stamps and checks expiry. The default is `smartcache.SystemClock`.
Without it, `memstore` expires entries by the system clock.
A nil clock panics with `smartcache.ErrNilClock`.
Pass a fake clock in tests to expire entries without waiting.

It implements `BatchCacheStore`, `PrefixCacheStore` and `AliasCacheStore`.
Its alias handle implements `PrefixAliasOps`.
It has one alias implementation for both modes, because one process has no cluster slots.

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
	mgr, err := smartcache.NewManager(memstore.New(), smartcache.WithDefaultTTL(time.Minute))
	if err != nil {
		log.Fatal(err)
	}
	users, err := smartcache.Register[User](mgr, "user", nil)
	if err != nil {
		log.Fatal(err)
	}
	if err := users.SetByKey(ctx, "u1", &User{ID: "u1", Name: "Ada"}); err != nil {
		log.Fatal(err)
	}
	user, outcome, err := users.GetByKey(ctx, "u1", func(context.Context) (*User, error) {
		return nil, smartcache.ErrNotFound
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(user.Name, outcome)
}
```

## redisstore

`redisstore.New(conn redisstore.RedisConn)` returns a `smartcache.CacheStore` backed by Redis.
It uses the go-redis v9 client library.
The store implements all four capabilities in the table above.
`GetMany` uses one `MGET`.
`DeleteByPrefix` scans for keys and then sends one `DEL` per key, so a cluster never sees a cross-slot command.
Both alias modes are available.

`redisstore.RedisConn` is the small slice of the go-redis API that the store calls.
It has the methods `Get`, `Set`, `Del`, `Exists`, `MGet` and `Eval`.
A go-redis client satisfies it.

### Add a key scanner

Prefix deletion needs to scan keys.
So `redisstore.New` also requires the connection to implement `redisstore.KeyScanner`.
A raw go-redis client does not.
`redisstore.New` panics with `redisstore.ErrKeyScannerRequired` when the scanner is missing or the connection is `nil`.
This is a wiring error, so it fails at construction.

```go
type KeyScanner interface {
	ScanKeys(ctx context.Context, match string, fn func(keys []string) error) error
}
```

An implementation of `ScanKeys` must keep this contract.

- It calls `fn` with batches of every key that matches the Redis glob pattern `match`.
- It visits every node of a cluster.
- It never calls `fn` concurrently.
- It stops and returns the first error that `fn` returns.
- The keys it passes to `fn` use the same key space as the other `RedisConn` methods. If your connection adds its own key prefix, apply it to `match` and remove it from the keys.

`redisstore.ScanAll` does the scanning for you.
Wrap your client and call `ScanAll` from `ScanKeys`.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/redisstore"
)

type User struct {
	ID   string
	Name string
}

// goRedisAdapter wraps a go-redis client so that it also implements redisstore.KeyScanner.
type goRedisAdapter struct{ *redis.Client }

// ScanKeys scans the keys that match the pattern, through redisstore.ScanAll.
func (a goRedisAdapter) ScanKeys(ctx context.Context, match string, fn func(keys []string) error) error {
	return redisstore.ScanAll(ctx, a.Client, match, fn)
}

func main() {
	ctx := context.Background()
	rdb := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer func() { _ = rdb.Close() }()

	mgr, err := smartcache.NewManager(redisstore.New(goRedisAdapter{rdb}), smartcache.WithDefaultTTL(time.Hour))
	if err != nil {
		log.Fatal(err)
	}
	users, err := smartcache.Register[User](mgr, "user", nil)
	if err != nil {
		log.Fatal(err)
	}
	if err := users.SetByKey(ctx, "tenant-a::u1", &User{ID: "tenant-a::u1", Name: "Ada"}); err != nil {
		log.Fatal(err)
	}
	removed, err := users.EvictByKeyPrefix(ctx, "tenant-a::")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("removed", removed)
}
```

The snippet needs a running Redis at `localhost:6379`.

### Scanning a cluster

`ScanAll` takes a `redis.UniversalClient`.
Its behavior depends on the client type.

- A `*redis.ClusterClient` is scanned on every master node. The nodes are scanned concurrently.
- Any other client is scanned once.
- `ScanAll` serializes the calls to `fn`, so `fn` never runs concurrently.
- The first error that `fn` returns stops the scan on every node.
- A failed `SCAN` on a cluster names the failing node: `redisstore: scan node <addr>: <cause>`.
- A failed `SCAN` on a single node reads `redisstore: scan: <cause>`.
- The cause stays reachable with `errors.Is`.
- Each `SCAN` call sends a `COUNT` hint of 100. A batch can still hold more or fewer keys.

For a cluster, embed `redis.UniversalClient` in the adapter and pass your cluster client to it.
A `*redis.ClusterClient` implements `redis.UniversalClient`.

```go
import (
	"context"

	"github.com/redis/go-redis/v9"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/redisstore"
)

// scanConn adds ScanKeys to any go-redis client, including a cluster client.
type scanConn struct{ redis.UniversalClient }

// ScanKeys scans every master node when the client is a *redis.ClusterClient.
func (c scanConn) ScanKeys(ctx context.Context, match string, fn func(keys []string) error) error {
	return redisstore.ScanAll(ctx, c.UniversalClient, match, fn)
}

// newClusterStore builds a store over a Redis Cluster.
func newClusterStore(addrs []string) smartcache.CacheStore {
	cluster := redis.NewClusterClient(&redis.ClusterOptions{Addrs: addrs})
	return redisstore.New(scanConn{cluster})
}
```

### When Redis refuses SCAN

The Redis ACL user needs the `SCAN` command.
Without it, prefix eviction cannot run.

`redisstore` classifies every error from `ScanKeys` during prefix eviction.
This covers your own `KeyScanner` adapter too, so the adapter needs no extra code.

| `SCAN` error | Result |
|---|---|
| `NOPERM` permission refusal | Matches `smartcache.ErrPrefixEvictNotSupported` |
| Reply `unknown command 'scan'` (a proxy that does not forward `SCAN`) | Matches `smartcache.ErrPrefixEvictNotSupported` |
| Any other error | Stays generic. Matches `smartcache.ErrCacheFailed` only. |

Other errors include a timeout, a node that is down, or a canceled context.
The reply must name `scan` exactly.
An unknown `hscan`, or another command's error, does not match.
The original Redis error stays reachable with `errors.Is`.

`EvictByKeyPrefix` returns the unsupported error without `smartcache.ErrCacheFailed`.
`DeleteByKeyPrefix` runs your deleter first, then returns `DeletedNotEvicted`.
Its error matches both `smartcache.ErrPrefixEvictNotSupported` and `smartcache.ErrCacheFailed`.
The row in the source of truth is gone, and cached entries stay until their TTL ends.
[deleting.md](deleting.md) has the partial-count rules.

## Codec

A codec turns your value into bytes and back.
The default codec uses `encoding/json`.
Set your own codec for speed, a compact format, compression or encryption.

```go
type Codec interface {
	Marshal(v any) ([]byte, error)
	Unmarshal(data []byte, v any) error
}
```

`Cache[T]` passes a `*T` to both methods.
A codec that compresses or encrypts wraps another codec.
On `Marshal`, encode first, then compress or encrypt.
On `Unmarshal`, reverse those steps.

There are two ways to set a codec.

- Set `smartcache.EntityOptions.Codec` to change one cache.
- Pass `smartcache.WithDefaultCodec(codec)` to `smartcache.NewManager` to change every cache on the manager.

A cache without its own codec uses the manager default.
If neither is set, it uses JSON.

This program sets an `encoding/gob` codec as the manager default.

```go
package main

import (
	"bytes"
	"context"
	"encoding/gob"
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

// gobCodec encodes values with encoding/gob.
type gobCodec struct{}

// Marshal encodes v as gob.
func (gobCodec) Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Unmarshal decodes gob bytes into v.
func (gobCodec) Unmarshal(data []byte, v any) error {
	return gob.NewDecoder(bytes.NewReader(data)).Decode(v)
}

func main() {
	ctx := context.Background()
	mgr, err := smartcache.NewManager(
		memstore.New(),
		smartcache.WithDefaultTTL(time.Minute),
		smartcache.WithDefaultCodec(gobCodec{}),
	)
	if err != nil {
		log.Fatal(err)
	}
	users, err := smartcache.Register[User](mgr, "user", nil)
	if err != nil {
		log.Fatal(err)
	}
	if err := users.SetByKey(ctx, "u1", &User{ID: "u1", Name: "Ada"}); err != nil {
		log.Fatal(err)
	}
	user, outcome, err := users.GetByKey(ctx, "u1", func(context.Context) (*User, error) {
		return nil, smartcache.ErrNotFound
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(user.Name, outcome)
}
```

A codec failure is a cache failure.
An encode error returns an error that matches `smartcache.ErrCacheFailed`.
A decode error on a cached entry makes smartcache run your loader instead.
See [error-handling.md](error-handling.md).

## Adapt another cache library

You can back `Cache[T]` with any Go cache, such as an LRU or an existing in-process cache.
Write a small type that implements `smartcache.CacheStore` and calls that library.
This is how `memstore` and `redisstore` work.

`Get` must return `smartcache.ErrStoreMiss` for a missing key.
Do not return the other library's own miss value.
smartcache would report that value as a cache failure.

This adapter wraps a library that has `Get`, `Set` and `Delete` on byte slices.

```go
import (
	"context"
	"time"

	"github.com/Bytonomics/smartcache"
)

// byteCache is the part of your cache library that the adapter needs.
type byteCache interface {
	Get(key string) ([]byte, bool)
	Set(key string, val []byte, ttl time.Duration)
	Delete(key string)
}

// adapter implements smartcache.CacheStore over a byteCache.
type adapter struct{ c byteCache }

var _ smartcache.CacheStore = adapter{}

// Get returns the bytes for key, or smartcache.ErrStoreMiss when the key is absent.
func (a adapter) Get(_ context.Context, key string) ([]byte, error) {
	v, ok := a.c.Get(key)
	if !ok {
		return nil, smartcache.ErrStoreMiss
	}
	return v, nil
}

// Set stores val under key. A ttl of zero means no expiry. A negative ttl is up to the store.
func (a adapter) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	a.c.Set(key, val, ttl)
	return nil
}

// Delete removes key. Removing an absent key is not an error.
func (a adapter) Delete(_ context.Context, key string) error {
	a.c.Delete(key)
	return nil
}

// Exists reports whether key is present.
func (a adapter) Exists(_ context.Context, key string) (bool, error) {
	_, ok := a.c.Get(key)
	return ok, nil
}
```

Pass `adapter{c: yourCache}` to `smartcache.NewManager`.
Add `GetMany` if your library can read many keys at once.
Add `DeleteByPrefix` if it can delete by prefix.
Add `AliasGroup` only if you need `RegisterAliasGroup`.

## Related

- [concepts.md](concepts.md)
- [reading.md](reading.md)
- [writing.md](writing.md)
- [deleting.md](deleting.md)
- [alias-groups.md](alias-groups.md)
- [error-handling.md](error-handling.md)
- [configuration.md](configuration.md)
- [reference.md](reference.md)
- [1-alias-cache-design.md](1-alias-cache-design.md)
