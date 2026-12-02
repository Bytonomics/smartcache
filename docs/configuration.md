---
type: Reference
title: "smartcache: Configuration"
---

# Configuration

You configure smartcache at two levels.
Manager options set defaults for every cache on the manager.
`EntityOptions` override those defaults for one cache.

A cache setting resolves in this order.
First, a non-nil `EntityOptions` field.
Second, the manager default.
Third, the built-in default in the tables below.

The default options do not check their arguments.
`Register` validates the resolved values.

## Manager options

Pass these to `smartcache.NewManager(store, options...)`.

| Option | Argument | Default when omitted | Effect |
|---|---|---|---|
| `WithDefaultTTL` | `time.Duration` | 0 (unset) | Default TTL for caches that set none. With no TTL and no `AllowInfinite`, `Register` returns `ErrInvalidTTL`. |
| `WithDefaultJitterFraction` | `float64` | 0.10 | Default downward jitter fraction. 0 turns jitter off. |
| `WithDefaultNegativeTTL` | `time.Duration` | 0 (off) | Default lifetime of a cached not-found marker. 0 turns negative caching off. |
| `WithDefaultDisableSingleflight` | `bool` | false | When true, concurrent cold loads for one key are not shared. |
| `WithDefaultCodec` | `smartcache.Codec` | nil, which means JSON | Default serialization for caches that set no codec. |
| `WithTolerateCacheFailures` | `smartcache.CacheFailureHandler` | off, so a cache failure is returned as `ErrCacheFailed` | Calls the handler once for each call that has a cache failure, and the call returns nil instead of `ErrCacheFailed`. When one call has several failures, `CacheFailure.Operation` names the first. Applies to every cache on the manager. A nil handler makes `NewManager` return `ErrNilCacheFailureHandler`. |
| `WithClock` | `smartcache.Clock` | `smartcache.SystemClock` | Times Loader and Load-missing calls. A nil value makes `NewManager` return `ErrNilClock`. |
| `WithRandomSource` | `smartcache.RandomSource` | `crypto/rand` | Decides each jitter. A nil value makes `NewManager` return `ErrNilRandomSource`. |
| `WithOTLP` | `smartcache.OTLPConfig` | not set, so metrics are off | Exports metrics over OpenTelemetry OTLP. |

`WithTolerateCacheFailures` has no per-cache override.
It changes only the returned error and calls the handler.
The handler is required. It receives one `smartcache.CacheFailure` for each call that has a cache failure.
The value and the `Outcome` stay the same.
Callback errors and argument errors are still returned, and they never reach the handler.
The handler runs on the goroutine of the caller. It must be fast and must not panic.
[error-handling.md](error-handling.md) explains the full rules.

`WithClock` and `WithRandomSource` take effect for every cache registered on the manager.
`memstore` takes its own clock through `memstore.WithClock`, because a store keeps its own expiry. See [stores.md](stores.md).

`Manager.Shutdown(ctx)` flushes the final metrics batch and stops the exporter.
It does nothing when `WithOTLP` was not set.

## OTLPConfig

`OTLPConfig` is the argument to `WithOTLP`.
Every field except `Headers` and `ResourceAttributes` is a pointer.
A nil pointer field uses the default shown.

| Field | Type | Default | Meaning |
|---|---|---|---|
| `URL` | `*string` | none, required | OTLP gRPC endpoint as `host:port`, such as `localhost:4317`. A nil `URL` makes `WithOTLP` fail. |
| `FlushInterval` | `*time.Duration` | 15s | How often the background reader exports metrics. |
| `Timeout` | `*time.Duration` | 10s | Time limit for one export. |
| `Insecure` | `*bool` | false | Uses plaintext gRPC when true. |
| `ServiceName` | `*string` | `"smartcache"` | Value of the `service.name` resource attribute. |
| `Headers` | `map[string]string` | none | Sent as gRPC metadata with every export, such as an API key. A nil or empty map sends none. The map is copied, so later changes do not reach the exporter. An empty key makes `WithOTLP` fail. |
| `ResourceAttributes` | `map[string]string` | none | Added to the resource next to `service.name`, such as `cluster` or `environment`. A nil or empty map adds none. The map is copied. An empty key, or the key `service.name`, makes `WithOTLP` fail. Set the service name with `ServiceName`. |

### Exporter connection options

`WithOTLP(cfg, opts...)` takes optional `OTLPOption` values after the config.

| Option | Meaning |
|---|---|
| none | The exporter uses its own defaults: the `otlpmetricgrpc` dial settings, with TLS credentials unless `Insecure` is true. |
| `WithDialOptions(opts ...grpc.DialOption)` | Sets the gRPC dial options of the exporter connection, such as `grpc.WithContextDialer` to route it through a VPN or an overlay network. The options go to the exporter after its defaults, so they win on a conflict. `Insecure` still decides TLS. The slice is copied. |

The instrumentation scope name is `github.com/Bytonomics/smartcache`.

## EntityOptions

Pass `*smartcache.EntityOptions` as the third argument to `Register`.
Every field is optional.

| Field | Type | Default when nil | Overrides |
|---|---|---|---|
| `Namespace` | `*string` | the registered name | none |
| `TTL` | `*time.Duration` | the manager default TTL | `WithDefaultTTL` |
| `AllowInfinite` | `*bool` | false | none |
| `JitterFraction` | `*float64` | the manager default, 0.10 | `WithDefaultJitterFraction` |
| `NegativeTTL` | `*time.Duration` | the manager default, 0 | `WithDefaultNegativeTTL` |
| `DisableSingleflight` | `*bool` | the manager default, false | `WithDefaultDisableSingleflight` |
| `Codec` | `smartcache.Codec` | the manager default codec, else JSON | `WithDefaultCodec` |
| `AliasMode` | `*smartcache.AliasMode` | `smartcache.AliasColocated` | none |

`Namespace` prefixes every storage key of this cache.
An empty namespace returns `ErrEmptyNamespace`.
Give each cache its own namespace, because caches with one namespace share entries.

`AllowInfinite` has no manager default.
When true, a TTL of zero means the entry never expires.
A negative TTL goes to the store as is. `redisstore` reads `-1` as `KEEPTTL`, which keeps the current expiry of an existing key.
The positive TTL is then not jittered.

`Codec` is an interface, not a pointer.
A nil value inherits the manager default.

`AliasMode` is read only by `RegisterAliasGroup`.
`Register` ignores it.
Its values are `smartcache.AliasColocated` and `smartcache.AliasSharded`.
[alias-groups.md](alias-groups.md) explains the difference.

## Example

```go
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

type Team struct {
	ID   string
	Name string
}

func main() {
	url := "localhost:4317"
	insecure := true
	flushInterval := 30 * time.Second

	mgr, err := smartcache.NewManager(memstore.New(),
		smartcache.WithDefaultTTL(time.Hour),
		smartcache.WithDefaultJitterFraction(0.05),
		smartcache.WithDefaultNegativeTTL(30*time.Second),
		smartcache.WithTolerateCacheFailures(func(_ context.Context, f smartcache.CacheFailure) {
			fmt.Println("cache failure:", f.CacheName, f.Operation)
		}),
		smartcache.WithOTLP(smartcache.OTLPConfig{
			URL:           &url,
			Insecure:      &insecure,
			FlushInterval: &flushInterval,
		}),
	)
	if err != nil {
		panic(err)
	}
	defer func() {
		if err := mgr.Shutdown(context.Background()); err != nil {
			fmt.Println("shutdown:", err)
		}
	}()

	// This cache overrides the TTL and turns jitter off. It inherits everything else.
	teamTTL := 15 * time.Minute
	noJitter := 0.0
	teams, err := smartcache.Register[Team](mgr, "team", &smartcache.EntityOptions{
		TTL:            &teamTTL,
		JitterFraction: &noJitter,
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(teams != nil) // true
}
```

## Errors from NewManager

| Error | When |
|---|---|
| `ErrNilStore` | The store argument is nil. |
| `ErrNilClock` | `WithClock` received a nil `Clock`. |
| `ErrNilRandomSource` | `WithRandomSource` received a nil `RandomSource`. |
| `ErrNilCacheFailureHandler` | `WithTolerateCacheFailures` received a nil handler. |
| `smartcache: WithOTLP requires a non-nil URL` | `OTLPConfig.URL` is nil. This error has no sentinel value. |
| `smartcache: WithOTLP header key must not be empty` | A key in `OTLPConfig.Headers` is empty. This error has no sentinel value. |
| `smartcache: WithOTLP resource attribute key must not be empty` | A key in `OTLPConfig.ResourceAttributes` is empty. This error has no sentinel value. |
| `smartcache: WithOTLP resource attribute key service.name is reserved, use ServiceName` | `OTLPConfig.ResourceAttributes` holds the key `service.name`. This error has no sentinel value. |
| `smartcache: otlp metric exporter: ...` | The OTLP exporter could not be created. It wraps the cause. |

## Errors from Register

`Register` returns `(nil, err)` for these.
It checks them in the order shown.
A failed `Register` never uses up the name.

| Order | Error | When |
|---|---|---|
| 1 | `ErrEmptyName` | The name is empty. |
| 2 | `ErrDuplicateName` | A cache with this name is already registered. The error also quotes the name. |
| 3 | `ErrEmptyNamespace` | `EntityOptions.Namespace` points to an empty string. |
| 4 | `ErrInvalidTTL` | The resolved TTL is zero or less and `AllowInfinite` is false. |
| 5 | `ErrInvalidJitterFraction` | The resolved fraction is below 0 or at 1 and above. |
| 6 | `smartcache: register "<name>" metrics: ...` | A metric instrument could not be created. It wraps the cause. This error has no sentinel value. |

Test the sentinel errors with `errors.Is`.

`Register` and `RegisterAliasGroup` also panic for programming errors.
These fail at startup, not at first use.

| Panic value | Raised by | When |
|---|---|---|
| `ErrPointerType` | `Register`, `RegisterAliasGroup` | `T` is a pointer type, such as `Register[*User]`. |
| `ErrAliasingNotSupported` | `RegisterAliasGroup` | The store does not implement `AliasCacheStore`. |
| An error that says `T must implement UniqueKeyed` | `RegisterAliasGroup` | `T` has no `CacheUniqueKey() string` method. |

## Metrics

Metrics exist only when you set `WithOTLP`.
Without it, recording does nothing.

Each registered cache gets its own instruments.
The name is `smartcache.<name>.<event>`.
Here `<name>` is the registered cache name, not the namespace.
No attributes are attached, so no metric is labeled by cache key.

| Metric | Type | Meaning |
|---|---|---|
| `smartcache.<name>.hit` | counter | A read served from the cache. `GetManyByKey` counts each key. |
| `smartcache.<name>.loaded` | counter | A miss, then a load, then a successful cache write. A fresh not-found from the loader also counts here. |
| `smartcache.<name>.loaded_not_cached` | counter | The loader ran, but caching the result failed. |
| `smartcache.<name>.negative_hit` | counter | A read served from a cached not-found marker. |
| `smartcache.<name>.load_error` | counter | The loader failed with an error other than `ErrNotFound`, or returned nil. |
| `smartcache.<name>.load_shared` | counter | Callers whose cold load was shared with another caller by singleflight. |
| `smartcache.<name>.written` | counter | A writer succeeded and its value was cached. |
| `smartcache.<name>.written_not_cached` | counter | A writer succeeded, but caching its value failed. |
| `smartcache.<name>.deleted` | counter | A deleter succeeded and the cache entry was evicted. |
| `smartcache.<name>.deleted_not_evicted` | counter | A deleter succeeded, but evicting the cache entry failed. |
| `smartcache.<name>.evict` | counter | Entries evicted or requested for eviction, from Evict and Delete methods. |
| `smartcache.<name>.load_latency` | histogram, seconds | Duration of each loader call, including the one `loadMissing` call of `GetManyByKey`. |

The `evict` counter adds 1 for `EvictByKey`, `EvictByAlias`, `DeleteByKey`, `Delete`, and `DeleteByAlias`.
It adds the number of keys for `EvictManyByKey` and `DeleteManyByKey`.
It adds the number of entries removed for `EvictByKeyPrefix` and `DeleteByKeyPrefix`.
A prefix call that removes nothing adds nothing.

`load_shared` is 0 when singleflight is off or no two callers overlapped.

## Related

- [concepts.md](concepts.md)
- [reading.md](reading.md)
- [writing.md](writing.md)
- [deleting.md](deleting.md)
- [alias-groups.md](alias-groups.md)
- [error-handling.md](error-handling.md)
- [stores.md](stores.md)
- [reference.md](reference.md)
