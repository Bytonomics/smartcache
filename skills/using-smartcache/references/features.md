# Features

- TTL: positive and required (`TTL`, `WithDefaultTTL`), else `ErrInvalidTTL`. `AllowInfinite` opts out.
- Jitter: cuts up to `JitterFraction` of the TTL.
- Negative caching: `NegativeTTL` > 0 caches `ErrNotFound` for `GetByKey`; reads return `NegativeHit`.
- Singleflight: concurrent misses share one load. `DisableSingleflight`.
- `GetManyByKey`: one `loadMissing` call for all misses.
- Prefix eviction: `EvictByKeyPrefix`, `DeleteByKeyPrefix`. Literal, non-empty, no `*`. Redis uses SCAN, else `ErrPrefixEvictNotSupported`.
- Stores: `memstore.New()`; `redisstore.New(conn)` with `conn` implementing `redisstore.KeyScanner`; or your own `smartcache.CacheStore`. `Codec` replaces JSON.
- `WithTolerateCacheErrors()`, `WithOTLP`.

Source: manager.go, cache.go, store.go. Docs: docs/configuration.md, stores.md
