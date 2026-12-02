---
type: Plan
title: "smartcache Roadmap"
---

# smartcache Roadmap

A living record of what smartcache can do today and what is planned next.

smartcache began as a small read-through cache and grew into a general-purpose
caching layer. It reads through the cache. It writes and deletes in your source of
truth first, then in the cache. It caches one value under many lookup keys. It reports
every cache failure in the same way. This document lists **features** (things you
can use to build value) in the rough order they arrived, and the features still
to come. It is updated as the library evolves.

**Status key:** Shipped = usable now · Planned = not built yet · Open = a tracked bug or task

## Issue Tracking

| Key | Value |
|-----|-------|
| Tool | github |
| Location | repo=Bytonomics/smartcache |
| MCP server | none |

Bugs and tasks are tracked as GitHub issues in Bytonomics/smartcache, created with `gh`.

## Task Tracking

| Scope | Tool | Location | Integration |
| --- | --- | --- | --- |
| local | claude-tasks | Claude Code session | native TaskCreate/TaskUpdate |
| cloud | github | repo=Bytonomics/smartcache | gh |

---

## Design north star

The rules used to decide what to accept next.

| Principle | What it means |
|---|---|
| Correct by default | The safe choice is automatic: bounded lifetime, delete-on-write, jittered expiry, and a source of truth that always runs first. A cache failure is reported as `ErrCacheFailed`, or passed to your handler and returned as nil when you tolerate it. It never turns a successful source-of-truth write into a failed one. |
| Bounded staleness, never permanent | A missed eviction always self-heals within a window, which is why serve-stale is planned and write-behind (silent data-loss risk) is excluded. |
| Small surface | New backends, compression, and encryption arrive as adapters, not as new core features. |

---

Each `## Epic:` section below is the index for one group of features. Each feature
title links to its full description in [Feature details](#feature-details).

## Epic: Read-through cache — M1

Shipped Aug 18, 2026. The starting point: a typed cache you read *through* to your own source of truth.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| M1.1 | **[Type-safe cache](#type-safe-cache)** | Any value type, no casts. | Shipped | — |
| M1.2 | **[Read-through reads](#read-through-reads)** | A miss loads, then serves from cache. | Shipped | — |
| M1.3 | **[Bring-your-own backend](#bring-your-own-backend)** | In-memory, Redis, or your own. | Shipped | — |
| M1.4 | **[Pluggable serialization](#pluggable-serialization)** | JSON default; swappable. | Shipped | — |
| M1.5 | **[Per-cache key namespacing](#per-cache-key-namespacing)** | No key collisions across caches. | Shipped | — |
| M1.6 | **[Required expiry backstop](#required-expiry-backstop)** | Bounded lifetime; opt-in infinite. | Shipped | — |
| M1.7 | **[Optional negative caching](#optional-negative-caching)** | Remember "not found" briefly. | Shipped | — |
| M1.8 | **[Cache-stampede protection](#cache-stampede-protection)** | One load for a herd of misses. | Shipped | — |
| M1.9 | **[Result reporting](#result-reporting)** | How each read, write or delete was served. | Shipped | — |
| M1.10 | **[Delete-on-write eviction](#delete-on-write-eviction)** | Evict so the next read reloads. | Shipped | — |
| M1.11 | **[Runnable examples](#runnable-examples)** | End-to-end demos, both backends. | Shipped | — |

## Epic: Source-of-truth-first writes — M2

Shipped Aug 18, 2026. Writes persist through your source of truth first, then update the cache.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| M2.1 | **[Source-of-truth-first writes](#source-of-truth-first-writes)** | Persist via your Writer, then cache. | Shipped | — |
| M2.2 | **[Direct cache warming](#direct-cache-warming)** | Cache a value you already hold. | Shipped | — |

## Epic: Advanced cache — M3

Shipped Aug 19, 2026. smartcache became a central caching layer for many entity types at once.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| M3.1 | **[Central cache manager with named caches](#central-cache-manager-with-named-caches)** | Shared defaults, per-entity overrides. | Shipped | — |
| M3.2 | **[Batch read-through](#batch-read-through)** | Many keys, one load for the misses. | Shipped | — |
| M3.3 | **[Anti-synchronized-expiry (TTL jitter)](#anti-synchronized-expiry-ttl-jitter)** | Spread expiry to avoid mass stampede. | Shipped | — |
| M3.4 | **[Built-in metrics export](#built-in-metrics-export)** | Per-cache OpenTelemetry metrics. | Shipped | — |

## Epic: Prefix eviction — M4

Shipped. Bulk delete by a shared key prefix.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| M4.1 | **[Bulk delete by key prefix](#bulk-delete-by-key-prefix)** | Evict every entry whose key starts with a prefix. | Shipped | — |

## Epic: Delete callbacks — M5

Shipped. Run your delete, then evict, in one call.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| M5.1 | **[Delete callbacks](#delete-callbacks)** | Delete via your Deleter, then evict. | Shipped | — |

## Epic: Alias groups — M6

Shipped. One value, many lookup keys, kept consistent for you.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| M6.1 | **[Alias-based multi-key caching](#alias-based-multi-key-caching)** | One value, many lookup keys; delete by any cascades to all. | Shipped | — |

## Epic: One failure rule and explicit errors — M7

Shipped. Every method reports a failure in the same way, and bad arguments are named.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| M7.1 | **[Source of truth first, one failure rule](#source-of-truth-first-one-failure-rule)** | Your callback runs first; a cache failure is tagged `ErrCacheFailed`. | Shipped | — |
| M7.2 | **[Explicit argument errors](#explicit-argument-errors)** | A nil value, a nil callback and a bad key prefix each get a clear error. | Shipped | — |
| M7.3 | **[Refused SCAN is reported clearly](#refused-scan-is-reported-clearly)** | A Redis that refuses `SCAN` returns `ErrPrefixEvictNotSupported`. | Shipped | — |
| M7.4 | **[Cache failure handler](#cache-failure-handler)** | Tolerating cache failures needs a handler that receives each one. | Shipped | — |

## Epic: Injectable time and randomness — M8

Shipped. A test can fix the time and the random numbers that a Manager and `memstore` use.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| M8.1 | **[Injectable clock and random source](#injectable-clock-and-random-source)** | `WithClock`, `WithRandomSource` and `memstore.WithClock` make timing, jitter and expiry deterministic. | Shipped | — |

## Epic: Planned writes — P1

Planned. Not built yet.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| P1.1 | **[Write-through caching](#write-through-caching)** | Update the cache first, then your source of truth, with rollback. | Planned | — |

## Epic: Planned freshness and availability — P2

Planned. Not built yet.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| P2.1 | **[Serve-stale-while-refreshing](#serve-stale-while-refreshing)** | Serve stale, refresh in background. | Planned | — |
| P2.2 | **[Refresh-before-expiry](#refresh-before-expiry)** | Refresh hot keys before they expire. | Planned | — |

## Epic: Planned scale-out — P3

Planned. Not built yet.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| P3.1 | **[Cross-instance stampede protection](#cross-instance-stampede-protection)** | One reload across the whole fleet. | Planned | — |
| P3.2 | **[Two-level caching](#two-level-caching)** | In-process layer over the shared cache. | Planned | — |
| P3.3 | **[Bulk eviction by group](#bulk-eviction-by-group)** | Evict a whole family in one call. | Planned | — |
| P3.4 | **[Bloom-filter alias routing](#bloom-filter-alias-routing)** | Skip the Lua path for provably-non-aliased keys. | Planned | — |
| P3.5 | **[Batch stampede protection](#batch-stampede-protection)** | Dedupe overlapping batch loads. | Planned | — |

## Epic: Planned store and operations — P4

Planned. Not built yet.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| P4.1 | **[Size-bounded in-memory cache](#size-bounded-in-memory-cache)** | Memory ceiling with LRU eviction. | Planned | — |
| P4.2 | **[Backend health-gating](#backend-health-gating)** | Bypass an unhealthy backend. | Planned | — |
| P4.3 | **[Cache warming](#cache-warming)** | Preload hot keys at start-up. | Planned | — |

## Epic: Planned telemetry — P5

Planned. Not built yet.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| P5.1 | **[More metrics outputs](#more-metrics-outputs)** | Pull endpoint + trace links. | Planned | — |

## Epic: Available today with no new code — A1

Shipped. These deliver value now through the existing plug-in points. You write a small adapter, not a change to smartcache.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| A1.1 | **[Compressed cached values](#compressed-cached-values)** | Shrink large entries. | Shipped | — |
| A1.2 | **[Encrypted-at-rest cached values](#encrypted-at-rest-cached-values)** | Protect sensitive entries. | Shipped | — |
| A1.3 | **[Any other storage backend](#any-other-storage-backend)** | LRU, managed cache, or fake. | Shipped | — |

## Epic: Stability — STAB

Bugs and tasks that make existing behaviour more reliable. The GitHub issues have no parent epic issue.

| # | Title | Description | Status | Tracker |
| --- | --- | --- | --- | --- |
| #2 | **Singleflight can run the Loader twice** | A caller that joins after the flight ended reloads; one test can fail. | Open | [#2](https://github.com/Bytonomics/smartcache/issues/2) Bug |

---

## Feature details

### Type-safe cache
Cache any value type directly. The cache is generic over your type, so reads and writes return your type with no `interface{}` and no manual casts. One cache instance holds one type.

### Read-through reads
On a miss, the Loader you pass runs, its result is stored, and the value is returned. Later reads for the same key are served from the cache and never call your Loader. That is the whole point of a read-through cache: repeat reads for a hot key stop touching your source of truth.

### Bring-your-own backend
The cache talks to a small backend interface, not a concrete store. An in-memory store and a Redis store ship in the box. Any other store (an LRU library, a managed cache service, or a test fake) works by implementing the same interface. Swapping the backend never changes a call site.

### Pluggable serialization
The cache owns turning your value into bytes and back. JSON is the default. You can supply your own encoding, for speed, size, or a specific format, without touching call sites.

### Per-cache key namespacing
Each Cache carries a Namespace, so two Caches that both use the id "42" never collide inside a shared backend.

### Required expiry backstop
Every entry gets a bounded lifetime by default. A missed or failed eviction can therefore only leave data stale for a known window, never forever. You can opt into never-expire explicitly when a value truly never changes.

### Optional negative caching
Briefly remember a "not found" result. Repeated look-ups of a bad, missing, or cross-tenant id are then answered from the cache instead of hitting your source of truth every time. This defends against cache-penetration load. Off by default; activates only when you set a negative lifetime.

### Cache-stampede protection
When many requests miss the same cold key at the same instant, only one runs the Loader; the rest wait and share that one result, instead of a herd of identical loads hitting your source of truth at once. On by default; can be turned off.

### Result reporting
Every read, write and delete reports an `Outcome` that says how it was served. You meter hit-rate and alarm on failures with this signal. The library never logs on its own. These are all the outcomes:

| Outcome | Returned by | Meaning |
|---|---|---|
| `Hit` | reads | Served from the cache. |
| `Loaded` | reads | The cache missed, your Loader ran, and the value was cached. A fresh "not found" from the Loader also reports `Loaded`. |
| `LoadedNotCached` | reads | Your Loader ran, but writing the value to the cache failed. The value is still returned. |
| `NegativeHit` | reads | Served from a cached "not found" marker. |
| `Written` | writes | Your Writer succeeded and its value was cached. |
| `WrittenNotCached` | writes | Your Writer succeeded, but writing the value to the cache failed. The value is still returned. |
| `Deleted` | deletes | Your Deleter succeeded and the cache entry was evicted. |
| `DeletedNotEvicted` | deletes | Your Deleter succeeded, but the eviction failed. The stale entry expires with its TTL. |

`GetManyByKey` returns no `Outcome`. It reports cache failures through its error.

### Delete-on-write eviction
Evict a key, or a small set of keys, so the next read reloads fresh data. This is delete-on-write: remove, don't overwrite. It avoids the stale-set race that update-in-place caches suffer. The eviction methods are `EvictByKey`, `EvictManyByKey` and `Evict`, plus `EvictByKeyPrefix` and `EvictByAlias` below.

### Runnable examples
End-to-end example programs for both the in-memory and Redis backends, showing every method with commentary on why each step behaves as it does.

### Source-of-truth-first writes
`PutByKey`, `Put` and `PutAliased` write to your source of truth first and then to the cache. They persist the value through your own Writer, then cache exactly the value the Writer returned. A read right after is served from the cache with no round trip. Concurrent writes are never coalesced: two writes to the same key are two real writes, never silently dropped. If the Writer fails, its error is returned and the cache is untouched. This is not write-through, which would update the cache first. The name used to be "write-through"; [Write-through caching](#write-through-caching) is now a separate planned feature.

### Direct cache warming
Place a value you already hold straight into the cache, for when your own code already did the real write and only needs the cache updated to match. `SetByKey` takes the key you pass. `Set` derives the key from the value's `CacheUniqueKey()`. `SetAliased` caches the value under a primary key and registers an alias in an alias group. None of them runs a Writer. A nil value returns `ErrNilValue` and caches nothing.

### Central cache manager with named caches
A manager holds the backend, a set of default options, a clock, a random source, the cache failure handler, and (optionally) a metrics exporter. You register one named cache per entity type against it; each inherits the manager's defaults and overrides only what it needs. One place owns caching configuration for a whole application.

### Batch read-through
Look up many keys in one call. Keys already cached are served directly; every key that misses is collected and loaded in a single call to your Load-missing function, then each result is cached. It uses the backend's bulk read when the backend has one, and falls back to per-key reads otherwise. Keys that do not exist are omitted from the result.

### Anti-synchronized-expiry (TTL jitter)
Each entry's lifetime is shortened by a small random amount by default. A batch of keys written together therefore does not all expire at the same instant, which prevents a synchronized mass-expiry that would stampede your source of truth. It is downward-only (a jittered key never lives longer than its configured lifetime), on by default, tunable, and can be turned off per cache.

### Built-in metrics export
Point a manager at an OpenTelemetry endpoint with `WithOTLP` and it exports per-cache metrics in the background, with no manual wiring and no logging. Each metric is named `smartcache.<name>.<event>` and carries no key-level attributes. Caches without metrics configured pay nothing. These are all the metrics:

| Metric suffix | Type | Counts |
|---|---|---|
| `hit` | counter | Reads served from the cache. |
| `loaded` | counter | Reads that loaded and cached a value. |
| `loaded_not_cached` | counter | Reads that loaded a value but could not cache it. |
| `negative_hit` | counter | Reads served from a cached "not found". |
| `load_error` | counter | Loader failures other than `ErrNotFound`, and Loaders that returned no value. |
| `load_shared` | counter | Callers whose cold load was shared with another caller by stampede protection. |
| `written` | counter | Writes that were cached. |
| `written_not_cached` | counter | Writes that succeeded but were not cached. |
| `deleted` | counter | Deletes whose cache entry was evicted. |
| `deleted_not_evicted` | counter | Deletes whose eviction failed. |
| `evict` | counter | Entries evicted or requested for eviction. |
| `load_latency` | histogram, seconds | The duration of each Loader call. |

### Bulk delete by key prefix
`EvictByKeyPrefix` deletes every entry of a cache whose key starts with a given prefix, in one call. An example is everything cached for one tenant when its keys are built as `<tenantID>::<id>`. It works for plain caches and for alias-group caches (where the prefix applies to the primary key and each record is removed together with its members hash and alias pointers). The prefix is literal. An empty prefix is rejected, a prefix containing the wildcard '*' is rejected, and a store without the capability reports that it is unsupported. `DeleteByKeyPrefix` runs your Deleter first and then does the same eviction ([Delete callbacks](#delete-callbacks)). `memstore` and `redisstore` both implement it; on Redis it uses `SCAN` and one `DEL` per key, so it is meant for rare bulk operations such as erasing a tenant, not for the request hot path. The eviction counter grows by the number of entries removed.

### Delete callbacks
Pass a Deleter that removes the row from your source of truth. smartcache runs it first, then evicts. A failed delete evicts nothing, so live rows stay cached. These methods exist:

| Method | Deletes and evicts |
|---|---|
| `DeleteByKey` | One key. |
| `Delete` | The key derived from the value's `CacheUniqueKey()`. It derives the key before the Deleter runs, so a committed delete is never left without an eviction. |
| `DeleteManyByKey` | The keys your `KeysDeleter` returns. |
| `DeleteByAlias` | An alias-group record and all its aliases. |
| `DeleteByKeyPrefix` | Every entry under a key prefix. It returns the count removed. |

Each method returns one of two outcomes. `Deleted` means the Deleter succeeded and the entry was evicted. `DeletedNotEvicted` means the Deleter succeeded but the eviction failed, and the stale entry expires with its TTL. A Deleter error is returned alone and nothing is evicted.

### Alias-based multi-key caching
A record is often reachable by more than one key (a user by id, email, and slug). Without help, a caller writes and evicts every key by hand, and one missed key serves stale data. An alias group caches one value under many lookup keys, and the library keeps them consistent.

- **Opt-in.** Create the cache with `RegisterAliasGroup`. The value type must implement `UniqueKeyed` (`CacheUniqueKey() string`), which names the primary key.
- **Methods.** `GetByAlias` reads through an alias. `PutAliased` runs your Writer, then caches the value and registers an alias. `SetAliased` does the same for a value you already hold. `EvictByAlias` evicts the record and all its aliases. `DeleteByAlias` runs your Deleter first, then does the same eviction.
- **Layout.** The value is stored once, at the primary key. Each alias is a small pointer to the primary key. A members index (a hash on Redis, one per primary key) lists every alias of the record. A record holds one value per alias field.
- **One TTL.** Every key of a record shares one jittered TTL, computed once per write.
- **Delete by any key.** `EvictByAlias`, and `EvictByKey` or `Evict` on an alias group, remove the whole record with every alias.
- **Slot modes.** `AliasColocated` is the default. It tags every key of the cache with one hash slot, so each operation is one atomic Lua script on Redis. The cost is a hot spot: the whole cache sits on one node of a cluster. `AliasSharded` places each record in its own slot and each alias in its own slot. It spreads load and never serves a stale read, because each read is validated. The record changes atomically in Lua, and the alias pointers are best effort and heal themselves. `memstore` runs in one process, so both modes behave the same there.
- **Plain caches stay light.** A cache from `Register` never uses the alias path.

See [Alias groups](docs/alias-groups.md) for the how-to and [the alias design](docs/1-alias-cache-design.md) for the key layout and trade-offs.

### Source of truth first, one failure rule
Your callback (Loader, Writer or Deleter) always runs first. One rule then decides what a method returns:

1. A callback error is returned alone and unchanged. It never matches `ErrCacheFailed`. The one exception is `GetManyByKey`, which adds context with `%w`.
2. A cache-layer failure is returned as an error that matches `ErrCacheFailed` and wraps the real cause. It comes together with the valid result. The text names the failed step, for example `smartcache: cache layer failed: write: <cause>`.
3. So if `errors.Is(err, ErrCacheFailed)` is true, your callback succeeded and the returned value is valid. For a delete, the row is gone.
4. `WithTolerateCacheFailures(handler)` passes every cache-layer failure to `handler` and returns `nil`. It applies to every cache of the manager. The value and the `Outcome` do not change, and callback errors and argument errors are still returned and never reach `handler`. See [Cache failure handler](#cache-failure-handler).

A successful source-of-truth write is therefore never lost to a cache failure, and a cache failure is never hidden unless you ask for that. A callback must not return an error that wraps `ErrCacheFailed`, because it would be returned unchanged. The library never logs. See [Error handling](docs/error-handling.md).

### Explicit argument errors
A bug in the calling code gets a named error. These errors are returned before any source-of-truth or cache work. They never match `ErrCacheFailed`, and tolerating cache failures does not hide them.

- **Nil value.** `ErrNilValue` is returned when you pass a nil value, or when a Loader or Writer returns `(nil, nil)`. Nothing is cached. A missing row is signalled with `ErrNotFound`, never with nil.
- **Nil callback.** Every callback argument is checked: `loader`, `loadMissing`, `writer`, `deleter` and `keysDeleter`. The error wraps the single sentinel `ErrNilCallback` and names the argument and the method. The text is `smartcache: nil callback: <argument> passed to <Method>`, for example `smartcache: nil callback: loader passed to GetByKey`. This check runs first, before every other argument check, and before the `GetManyByKey` empty-keys shortcut.
- **Other argument errors.** `ErrNotAliasGroup` (an alias method on a plain cache), `ErrEmptyAlias` (an alias with an empty field or value), `ErrNotUniqueKeyed` (a value-derived method on a type that is not `UniqueKeyed`, or with an empty key), `ErrEmptyKeyPrefix` and `ErrWildcardKeyPrefix`.
- **Construction errors.** `ErrEmptyNamespace` from `Register`, and `ErrNilClock`, `ErrNilRandomSource` and `ErrNilCacheFailureHandler` from `NewManager`.

`Put` and `GetByAlias` are the exception for `ErrNotUniqueKeyed`. They have already run your callback, so they return the value with an error that matches both `ErrCacheFailed` and `ErrNotUniqueKeyed`.

### Refused SCAN is reported clearly
Prefix eviction on Redis scans keys with `SCAN`. Two failures mean the connection cannot scan at all: the server refuses the command (`NOPERM`), or a proxy rejects it (`unknown command 'scan'`). `redisstore` returns both as `ErrPrefixEvictNotSupported` and keeps the original error reachable with `errors.Is`. Any other `SCAN` error, such as a timeout or a node that is down, stays a plain cache failure. A `KeyScanner` you wrote yourself gets the same rule. On a Redis Cluster, the scan error names the failing node: `redisstore: scan node <addr>: <cause>`.

`EvictByKeyPrefix` returns the unsupported error bare. It does not match `ErrCacheFailed`, and tolerating cache failures does not hide it. `DeleteByKeyPrefix` runs your Deleter first, so the row is already gone. It returns `DeletedNotEvicted` with an error that matches both `ErrPrefixEvictNotSupported` and `ErrCacheFailed`. Use `errors.Is(err, ErrPrefixEvictNotSupported)` to tell "fix the Redis ACL or the proxy" from "retry later".

### Cache failure handler
`WithTolerateCacheFailures` takes a `CacheFailureHandler`, so a tolerated cache failure is never silent. The Manager calls the handler once for each call that has a cache failure, on the goroutine of the caller, and the call returns `nil`. The handler gets a `CacheFailure` with the cache name, the `CacheOperation` that failed (`OperationRead`, `OperationWrite`, `OperationEvict`, `OperationEncode`, `OperationDecode` or `OperationKey`) and the error. When one call has several failures, the operation is the first of them. Callback errors, argument errors and the bare `ErrPrefixEvictNotSupported` of `EvictByKeyPrefix` never reach the handler. A nil handler returns `ErrNilCacheFailureHandler` from `NewManager`. The handler must be fast and must not panic, because the library does not recover from a panic.

### Injectable clock and random source
A Manager takes a `Clock` and a `RandomSource`. The Manager times Loader and Load-missing calls with the Clock and draws each Jitter from the RandomSource. The defaults are `SystemClock` and a source that draws from `crypto/rand`. `WithClock` and `WithRandomSource` replace them. `memstore.New` takes `memstore.WithClock`, and it expires entries by that Clock, so a test expires entries without waiting. A nil Clock or RandomSource is rejected with `ErrNilClock` or `ErrNilRandomSource`.

### Write-through caching
Still being designed. Nothing is built, and there is no date.

Problem: smartcache writes to your source of truth first and then to the cache, so for a short time after a commit the cache can still hold the old value. Some callers want the cache updated first. This would update the cache, then run your Writer, and roll the cache back if the Writer fails. Value: the cache holds the new value as early as possible, and a failed write does not leave its value behind.

Open design points:

1. **Input before the Writer.** The cache would hold the caller's input before the Writer runs. Today it holds exactly what the Writer returned, including any field your source of truth sets (an id, a timestamp). The two can differ.
2. **A failed Writer.** The cache would need an eviction when the Writer fails. It is open what happens when that eviction also fails, because the cache would then keep a value the source of truth never accepted until its TTL ends.
3. **A reader in between.** A reader could see a value that the source of truth may still reject.
4. **Fit with the source-of-truth-first rule.** Every method today runs your callback first, and a callback error is returned alone and never matches `ErrCacheFailed`. Cache-first writes break that order, so the failure rule needs an extension for them.

### Serve-stale-while-refreshing
Problem: when an entry expires, the next reader waits for a fresh load (a latency spike), and if the source is down the read fails. This gives an entry a soft and a hard expiry: past the soft expiry the value is stale-but-usable, so return it at once and refresh in the background. Only past the hard expiry is it gone. If a refresh fails, keep serving the last good value. Value: no latency spike at expiry, and reads survive a brief source outage.

### Refresh-before-expiry
Problem: a hot key expires and the first reader after it pays the full reload cost. This refreshes a hot key shortly before it expires, on a schedule or probabilistically as expiry nears. Value: a hot key never actually goes cold. Contrast with serve-stale: this refreshes before expiry (never stale); serve-stale refreshes after expiry (stale meanwhile).

### Cross-instance stampede protection
Problem: today's stampede protection dedupes loads within one process, so with N instances each can still reload the same cold key, so N loads hit the source of truth. This adds a distributed lock so only one instance across the fleet recomputes; the rest wait or serve stale. Value: caps source-of-truth load at about one reload per cold key fleet-wide.

### Two-level caching
Problem: even a Redis hit costs a network round-trip. This puts a small in-process cache in front of the shared cache: reads check the in-process layer first and fall through on a miss. It needs an in-process eviction plan: a short local lifetime, or a notify-on-write signal. Value: cuts round-trips and latency for very hot keys and offloads the shared cache.

### Bulk eviction by group
Problem: sometimes you must evict many related keys at once, such as everything for a tenant, or all of a user's data when their membership changes. Today you would evict each key individually. This tags keys with a group and evicts the whole group in one call (via a per-tag key set, or a versioned prefix). Value: one call evicts a whole family, which is what a tenant/permission fan-out needs for correctness. Prefix eviction ([Bulk delete by key prefix](#bulk-delete-by-key-prefix)) already covers the bulk case where the related keys share a key prefix; tag-based groups, for families that share no prefix, remain planned.

### Batch stampede protection
Problem: batch read-through does not dedupe across concurrent batch calls, so two overlapping batch look-ups each load the overlap. This extends the one-load-per-key idea to batches, so an id is loaded once even across concurrent batch calls. Value: the same stampede protection for batch reads that single-key reads already have.

### Bloom-filter alias routing
Problem: an alias-group cache ([Alias-based multi-key caching](#alias-based-multi-key-caching)) routes even its plain, non-grouped keys through the grouped path (Lua on Redis). That is correct but wasteful. This adds an in-memory bloom filter that proves a key is definitely not grouped so it can skip Lua and use the light path. It is a pure performance optimization with no role in correctness. Deferred: an in-memory filter is per-process, so it is exact single-process but needs a warming strategy to be safe as a routing gate across instances; a cuckoo filter is recommended if immediate deletion is wanted. Value: cuts the grouped-path cost for non-aliased keys in an aliasing cache. Full analysis (memory math, cross-instance hazard, cuckoo recommendation): `docs/2-future-bloom-filter-routing.md`.

### Size-bounded in-memory cache
Problem: the shipped in-memory store is unbounded. That is fine for tests, but unsafe as a real in-process cache because it grows without limit. This adds a maximum size with automatic eviction of least-recently-used entries. Value: use the in-memory backend in production with a memory ceiling.

### Backend health-gating
Problem: if the cache backend is slow or down, every request still tries it, adding latency and piling onto a struggling backend. A circuit breaker opens after repeated failures. It skips the cache and goes straight to the source for a cool-down window, then probes to recover. Value: a degraded cache backend stops dragging request latency down.

### Cache warming
Problem: right after a restart or deploy the cache is empty, so the first wave of requests all miss and hit the source of truth. This preloads known-hot keys at start-up (or on a schedule) so the cache is warm before traffic arrives. Value: avoids the cold-start miss storm.

### More metrics outputs
Problem: metrics today go out via OTLP push; some environments scrape (pull), and some want to tie a slow load back to a request trace. This adds a pull-based scrape endpoint alongside push, and links a cache metric to the trace that produced it. Value: fits pull-based monitoring stacks and speeds up debugging.

### Compressed cached values
Wrap serialization to compress large entries before they reach the backend, and decompress on read. Available today by supplying a compressing serializer, with no change to smartcache itself.

### Encrypted-at-rest cached values
Wrap serialization to encrypt sensitive entries before they reach the backend, and decrypt on read. Available today by supplying an encrypting serializer.

### Any other storage backend
Back the cache with any store (an LRU library, a managed cache service, or a test fake) by implementing the same small backend interface the shipped stores use.
