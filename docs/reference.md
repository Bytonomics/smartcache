---
type: Reference
title: "smartcache: API reference"
---

# smartcache: API reference

Exact signatures, outcomes, and errors. Methods on `Cache[T]` are shown without the receiver `(c *Cache[T])`.

## Method index

| Name | Signature | Through operation | Returns |
|---|---|---|---|
| `GetByKey` | `GetByKey(ctx context.Context, key string, loader Loader[T]) (*T, Outcome, error)` | Yes, on a miss | Value, how it was served, error |
| `GetManyByKey` | `GetManyByKey(ctx context.Context, keys []string, loadMissing func(ctx context.Context, missing []string) (map[string]*T, error)) (map[string]*T, error)` | Yes, on misses | Map of found values, error |
| `PutByKey` | `PutByKey(ctx context.Context, key string, writer Writer[T]) (*T, Outcome, error)` | Yes | Written value, outcome, error |
| `SetByKey` | `SetByKey(ctx context.Context, key string, val *T) error` | No | Error |
| `EvictByKey` | `EvictByKey(ctx context.Context, key string) error` | No | Error |
| `EvictManyByKey` | `EvictManyByKey(ctx context.Context, keys ...string) error` | No | Joined error |
| `EvictByKeyPrefix` | `EvictByKeyPrefix(ctx context.Context, keyPrefix string) (int64, error)` | No | Count removed, error |
| `Put` | `Put(ctx context.Context, writer Writer[T]) (*T, Outcome, error)` | Yes | Written value, outcome, error |
| `Set` | `Set(ctx context.Context, val *T) error` | No | Error |
| `Evict` | `Evict(ctx context.Context, val *T) error` | No | Error |
| `GetByAlias` | `GetByAlias(ctx context.Context, alias AliasRef, loader Loader[T]) (*T, Outcome, error)` | Yes, on a miss | Value, how it was served, error |
| `PutAliased` | `PutAliased(ctx context.Context, primaryKey string, alias AliasRef, writer Writer[T]) (*T, Outcome, error)` | Yes | Written value, outcome, error |
| `SetAliased` | `SetAliased(ctx context.Context, primaryKey string, alias AliasRef, val *T) error` | No | Error |
| `EvictByAlias` | `EvictByAlias(ctx context.Context, alias AliasRef) error` | No | Error |
| `DeleteByKey` | `DeleteByKey(ctx context.Context, key string, deleter Deleter) (Outcome, error)` | Yes | Outcome, error |
| `Delete` | `Delete(ctx context.Context, val *T, deleter Deleter) (Outcome, error)` | Yes | Outcome, error |
| `DeleteManyByKey` | `DeleteManyByKey(ctx context.Context, keysDeleter KeysDeleter) (Outcome, error)` | Yes | Outcome, error |
| `DeleteByAlias` | `DeleteByAlias(ctx context.Context, alias AliasRef, deleter Deleter) (Outcome, error)` | Yes | Outcome, error |
| `DeleteByKeyPrefix` | `DeleteByKeyPrefix(ctx context.Context, keyPrefix string, deleter Deleter) (int64, Outcome, error)` | Yes | Count removed, outcome, error |
| `Register` | `Register[T any](m *Manager, name string, opts *EntityOptions) (*Cache[T], error)` | No | New cache, error |
| `RegisterAliasGroup` | `RegisterAliasGroup[T any](m *Manager, name string, opts *EntityOptions) (*Cache[T], error)` | No | New alias-group cache, error |
| `NewManager` | `NewManager(store CacheStore, opts ...ManagerOption) (*Manager, error)` | No | Manager, error |
| `Manager.Shutdown` | `(m *Manager) Shutdown(ctx context.Context) error` | No | Error |
| `WithDefaultTTL` | `WithDefaultTTL(d time.Duration) ManagerOption` | No | Option |
| `WithDefaultJitterFraction` | `WithDefaultJitterFraction(f float64) ManagerOption` | No | Option |
| `WithDefaultNegativeTTL` | `WithDefaultNegativeTTL(d time.Duration) ManagerOption` | No | Option |
| `WithDefaultDisableSingleflight` | `WithDefaultDisableSingleflight(b bool) ManagerOption` | No | Option |
| `WithDefaultCodec` | `WithDefaultCodec(c Codec) ManagerOption` | No | Option |
| `WithTolerateCacheFailures` | `WithTolerateCacheFailures(onFailure CacheFailureHandler) ManagerOption` | No | Option. `NewManager` returns `ErrNilCacheFailureHandler` for a nil handler |
| `WithClock` | `WithClock(c Clock) ManagerOption` | No | Option. `NewManager` returns `ErrNilClock` for a nil `Clock` |
| `WithRandomSource` | `WithRandomSource(r RandomSource) ManagerOption` | No | Option. `NewManager` returns `ErrNilRandomSource` for a nil `RandomSource` |
| `WithOTLP` | `WithOTLP(cfg OTLPConfig, opts ...OTLPOption) ManagerOption` | No | Option. `NewManager` returns an error when `cfg.URL` is nil |
| `WithDialOptions` | `WithDialOptions(opts ...grpc.DialOption) OTLPOption` | No | Exporter connection option |
| `AliasRef.Validate` | `(a AliasRef) Validate() error` | No | `ErrEmptyAlias` for an empty field or value |
| `SystemClock.Now` | `(SystemClock) Now() time.Time` | No | Wall-clock time |
| `Outcome.String` | `(o Outcome) String() string` | No | Constant name |
| `memstore.New` | `New(opts ...memstore.Option) smartcache.CacheStore` | No | In-memory store |
| `memstore.WithClock` | `WithClock(c smartcache.Clock) memstore.Option` | No | Option |
| `redisstore.New` | `New(conn RedisConn) smartcache.CacheStore` | No | Redis store |
| `redisstore.ScanAll` | `ScanAll(ctx context.Context, client redis.UniversalClient, match string, fn func(keys []string) error) error` | No | Error |

Callback types: `Loader[T]` and `Writer[T]` are `func(ctx context.Context) (*T, error)`. `Deleter` is `func(ctx context.Context) error`. `KeysDeleter` is `func(ctx context.Context) ([]string, error)`.

Interfaces: `Clock` is `interface{ Now() time.Time }`. `RandomSource` is `interface{ Float64() float64 }` and returns a number in `[0, 1)`.

Store interfaces, all in package `smartcache`. [stores.md](stores.md) lists each method.

| Interface | Methods |
|---|---|
| `CacheStore` | `Get(ctx, key string) ([]byte, error)`, `Set(ctx, key string, val []byte, ttl time.Duration) error`, `Delete(ctx, key string) error`, `Exists(ctx, key string) (bool, error)` |
| `BatchCacheStore` | `CacheStore` and `GetMany(ctx, keys []string) (map[string][]byte, error)` |
| `PrefixCacheStore` | `CacheStore` and `DeleteByPrefix(ctx, keyPrefix string) (int64, error)` |
| `AliasCacheStore` | `CacheStore` and `AliasGroup(namespace string, mode AliasMode) AliasOps` |
| `AliasOps` | `GetValue`, `SetValue`, `EvictByPrimary`, `GetByAlias`, `SetByAlias`, `EvictByAlias` |
| `PrefixAliasOps` | `AliasOps` and `EvictByPrimaryPrefix(ctx, primaryPrefix string) (int64, error)` |
| `Codec` | `Marshal(v any) ([]byte, error)`, `Unmarshal(data []byte, v any) error` |
| `UniqueKeyed` | `CacheUniqueKey() string` |

`AliasRef` has the fields `Field string` and `Value string`. `AliasMode` is an `int` with the constants `AliasColocated` (the default) and `AliasSharded`.

`ManagerOption` is `func(*Manager) error`. `OTLPOption` is `func(*otlpSettings)` and is built only by `WithDialOptions`.

`EntityOptions` fields, all optional. [configuration.md](configuration.md) gives the defaults.

| Field | Type |
|---|---|
| `Namespace` | `*string` |
| `TTL` | `*time.Duration` |
| `AllowInfinite` | `*bool` |
| `JitterFraction` | `*float64` |
| `NegativeTTL` | `*time.Duration` |
| `DisableSingleflight` | `*bool` |
| `Codec` | `Codec` |
| `AliasMode` | `*AliasMode` |

`OTLPConfig` fields: `URL *string`, `FlushInterval *time.Duration`, `Timeout *time.Duration`, `Insecure *bool`, `ServiceName *string`, `Headers map[string]string` and `ResourceAttributes map[string]string`.

`Options` is the resolved configuration of one `Cache[T]`, built by `Register`. Its fields are `Namespace string`, `TTL time.Duration`, `AllowInfinite bool`, `NegativeTTL time.Duration`, `Codec Codec`, `DisableSingleflight bool` and `OnCacheFailure CacheFailureHandler`.

`CacheFailureHandler` is `func(ctx context.Context, failure CacheFailure)`. `CacheFailure` has the fields `CacheName string`, `Operation CacheOperation` and `Err error`. `CacheOperation` is a string type. Its constants are `OperationRead` (`"read"`), `OperationWrite` (`"write"`), `OperationEvict` (`"evict"`), `OperationEncode` (`"encode"`), `OperationDecode` (`"decode"`) and `OperationKey` (`"key"`).

The `Manager` calls the handler once for each call that has a cache failure, on the goroutine of the caller. When a call has several failures, `Operation` names the first and `Err` holds all of them, joined. `Err` matches `ErrCacheFailed`. The handler never receives a Callback error or an argument error. The handler must be fast and must not panic. [error-handling.md](error-handling.md) has the rules.

`SystemClock` is the default `Clock` of a `Manager` and of `memstore`. It reads the wall clock. The default `RandomSource` draws from `crypto/rand`.

`memstore.WithClock` panics with `ErrNilClock` when the `Clock` is nil. `memstore.Option` is `func(*store)`.

`redisstore.RedisConn` is the slice of the go-redis client that `redisstore` calls: `Get`, `Set`, `Del`, `Exists`, `MGet` and `Eval`. `redisstore.KeyScanner` is `ScanKeys(ctx context.Context, match string, fn func(keys []string) error) error`. `redisstore.New` needs a connection that implements both.

`GetManyByKey` meters outcomes but does not return an `Outcome`.

## Outcomes

`Outcome` is an `int`. `Outcome.String()` returns the constant name.

| Name | Returned by | Meaning | Error accompanies it |
|---|---|---|---|
| `Hit` | `GetByKey`, `GetByAlias` | Value served from the cache | No |
| `Loaded` | `GetByKey`, `GetByAlias` | Cache missed, loader ran, value cached | No. `ErrCacheFailed` if the cache read failed first |
| `LoadedNotCached` | `GetByKey`, `GetByAlias` | Loader ran, but caching the value failed | `ErrCacheFailed`, or nil with `WithTolerateCacheFailures(handler)` |
| `NegativeHit` | `GetByKey`, `GetByAlias` | Cached "not found" marker served | Yes, `ErrNotFound` |
| `Written` | `PutByKey`, `Put`, `PutAliased` | Writer succeeded and value was cached | No |
| `WrittenNotCached` | `PutByKey`, `Put`, `PutAliased` | Writer succeeded, but caching the value failed | `ErrCacheFailed`, or nil with `WithTolerateCacheFailures(handler)` |
| `Deleted` | `DeleteByKey`, `Delete`, `DeleteManyByKey`, `DeleteByAlias`, `DeleteByKeyPrefix` | Deleter succeeded and the cache entry was evicted | No |
| `DeletedNotEvicted` | `DeleteByKey`, `Delete`, `DeleteManyByKey`, `DeleteByAlias`, `DeleteByKeyPrefix` | Row deleted, but eviction failed. Entry expires at its TTL | `ErrCacheFailed`, or nil with `WithTolerateCacheFailures(handler)` |

When a callback or an argument check fails, the method returns a placeholder `Outcome` with the error. The placeholder is `Loaded` for `GetByKey` and `GetByAlias`, `Written` for `Put*`, and `Deleted` for `Delete*`. `GetByAlias` returns `Hit` when called on a cache not built with `RegisterAliasGroup`. Ignore the `Outcome` in these cases.

## Errors

All are package-level `error` values in `smartcache`, except the last row.

| Name | Returned by | Meaning | Matches `ErrCacheFailed` |
|---|---|---|---|
| `ErrStoreMiss` | Store `Get` and alias lookups. Never a `Cache[T]` method | Store key is absent. Handled internally as a miss | No |
| `ErrNotFound` | `GetByKey`, `GetByAlias` | Loader reported "does not exist". `GetByKey` caches it when negative caching is on. `GetByAlias` never caches it | No |
| `ErrInvalidTTL` | `Register`, `RegisterAliasGroup` | Resolved TTL is 0 or less and `AllowInfinite` is false | No |
| `ErrPointerType` | `Register`, `RegisterAliasGroup` (panic value) | `T` is a pointer type | No |
| `ErrNilValue` | `GetByKey`, `GetManyByKey`, `GetByAlias`, `Put`, `PutByKey`, `PutAliased`, `Set`, `SetByKey`, `SetAliased`, `Evict`, `Delete` | A callback returned a nil value, or you passed nil. Nothing is cached | No |
| `ErrNilStore` | `NewManager` | Store argument is nil | No |
| `ErrNilClock` | `NewManager` (`WithClock`), and `memstore.WithClock` (panic value) | The `Clock` is nil | No |
| `ErrNilRandomSource` | `NewManager` (`WithRandomSource`) | The `RandomSource` is nil | No |
| `ErrNilCacheFailureHandler` | `NewManager` (`WithTolerateCacheFailures`) | The `CacheFailureHandler` is nil | No |
| `ErrEmptyName` | `Register`, `RegisterAliasGroup` | Cache name is empty | No |
| `ErrDuplicateName` | `Register`, `RegisterAliasGroup` | Cache name is already registered on the manager | No |
| `ErrEmptyNamespace` | `Register`, `RegisterAliasGroup` | `EntityOptions.Namespace` is set to an empty string | No |
| `ErrInvalidJitterFraction` | `Register`, `RegisterAliasGroup` | Jitter fraction is outside `[0, 1)` | No |
| `ErrNotAliasGroup` | `GetByAlias`, `PutAliased`, `SetAliased`, `EvictByAlias`, `DeleteByAlias` | Cache was not built with `RegisterAliasGroup` | No |
| `ErrEmptyAlias` | `GetByAlias`, `PutAliased`, `SetAliased`, `EvictByAlias`, `DeleteByAlias` | `AliasRef.Field` or `AliasRef.Value` is empty | No |
| `ErrAliasingNotSupported` | `RegisterAliasGroup` (panic value) | Manager store does not implement `AliasCacheStore` | No |
| `ErrNotUniqueKeyed` | `Put`, `Set`, `Evict`, `Delete`, `GetByAlias` | `T` has no usable `CacheUniqueKey()`, or it returns an empty string | Only from `Put` and `GetByAlias` |
| `ErrEmptyKeyPrefix` | `EvictByKeyPrefix`, `DeleteByKeyPrefix` | Key prefix is empty | No |
| `ErrPrefixEvictNotSupported` | `EvictByKeyPrefix`, `DeleteByKeyPrefix` | Store cannot delete by prefix, or Redis refuses `SCAN` (`NOPERM`, or unknown command `scan`) | Only from `DeleteByKeyPrefix` |
| `ErrWildcardKeyPrefix` | `EvictByKeyPrefix`, `DeleteByKeyPrefix` | Key prefix contains `*` | No |
| `ErrCacheFailed` | Every method that touches the cache | Cache failure. Your callback succeeded and the value is valid | Yes (it is the marker) |
| `ErrNilCallback` | `GetByKey`, `GetManyByKey`, `GetByAlias`, `PutByKey`, `Put`, `PutAliased`, `DeleteByKey`, `Delete`, `DeleteManyByKey`, `DeleteByAlias`, `DeleteByKeyPrefix` | A callback argument is nil. The error names the argument and the method. Checked first, before any work | No |
| `redisstore.ErrKeyScannerRequired` | `redisstore.New` (panic value) | Connection is nil or does not implement `KeyScanner` | No |

Errors returned by your own loader, writer, or deleter come back unchanged and never match `ErrCacheFailed`.

`ErrNilValue` is for a nil `*T` or a callback that returns no value. `ErrNilCallback` is for a nil function argument. A nil `*Cache` or `*Manager` receiver is not checked. [Error handling](error-handling.md) explains the three kinds of nil.

## Related

- [Concepts](concepts.md)
- [Reading](reading.md)
- [Writing](writing.md)
- [Deleting](deleting.md)
- [Alias groups](alias-groups.md)
- [Error handling](error-handling.md)
- [Configuration](configuration.md)
- [Stores](stores.md)
