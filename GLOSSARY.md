# SmartCache

_Type_: core

SmartCache is a Go library that puts a typed cache in front of a source of truth. It reads through, writes and deletes through the source of truth first, and bounds staleness with a TTL.

## Language

### Structure

**Manager**:
The object that owns one Store, the defaults every Cache inherits, the Clock, the RandomSource, the optional metrics export and the Cache failure handler.
_Kind_: plain term

**Cache**:
The typed handle for one cached entity, registered on a Manager under a cache name. It serves reads from the Store and keeps the Store in step with the source of truth.
_Kind_: plain term
_Avoid_: wrapper, decorator

**Cached entity**:
The Go value type `T` that one Cache stores. The word carries no meaning beyond that type and is unrelated to any application domain.
_Kind_: plain term

**Cache name**:
The unique, non-empty name a Cache gets when it is registered. It is the Namespace by default and the metric name.
_Kind_: plain term

**Namespace**:
The string that prefixes every Storage key of one Cache, so two Caches on one Store never share an Entry. It is not a Key prefix.
_Kind_: plain term
_Avoid_: ns, cache prefix

**Store**:
The byte-level key-value backend that holds Entries. It never sees the Cached entity and is never the source of truth.
_Kind_: plain term
_Avoid_: backing store

**Store ability**:
An optional extension of a Store: batch reads, deleting by Key prefix, or alias groups. A Cache uses an ability only when its Store has it.
_Kind_: plain term

**Entry**:
One record in a Store under a Storage key: the encoded bytes of a Cached entity, or a Negative marker.
_Kind_: plain term
_Avoid_: item, row

**Codec**:
The encoder and decoder between a Cached entity and the bytes of an Entry. JSON is the default.
_Kind_: plain term

**Cache layer**:
Everything between SmartCache and the Store: reading, decoding, encoding, writing and evicting Entries, and building Storage keys.
_Kind_: plain term

**Source of truth**:
The system that holds the real data. A Loader reads it, a Writer and a Deleter change it.
_Kind_: plain term
_Avoid_: database, backing store, origin

### Keys

**Key**:
The string a Caller passes to identify one Cached entity in a Cache.
_Kind_: plain term

**Unique key**:
The Key a Cached entity reports about itself through `CacheUniqueKey`. Operations that take a value use it as the Key.
_Kind_: plain term

**Primary key**:
The Key of the record in an alias group that every Alias of that record resolves to. It is not the primary key of the source of truth.
_Kind_: plain term

**Storage key**:
The full key under which a Store holds an Entry, built from the Namespace and the Key. Callers never see it.
_Kind_: plain term
_Avoid_: full key, raw key

**Key prefix**:
A literal string that the Keys of the Entries to remove start with. It never contains the wildcard `*` and is never empty.
_Kind_: plain term

**Alias**:
A secondary name for one Cached entity in an alias group, made of a field and a value, such as an email. Neither the field nor the value is ever empty: `AliasRef.Validate` rejects an empty one with `ErrEmptyAlias`.
_Kind_: value object

**Alias group**:
A Cache whose Entries can be reached by their Primary key and by one or more Aliases. Removing the record removes its Aliases.
_Kind_: plain term

**Alias mode**:
How an alias group places its keys in Redis Cluster: Colocated or Sharded.
_Kind_: plain term

**Colocated**:
The default Alias mode. All keys of one Cache share one slot, and every operation is atomic. A hot Cache can overload that slot.
_Kind_: plain term

**Sharded**:
The Alias mode that spreads records over slots. No slot is hot, but atomicity across keys is weaker.
_Kind_: plain term

### Callbacks and operations

**Callback**:
A function a Caller passes to an operation that runs against the source of truth: a Loader, a Writer, a Deleter, a Keys deleter or a Load-missing function.
_Kind_: plain term

**Loader**:
The Callback that reads one Cached entity from the source of truth. It returns `ErrNotFound` for a row that does not exist.
_Kind_: plain term

**Load-missing function**:
The Callback that reads many Cached entities from the source of truth in one call, for the Keys that were not cached.
_Kind_: plain term

**Writer**:
The Callback that saves a Cached entity to the source of truth and returns exactly what it saved.
_Kind_: plain term

**Deleter**:
The Callback that removes one or more rows from the source of truth.
_Kind_: plain term

**Keys deleter**:
The Callback that removes rows from the source of truth and returns the Keys of the removed rows.
_Kind_: plain term

**Through operation**:
An operation that runs a Callback against the source of truth first and updates the Cache only after the Callback succeeds. Its name starts with Get, Put or Delete.
_Kind_: plain term

**Cache-only operation**:
An operation that changes only the Cache and never calls a Callback. Its name starts with Set or Evict.
_Kind_: plain term

**Register a Cache**:
The request to create a Cache or an alias group on a Manager under a cache name.
_Kind_: use case
_Actor_: Caller

**Read through**:
The request for a Cached entity by Key or Alias. The Cache answers from an Entry, or runs the Loader on a miss and keeps the result.
_Kind_: use case
_Actor_: Caller

**Read many through**:
The request for several Cached entities by Key. The Load-missing function runs once for every Key that is not cached.
_Kind_: use case
_Actor_: Caller

**Put**:
The request to save a Cached entity through the Writer and then cache exactly what the Writer returned.
_Kind_: use case
_Actor_: Caller
_Avoid_: write-through

**Set**:
The request to cache a Cached entity the Caller already saved. No Writer runs.
_Kind_: use case
_Actor_: Caller

**Delete**:
The request to remove rows through a Deleter or a Keys deleter and then evict their Entries.
_Kind_: use case
_Actor_: Caller

**Evict**:
The request to remove Entries from the Cache without touching the source of truth, by Key, Alias or Key prefix.
_Kind_: use case
_Actor_: Caller
_Avoid_: invalidate

**Implement a store**:
The request to provide a Store, with any Store abilities, or a Codec, to a Manager.
_Kind_: use case
_Actor_: Store author

**Export metrics**:
The request to send the counters and the load latency of every Cache to an OpenTelemetry collector.
_Kind_: use case
_Actor_: Caller

### Outcomes and failures

**Outcome**:
The value that a Through operation returns next to its error to say how the call was served. A Caller uses it for metrics, never for branching.
_Kind_: value object

**Hit**:
The Outcome of a read answered from an Entry.
_Kind_: value object

**Loaded**:
The Outcome of a read that missed, ran the Loader and cached the result.
_Kind_: value object

**LoadedNotCached**:
The Outcome of a read where the Loader succeeded but caching its result failed.
_Kind_: value object

**NegativeHit**:
The Outcome of a read answered from a Negative marker.
_Kind_: value object

**Written**:
The Outcome of a Put where the Writer succeeded and its result was cached.
_Kind_: value object

**WrittenNotCached**:
The Outcome of a Put where the Writer succeeded but caching its result failed.
_Kind_: value object

**Deleted**:
The Outcome of a Delete where the Deleter succeeded and the Entries were evicted.
_Kind_: value object

**DeletedNotEvicted**:
The Outcome of a Delete where the Deleter succeeded but evicting the Entries failed. The stale Entries expire at their TTL.
_Kind_: value object

**Cache failure**:
A failure in the Cache layer. The error matches `ErrCacheFailed`, wraps the cause, and always means the Callback succeeded and the value is valid.
_Kind_: plain term
_Avoid_: cache error

**Tolerate cache failures**:
The Manager setting that makes every Cache report each Cache failure to a Cache failure handler and return nil for it. It needs a non-nil handler. The value and the Outcome do not change.
_Kind_: plain term

**Cache failure handler**:
The function the Manager calls once for each call that has a Cache failure it tolerates. It receives the cache name, the first failed Cache operation and the error. It runs on the Caller's goroutine, so it must be fast and must not panic.
_Kind_: plain term
_Avoid_: callback, error handler

**Cache operation**:
The step of the Cache layer that a Cache failure names: read, write, evict, encode, decode or key.
_Kind_: value object

**Callback error**:
An error a Callback returns. It is passed on unchanged, never matches `ErrCacheFailed` and never reaches the Cache failure handler.
_Kind_: plain term

**Argument error**:
An error that reports a bug in the calling code, such as a nil Callback, an empty Alias or an empty Key prefix. Tolerate cache failures never hides it, and the Cache failure handler never receives it.
_Kind_: plain term

### Lifetime of an entry

**TTL**:
The positive time after which an Entry expires. It is the backstop that bounds how stale an Entry can get when an eviction is missed or fails.
_Kind_: plain term

**Allow infinite**:
The per-Cache setting that lets a TTL of zero mean the Entry never expires.
_Kind_: plain term

**Jitter**:
A random shortening of each TTL by up to a fraction of it, so Entries written together do not expire together. It never lengthens a TTL.
_Kind_: plain term

**Negative caching**:
Remembering for a short time that a row does not exist, so repeated reads of a missing Key skip the source of truth.
_Kind_: plain term

**Negative TTL**:
The time a Negative marker lives. Zero turns Negative caching off.
_Kind_: plain term

**Negative marker**:
The Entry that stands for a row that does not exist. A real value never equals it.
_Kind_: plain term

**Singleflight**:
Sharing one Loader call between concurrent reads that miss the same Key on the same Cache.
_Kind_: plain term

### Metrics

**Metric**:
A counter or a histogram named `smartcache.<cache name>.<event>` that a Cache records, carrying no Key.
_Kind_: plain term

**Exporter config**:
The settings that send Metrics to an OpenTelemetry collector over OTLP: endpoint, timeout, TLS, headers and Resource attributes.
_Kind_: plain term

**Resource attributes**:
The labels on every exported Metric, such as the cluster or the environment, added next to the service name.
_Kind_: plain term

**Dial options**:
The gRPC dial options a Caller passes to the exporter connection, such as a custom dialer. Without them the exporter uses its own defaults.
_Kind_: plain term

**Shutdown**:
The Manager call that flushes the last batch of Metrics and stops the exporter.
_Kind_: plain term

### Seams

**Clock**:
The Manager's source of the current time. It times Loader calls, and a Store that keeps its own expiry takes one too. The default is `SystemClock`, which reads the wall clock.
_Kind_: plain term

**RandomSource**:
The Manager's source of the random number that decides each Jitter. The default draws from `crypto/rand`.
_Kind_: plain term

### Actors

**Caller**:
The program code that calls a Cache or a Manager.
_Kind_: actor
_Avoid_: user, client, consumer

**Store author**:
The person who writes a Store, a Store ability or a Codec.
_Kind_: actor
