# Features

- TTL: positive (`TTL`, `WithDefaultTTL`), else `ErrInvalidTTL`. `AllowInfinite` opts out.
- Negative caching: `NegativeTTL` > 0 caches `ErrNotFound` for `GetByKey`; reads return `NegativeHit`.
- Singleflight: concurrent misses share one load. `DisableSingleflight`.
- Prefix eviction: `EvictByKeyPrefix`, `DeleteByKeyPrefix`. Literal, non-empty, no `*`. Redis uses SCAN, else `ErrPrefixEvictNotSupported`.
- Stores: `memstore.New()`; `redisstore.New(conn)` with `conn` implementing `redisstore.KeyScanner`; or your own `smartcache.CacheStore`. `Codec` replaces JSON.
- `WithTolerateCacheFailures(handler)`: each cache failure calls `handler` once, then returns nil.
- Metrics: `WithOTLP(cfg, opts...)` needs `OTLPConfig.URL`. Call `mgr.Shutdown(ctx)` at exit. To route it through a VPN, pass `smartcache.WithDialOptions(grpc.WithContextDialer(d))`.

Source: manager.go, telemetry.go, store.go. Docs: docs/configuration.md, stores.md
