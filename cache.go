package smartcache

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Bytonomics/smartcache/internal/keyspace"
)

// negativeMarker is stored in place of a real value to negative-cache "not found".
// JSON-encoded values never begin with a NUL byte, so this cannot collide with a
// real marshaled value.
var negativeMarker = []byte("\x00smartcache\x00negative\x00")

// jsonCodec is the default codec using encoding/json.
type jsonCodec struct{}

func (jsonCodec) Marshal(v any) ([]byte, error)   { return json.Marshal(v) }
func (jsonCodec) Unmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// Outcome describes how Cache[T].Get, Cache[T].Put, or a Cache[T].Delete* method served a request, so
// the caller can meter hit rate and alarm on populate failures without the
// library logging anything. Hit, Loaded, LoadedNotCached, and NegativeHit are
// Get-only (they name a load that happened on a read). Written and
// WrittenNotCached are Put-only (they name a write that happened, not a
// load) — Put never returns a Get-only value and Get never returns a
// Put-only value. Deleted and DeletedNotEvicted are Delete*-only: they name a
// delete that happened, and only the Delete methods return them.
type Outcome int

const (
	// Hit means Get served the value from cache.
	Hit Outcome = iota
	// Loaded means Get missed, the loader ran, and the value was cached.
	Loaded
	// LoadedNotCached means Get missed, the loader ran, but writing the value
	// back to the store failed. The value is still returned, with an ErrCacheFailed error unless the Manager tolerates cache failures.
	LoadedNotCached
	// NegativeHit means Get served a cached "not found" marker.
	NegativeHit
	// Written means Put's writer succeeded and the value was cached.
	Written
	// WrittenNotCached means Put's writer succeeded, but writing the value to
	// the store failed. The value is still returned, with an ErrCacheFailed error unless the Manager tolerates cache failures.
	WrittenNotCached
	// Deleted means the deleter succeeded and the cache entry was evicted.
	Deleted
	// DeletedNotEvicted means the deleter succeeded but evicting from the store
	// failed. The row is already gone from the source of truth, and the stale entry expires when its TTL backstop
	// elapses. The error is an ErrCacheFailed error, or nil when the Manager tolerates cache failures.
	DeletedNotEvicted
)

// String returns a human-readable name for the outcome.
func (o Outcome) String() string {
	switch o {
	case Hit:
		return "Hit"
	case Loaded:
		return "Loaded"
	case LoadedNotCached:
		return "LoadedNotCached"
	case NegativeHit:
		return "NegativeHit"
	case Written:
		return "Written"
	case WrittenNotCached:
		return "WrittenNotCached"
	case Deleted:
		return "Deleted"
	case DeletedNotEvicted:
		return "DeletedNotEvicted"
	default:
		return fmt.Sprintf("Outcome(%d)", int(o))
	}
}

// Loader loads a value from the source of truth on a cache miss.
//
// Contract: return (val, nil) on success, (nil, ErrNotFound) for a cacheable
// not-found, or (nil, err) for a transient error (which is never cached).
// Returning (nil, nil) violates the contract: the read returns ErrNilValue and
// caches nothing. Signal "does not exist" with ErrNotFound, never with nil.
type Loader[T any] func(ctx context.Context) (*T, error)

// Writer persists a value to the source of truth and returns exactly what
// was written, so Put can cache that same value.
//
// Contract: return (val, nil) with val != nil on success. Any non-nil error
// is returned to the caller unchanged and nothing is cached. Returning
// (nil, nil) violates the contract — Put returns ErrNilValue, because the
// cache is never set to a nil value.
type Writer[T any] func(ctx context.Context) (*T, error)

// Options is the resolved configuration for a Cache[T], produced by Register.
type Options struct {
	// Namespace namespaces keys. A plain cache stores bc::<Namespace>::<key>. An alias-group cache stores
	// bc::{<Namespace>}::<pk> when its records are colocated and bc::{<Namespace>::<pk>} when they are sharded
	// (all built in internal/keyspace/keyspace.go).
	Namespace string
	// TTL is the positive backstop expiry applied to cached values. Required unless
	// AllowInfinite is true.
	TTL time.Duration
	// AllowInfinite opts in to TTL <= 0 (entries never expire).
	AllowInfinite bool
	// NegativeTTL, when > 0, enables negative caching of ErrNotFound for that
	// duration. Zero disables negative caching.
	NegativeTTL time.Duration
	// Codec overrides serialization. Nil means JSON.
	Codec Codec
	// DisableSingleflight turns off de-duplication of concurrent cold loads.
	DisableSingleflight bool
	// OnCacheFailure is the handler that receives each Cache failure the Manager tolerates. Nil means a Cache failure
	// is returned as ErrCacheFailed. Results and Outcomes are unchanged either way.
	OnCacheFailure CacheFailureHandler
}

// Cache is a generic, type-safe read-through / delete-on-write cache over a
// CacheStore. It is constructed only via Register on a Manager, never directly.
type Cache[T any] struct {
	name           string
	store          CacheStore
	batch          BatchCacheStore  // non-nil only when store implements BatchCacheStore
	prefixStore    PrefixCacheStore // non-nil only when store implements PrefixCacheStore
	prefixAlias    PrefixAliasOps   // non-nil only for alias-group caches whose AliasOps implements PrefixAliasOps
	opts           Options
	codec          Codec
	group          *singleflight.Group
	jitterFraction float64
	metrics        *cacheMetrics // nil => telemetry disabled
	aliasOps       AliasOps      // non-nil only for alias-group caches (RegisterAliasGroup)
	isAliasGroup   bool          // true for caches created via RegisterAliasGroup
	clock          Clock         // times loader calls; copied from the Manager by Register
	random         RandomSource  // draws TTL jitter; copied from the Manager by Register
}

// fullKey builds a NON-alias cache value key: bc::<Namespace>::<key>. Alias-group caches never call this
// (their keys are owned by the AliasOps strategy handle); they route reads/writes via getValue/
// setValue/deleteValue instead.
func (c *Cache[T]) fullKey(key string) string {
	return keyspace.NonAliasKey(c.opts.Namespace, key)
}

// positiveTTL returns the jittered positive TTL a value is stored under. When
// AllowInfinite is set the base TTL (which may be <= 0, meaning no expiry) is
// passed through unchanged; otherwise a downward jitter is applied.
func (c *Cache[T]) positiveTTL() time.Duration {
	if c.opts.AllowInfinite {
		return c.opts.TTL
	}
	return applyJitter(c.opts.TTL, c.jitterFraction, c.random)
}

// negativeTTL returns the jittered TTL for a negative-cache marker. It is only
// called when NegativeTTL > 0.
func (c *Cache[T]) negativeTTL() time.Duration {
	return applyJitter(c.opts.NegativeTTL, c.jitterFraction, c.random)
}

// GetByKey reads through to loader on a cache miss. See Outcome for the result
// modes. A cache failure never stops the loader. A loader result (value, ErrNotFound, or any other loader error)
// is returned unchanged and never matches ErrCacheFailed. A cache failure on a successful load returns the value
// with an ErrCacheFailed error (nil when the Manager tolerates cache failures). A loader that returns (nil, nil) gets
// ErrNilValue, and nothing is cached. A nil loader returns an error matching ErrNilCallback before any work, and
// never matches ErrCacheFailed.
//
// Sharing note: when singleflight is enabled (the default), a Loaded or
// LoadedNotCached result may be the exact same *T handed to every concurrent
// caller deduped onto the same loader call — that is singleflight.Do's own
// contract. Treat a Loaded/LoadedNotCached result as read-only; copy it
// before mutating. A Hit result is always freshly unmarshaled per call and
// is never shared with another caller.
func (c *Cache[T]) GetByKey(ctx context.Context, key string, loader Loader[T]) (*T, Outcome, error) {
	if loader == nil {
		return nil, Loaded, c.resolve(ctx, nilCallbackError("GetByKey", "loader"), nil)
	}
	// A read or decode failure is a cache failure. The loader still runs, and the failure is reported at the end.
	raw, found, readErr := c.readRaw(ctx, key)
	localErr := readErr
	if found {
		if bytes.Equal(raw, negativeMarker) {
			c.metrics.recordOutcome(ctx, NegativeHit)
			return nil, NegativeHit, c.resolve(ctx, ErrNotFound, nil)
		}
		var v T
		decErr := c.decodeRaw(raw, &v)
		if decErr == nil {
			c.metrics.recordOutcome(ctx, Hit)
			return &v, Hit, c.resolve(ctx, nil, nil)
		}
		localErr = decErr
	}
	// A store.Get error (including ErrStoreMiss) or an unmarshal failure falls through to the loader, so the caller
	// still gets the source-of-truth answer. The read or decode failure is returned afterwards as an ErrCacheFailed error
	// (nil when the Manager tolerates cache failures); a plain miss is not a failure.

	// doLoad runs the loader and populates the cache in one step. Running the
	// populate step here (inside the deduped call) instead of after group.Do
	// returns means only the one goroutine that actually calls the loader also
	// does the Marshal+Set — concurrent waiters share this one result instead
	// of each redundantly re-populating the cache.
	type loadResult struct {
		val       *T
		populated bool
		cacheErr  error
	}
	// doLoad records only load-event metrics (latency for every loader run,
	// load_error on a transient failure). The request-outcome counters are
	// recorded once per caller AFTER group.Do returns, so that under
	// singleflight every deduped waiter counts the request it was served while
	// these load-event metrics still count the single actual load.
	doLoad := func() (any, error) {
		val, lerr := c.runLoader(ctx, loader)
		switch {
		case errors.Is(lerr, ErrNotFound):
			var wErr error
			if c.opts.NegativeTTL > 0 {
				wErr = c.writeRaw(ctx, key, negativeMarker, c.negativeTTL())
			}
			// The callback's own not-found error is returned, so the caller gets the source-of-truth answer unchanged.
			return &loadResult{cacheErr: wErr}, lerr
		case lerr != nil:
			c.metrics.recordLoadError(ctx)
			return nil, lerr
		case val == nil:
			// The loader returned (nil, nil), which is a contract violation. A missing value is signalled with
			// ErrNotFound, so this is returned as ErrNilValue and nothing is cached, not even a negative marker.
			c.metrics.recordLoadError(ctx)
			return nil, ErrNilValue
		}

		b, eErr := c.encodeRaw(val)
		if eErr != nil {
			return &loadResult{val: val, cacheErr: eErr}, nil
		}
		if wErr := c.writeRaw(ctx, key, b, c.positiveTTL()); wErr != nil {
			return &loadResult{val: val, cacheErr: wErr}, nil
		}
		return &loadResult{val: val, populated: true}, nil
	}

	res, lerr := c.loadOnce(ctx, key, doLoad)

	// Each caller joins its own read or decode failure with the populate failure that singleflight shared.
	var shared error
	if sharedRes, ok := res.(*loadResult); ok && sharedRes != nil {
		shared = sharedRes.cacheErr
	}
	cacheErr := errors.Join(localErr, shared)
	if errors.Is(lerr, ErrNotFound) {
		// A fresh not-found folds into Loaded (the warm counterpart is
		// NegativeHit, recorded on the fast path). Per caller: N deduped waiters
		// each count the request they were served.
		c.metrics.recordOutcome(ctx, Loaded)
		return nil, Loaded, c.resolve(ctx, lerr, cacheErr)
	}
	if lerr != nil {
		// Transient load error: already metered as load_error inside doLoad;
		// never counted as a served outcome.
		return nil, Loaded, c.resolve(ctx, lerr, cacheErr)
	}
	out, ok := res.(*loadResult)
	if !ok {
		// doLoad returns a *loadResult whenever it returns no error, so this is unreachable; a missing
		// result is treated as not found, never as a value.
		return nil, Loaded, c.resolve(ctx, ErrNotFound, cacheErr)
	}
	if out.populated {
		c.metrics.recordOutcome(ctx, Loaded)
		return out.val, Loaded, c.resolve(ctx, nil, cacheErr)
	}
	c.metrics.recordOutcome(ctx, LoadedNotCached)
	return out.val, LoadedNotCached, c.resolve(ctx, nil, cacheErr)
}

// PutByKey writes to the source of truth first and then to the cache: it calls writer to persist the
// value to your source of truth, then caches exactly the value writer returned. See Outcome
// for the result modes.
//
// The writer always runs. If it fails, its error is returned unchanged and the cache is untouched. A nil value
// returns ErrNilValue. If the cache write fails after the writer succeeded, the value is returned with Outcome
// WrittenNotCached and an ErrCacheFailed error (nil when the Manager tolerates cache failures). A nil writer returns an error
// matching ErrNilCallback before any work, and never matches ErrCacheFailed.
//
// writer is never deduplicated the way GetByKey's loader is: two concurrent PutByKey
// calls for the same key are two distinct writes, and singleflight would
// silently drop one of them.
func (c *Cache[T]) PutByKey(ctx context.Context, key string, writer Writer[T]) (*T, Outcome, error) {
	if writer == nil {
		return nil, Written, c.resolve(ctx, nilCallbackError("PutByKey", "writer"), nil)
	}
	val, callbackErr := c.runWriter(ctx, writer)
	if callbackErr != nil {
		return nil, Written, c.resolve(ctx, callbackErr, nil)
	}
	if val == nil {
		return nil, Written, c.resolve(ctx, ErrNilValue, nil)
	}
	b, cacheErr := c.encodeRaw(val)
	if cacheErr == nil {
		cacheErr = c.writeRaw(ctx, key, b, c.positiveTTL())
	}
	if cacheErr != nil {
		// The write already committed. Only caching it failed, so the value is still returned.
		c.metrics.recordOutcome(ctx, WrittenNotCached)
		return val, WrittenNotCached, c.resolve(ctx, nil, cacheErr)
	}
	c.metrics.recordOutcome(ctx, Written)
	return val, Written, c.resolve(ctx, nil, nil)
}

// SetByKey writes a value you already hold directly into the cache — no
// external write happens. Use this when you performed the real write
// yourself and only need the cache updated to match it.
//
// A nil val returns ErrNilValue and caches nothing: nil is not a value, and the cache has no way to store "no
// value" except the negative marker that GetByKey writes. A cache failure returns an ErrCacheFailed error (nil when
// the Manager tolerates cache failures).
func (c *Cache[T]) SetByKey(ctx context.Context, key string, val *T) error {
	if val == nil {
		return c.resolve(ctx, ErrNilValue, nil)
	}
	b, err := c.encodeRaw(val)
	if err == nil {
		err = c.writeRaw(ctx, key, b, c.positiveTTL())
	}
	return c.resolve(ctx, nil, err)
}

// EvictByKey deletes key (delete-on-write). A failed delete returns an ErrCacheFailed error (nil when
// the Manager tolerates cache failures); the TTL backstop bounds staleness either way.
func (c *Cache[T]) EvictByKey(ctx context.Context, key string) error {
	c.metrics.recordEvict(ctx, 1)
	return c.resolve(ctx, nil, c.evictRaw(ctx, key))
}

// EvictManyByKey deletes several keys, joining any errors.
func (c *Cache[T]) EvictManyByKey(ctx context.Context, keys ...string) error {
	return c.resolve(ctx, nil, c.evictKeys(ctx, keys...))
}

// evictKeys records the eviction count and evicts each key. It returns the cache failures of the keys that
// failed, joined, and it does not resolve them: the caller decides how they are reported.
func (c *Cache[T]) evictKeys(ctx context.Context, keys ...string) error {
	c.metrics.recordEvict(ctx, int64(len(keys)))
	var errs []error
	for _, key := range keys {
		if err := c.evictRaw(ctx, key); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// EvictByKeyPrefix deletes every cache entry whose logical key starts with keyPrefix, including
// cached not-found (negative) markers. For an alias-group cache, keyPrefix is matched against the
// primary key, and each matching record is evicted together with its members hash and alias
// pointers. It returns the number removed: keys for a plain cache, records for an alias group.
//
// keyPrefix is literal. A keyPrefix that contains '*' returns ErrWildcardKeyPrefix, so a caller can
// never ask for a pattern; the other glob characters ('?', '[', ']' and '\') are matched literally.
// An empty keyPrefix returns ErrEmptyKeyPrefix, because it would match every entry. A store that cannot
// prefix-delete returns ErrPrefixEvictNotSupported. If the store fails partway through, the count removed so far
// is returned together with the joined error. Entries that a failed call left behind expire when
// their TTL backstop elapses, which bounds how stale they can get.
//
// Prefix eviction scans the keyspace on Redis. It is a rare bulk operation (for example, erasing
// one tenant's data), never for the request hot path.
func (c *Cache[T]) EvictByKeyPrefix(ctx context.Context, keyPrefix string) (int64, error) {
	if err := validateKeyPrefix(keyPrefix); err != nil {
		return 0, c.resolve(ctx, err, nil)
	}
	n, err := c.evictPrefixRaw(ctx, keyPrefix)
	if n > 0 {
		c.metrics.recordEvict(ctx, n)
	}
	// A store without prefix eviction is a contract error, returned bare. Other failures are cache failures.
	if errors.Is(err, ErrPrefixEvictNotSupported) {
		return n, c.resolve(ctx, err, nil)
	}
	return n, c.resolve(ctx, nil, err)
}

// validateKeyPrefix rejects a keyPrefix that would match every entry (empty) or that is a pattern
// (contains '*'). Prefix eviction and its delete-callback variant both call it before any work.
func validateKeyPrefix(keyPrefix string) error {
	if keyPrefix == "" {
		return ErrEmptyKeyPrefix
	}
	if strings.Contains(keyPrefix, "*") {
		return ErrWildcardKeyPrefix
	}
	return nil
}

// GetManyByKey reads several keys in one batch: cache hits (and warm negative
// hits) are served without touching loadMissing; keys not found in the cache
// are collected and loaded in ONE loadMissing call, then populated back into
// the cache (with per-key downward jitter, on both the positive TTL and
// NegativeTTL). Keys loadMissing does not return are negative-cached (when
// NegativeTTL > 0) and omitted from the result map. A cache failure returns the
// map together with an ErrCacheFailed error (nil when the Manager tolerates cache failures). A loader error is returned
// unchanged and never matches ErrCacheFailed. A nil entry in the map loadMissing returns is a contract violation:
// GetManyByKey returns ErrNilValue and a nil map, and caches nothing. Unlike GetByKey, GetManyByKey is never deduplicated via singleflight.
// A nil loadMissing returns a nil map and an error matching ErrNilCallback before any work, even when keys is empty,
// and never matches ErrCacheFailed.
func (c *Cache[T]) GetManyByKey(
	ctx context.Context,
	keys []string,
	loadMissing func(ctx context.Context, missing []string) (map[string]*T, error),
) (map[string]*T, error) {
	if loadMissing == nil {
		return nil, c.resolve(ctx, nilCallbackError("GetManyByKey", "loadMissing"), nil)
	}
	if len(keys) == 0 {
		return map[string]*T{}, nil
	}
	uniq := c.dedupKeys(keys)
	raw, readErr := c.readManyRaw(ctx, uniq)
	result, missing, decodeErr := c.splitHitsAndMisses(ctx, uniq, raw)
	cacheErr := errors.Join(readErr, decodeErr)
	if len(missing) == 0 {
		return result, c.resolve(ctx, nil, cacheErr)
	}
	loaded, lErr := c.runLoadMissing(ctx, loadMissing, missing)
	if lErr != nil {
		c.metrics.recordLoadError(ctx)
		return nil, c.resolve(ctx, fmt.Errorf("smartcache: GetMany load: %w", lErr), cacheErr)
	}
	if nilErr := rejectNilEntries(missing, loaded); nilErr != nil {
		// A nil entry is a contract violation by loadMissing. Nothing is cached, so the keys are loaded again.
		c.metrics.recordLoadError(ctx)
		return nil, c.resolve(ctx, nilErr, cacheErr)
	}
	populateErr := c.populateLoaded(ctx, missing, loaded, result)
	return result, c.resolve(ctx, nil, errors.Join(cacheErr, populateErr))
}

// dedupKeys returns the unique logical keys in order.
func (c *Cache[T]) dedupKeys(keys []string) []string {
	seen := make(map[string]struct{}, len(keys))
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	return out
}

// splitHitsAndMisses classifies each logical key: hit (added to result), negative hit (metered and
// omitted), or miss (absent, or not decodable, and appended to missing). A decode failure is also
// returned as a cache failure.
func (c *Cache[T]) splitHitsAndMisses(ctx context.Context, keys []string, raw map[string][]byte) (result map[string]*T, missing []string, err error) {
	result = make(map[string]*T, len(keys))
	var decodeErrs []error
	for _, k := range keys {
		b, ok := raw[k]
		if !ok {
			missing = append(missing, k)
			continue
		}
		if bytes.Equal(b, negativeMarker) {
			c.metrics.recordOutcome(ctx, NegativeHit)
			continue
		}
		var v T
		if dErr := c.decodeRaw(b, &v); dErr != nil {
			decodeErrs = append(decodeErrs, dErr)
			missing = append(missing, k)
			continue
		}
		result[k] = &v
		c.metrics.recordOutcome(ctx, Hit)
	}
	return result, missing, errors.Join(decodeErrs...)
}

// rejectNilEntries returns ErrNilValue when loadMissing returned a nil value for a key it was asked for. A key
// that is absent from the map, and a nil map, are the normal "not found" answer and are not an error.
func rejectNilEntries[T any](missing []string, loaded map[string]*T) error {
	for _, key := range missing {
		if v, ok := loaded[key]; ok && v == nil {
			return fmt.Errorf("smartcache: GetMany load: %w", ErrNilValue)
		}
	}
	return nil
}

// populateLoaded merges loadMissing's result into result and populates the
// cache: a key found in loaded is cached under positiveTTL; a key absent from
// loaded is negative-cached under NegativeTTL when enabled, and is never added
// to result either way. The caller has already rejected nil entries.
func (c *Cache[T]) populateLoaded(ctx context.Context, missing []string, loaded, result map[string]*T) error {
	var errs []error
	for _, origKey := range missing {
		v, ok := loaded[origKey]
		if ok {
			result[origKey] = v
			b, eErr := c.encodeRaw(v)
			if eErr == nil {
				eErr = c.writeRaw(ctx, origKey, b, c.positiveTTL())
			}
			if eErr != nil {
				c.metrics.recordOutcome(ctx, LoadedNotCached)
				errs = append(errs, eErr)
				continue
			}
			c.metrics.recordOutcome(ctx, Loaded)
			continue
		}
		// Not found in the source of truth: negative-cache when enabled, but
		// never add it to the result map either way.
		if c.opts.NegativeTTL > 0 {
			if wErr := c.writeRaw(ctx, origKey, negativeMarker, c.negativeTTL()); wErr != nil {
				c.metrics.recordOutcome(ctx, LoadedNotCached)
				errs = append(errs, wErr)
				continue
			}
		}
		c.metrics.recordOutcome(ctx, Loaded)
	}
	return errors.Join(errs...)
}

// uniqueKeyOf derives the cache key from a value's CacheUniqueKey(). Returns ErrNilValue when the
// value is nil, or ErrNotUniqueKeyed when T does not implement UniqueKeyed or CacheUniqueKey()
// is empty (an empty key has no identity and would collide distinct values on one key).
func (c *Cache[T]) uniqueKeyOf(val *T) (string, error) {
	if val == nil {
		return "", ErrNilValue
	}
	u, ok := any(val).(UniqueKeyed)
	if !ok {
		return "", ErrNotUniqueKeyed
	}
	key := u.CacheUniqueKey()
	if key == "" {
		return "", ErrNotUniqueKeyed
	}
	return key, nil
}

// Put is the value-derived form of PutByKey (source of truth first, then cache): it runs writer, derives the key from the returned
// value's CacheUniqueKey(), then caches it. If the writer committed but the key is underivable
// (T is not UniqueKeyed, or CacheUniqueKey() is empty), it returns the value with WrittenNotCached
// and an ErrCacheFailed error that also matches ErrNotUniqueKeyed. A nil writer returns an error matching
// ErrNilCallback before any work, and never matches ErrCacheFailed.
func (c *Cache[T]) Put(ctx context.Context, writer Writer[T]) (*T, Outcome, error) {
	if writer == nil {
		return nil, Written, c.resolve(ctx, nilCallbackError("Put", "writer"), nil)
	}
	val, callbackErr := c.runWriter(ctx, writer)
	if callbackErr != nil {
		return nil, Written, c.resolve(ctx, callbackErr, nil)
	}
	if val == nil {
		return nil, Written, c.resolve(ctx, ErrNilValue, nil)
	}
	key, kErr := c.uniqueKeyOf(val)
	if kErr != nil {
		// The write has already committed, so the value is returned with WrittenNotCached. The key failure is
		// tagged as a cache failure, and it also matches the underlying key error.
		c.metrics.recordOutcome(ctx, WrittenNotCached)
		return val, WrittenNotCached, c.resolve(ctx, nil, cacheFailure(OperationKey, kErr))
	}
	// PutByKey resolves its own error, so the delegated result is returned as is.
	return c.PutByKey(ctx, key, func(context.Context) (*T, error) { return val, nil })
}

// Set is the value-derived direct write: it derives the key from val.CacheUniqueKey(). A nil value or an
// underivable key is an argument error, and nothing is written.
func (c *Cache[T]) Set(ctx context.Context, val *T) error {
	key, err := c.uniqueKeyOf(val)
	if err != nil {
		return c.resolve(ctx, err, nil)
	}
	// SetByKey resolves its own error, so the delegated result is returned as is.
	return c.SetByKey(ctx, key, val)
}

// Evict is the value-derived delete: it derives the key from val.CacheUniqueKey(). A nil value or an
// underivable key is an argument error, and nothing is evicted.
func (c *Cache[T]) Evict(ctx context.Context, val *T) error {
	key, err := c.uniqueKeyOf(val)
	if err != nil {
		return c.resolve(ctx, err, nil)
	}
	// EvictByKey resolves its own error, so the delegated result is returned as is.
	return c.EvictByKey(ctx, key)
}
