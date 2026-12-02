# Features

- TTL: positive (`TTL`, `WithDefaultTTL`), else `ErrInvalidTTL`. `AllowInfinite` opts out.
- Negative caching: `NegativeTTL` > 0 caches `ErrNotFound` for `GetByKey`; reads return `NegativeHit`.
- Singleflight: concurrent misses share one load. `DisableSingleflight`.
- Prefix eviction: `EvictByKeyPrefix`, `DeleteByKeyPrefix`. Literal, non-empty, no `*`. Redis uses SCAN, else `ErrPrefixEvictNotSupported`.
- Stores: `memstore.New()`, `redisstore.New(conn)` (`conn` implements `redisstore.KeyScanner`), or your own `smartcache.CacheStore`. `Codec` replaces JSON.
- `EntityOptions.Namespace`: defaults to the cache name, never empty.
- `WithTolerateCacheFailures(handler)`: handler required. It runs once per failed call, then the call returns nil.
- Metrics: `WithOTLP(cfg, opts...)` needs `OTLPConfig.URL`. End with `mgr.Shutdown(ctx)`. Via VPN: `smartcache.WithDialOptions(grpc.WithContextDialer(d))`.

Source: manager.go, telemetry.go, store.go. Docs: docs/configuration.md, stores.md
