package smartcache

import (
	"context"
	"errors"
)

// Deleter removes a row from the source of truth.
type Deleter func(ctx context.Context) error

// KeysDeleter removes rows from the source of truth and returns the cache keys of the removed rows.
type KeysDeleter func(ctx context.Context) ([]string, error)

// DeleteByKey runs deleter to remove a row from the source of truth, then evicts key from the cache. The
// deleter always runs after the argument check. A nil deleter returns an error matching ErrNilCallback before any
// work, and never matches ErrCacheFailed. A deleter error is returned unchanged, and the cache is left
// untouched. A cache failure during eviction returns DeletedNotEvicted with ErrCacheFailed, or nil when
// the Manager tolerates cache failures. The Outcome describes what the deleter did.
func (c *Cache[T]) DeleteByKey(ctx context.Context, key string, deleter Deleter) (Outcome, error) {
	if deleter == nil {
		return Deleted, c.resolve(ctx, nilCallbackError("DeleteByKey", "deleter"), nil)
	}
	if callbackErr := c.runDeleter(ctx, deleter); callbackErr != nil {
		return Deleted, c.resolve(ctx, callbackErr, nil)
	}
	return c.deleteOutcome(ctx, c.evictKeys(ctx, key))
}

// Delete is the value-derived form of DeleteByKey. It derives the key from val.CacheUniqueKey()
// before it runs deleter. If the key cannot be derived (val is nil, or T is not UniqueKeyed, or the key is
// empty), it returns that error and does not run deleter, so nothing is committed without an eviction.
// A nil deleter returns an error matching ErrNilCallback before any work, even when val is nil, and never matches
// ErrCacheFailed. The returned Outcome is a placeholder when the deleter did not run or failed. It is meaningful
// when the error is nil or matches ErrCacheFailed.
func (c *Cache[T]) Delete(ctx context.Context, val *T, deleter Deleter) (Outcome, error) {
	if deleter == nil {
		return Deleted, c.resolve(ctx, nilCallbackError("Delete", "deleter"), nil)
	}
	key, err := c.uniqueKeyOf(val)
	if err != nil {
		return Deleted, c.resolve(ctx, err, nil)
	}
	// DeleteByKey resolves its own error, so the delegated result is returned as is.
	return c.DeleteByKey(ctx, key, deleter)
}

// DeleteManyByKey runs keysDeleter, then evicts the keys it returns with EvictManyByKey.
//
// A keysDeleter error is returned unchanged, and nothing is evicted, even when keysDeleter also returned
// keys. If some keys fail to evict, the others are still evicted, and the result is DeletedNotEvicted with an
// ErrCacheFailed error (nil when the Manager tolerates cache failures). An empty key list evicts nothing and returns
// Deleted. A nil keysDeleter returns an error matching ErrNilCallback before any work, and never matches
// ErrCacheFailed.
func (c *Cache[T]) DeleteManyByKey(ctx context.Context, keysDeleter KeysDeleter) (Outcome, error) {
	if keysDeleter == nil {
		return Deleted, c.resolve(ctx, nilCallbackError("DeleteManyByKey", "keysDeleter"), nil)
	}
	keys, callbackErr := c.runKeysDeleter(ctx, keysDeleter)
	if callbackErr != nil {
		return Deleted, c.resolve(ctx, callbackErr, nil)
	}
	return c.deleteOutcome(ctx, c.evictKeys(ctx, keys...))
}

// DeleteByAlias runs deleter, then evicts the alias-group record reachable through alias, together with
// every alias of that record. It is the alias-aware counterpart of DeleteByKey.
//
// A nil deleter returns an error matching ErrNilCallback before any work, even on a cache built with Register,
// and never matches ErrCacheFailed. It returns ErrNotAliasGroup on a cache built with Register, before deleter
// runs. An empty alias field or value returns ErrEmptyAlias before deleter runs. A deleter error is returned
// unchanged and evicts nothing. A failed eviction after a successful delete returns DeletedNotEvicted with an
// ErrCacheFailed error (nil when the Manager tolerates cache failures).
func (c *Cache[T]) DeleteByAlias(ctx context.Context, alias AliasRef, deleter Deleter) (Outcome, error) {
	if deleter == nil {
		return Deleted, c.resolve(ctx, nilCallbackError("DeleteByAlias", "deleter"), nil)
	}
	if !c.isAliasGroup {
		return Deleted, c.resolve(ctx, ErrNotAliasGroup, nil)
	}
	if err := alias.Validate(); err != nil {
		return Deleted, c.resolve(ctx, err, nil)
	}
	if callbackErr := c.runDeleter(ctx, deleter); callbackErr != nil {
		return Deleted, c.resolve(ctx, callbackErr, nil)
	}
	c.metrics.recordEvict(ctx, 1)
	return c.deleteOutcome(ctx, c.evictAliasRaw(ctx, alias))
}

// DeleteByKeyPrefix runs deleter, then evicts every entry whose key starts with keyPrefix, and returns the
// number of entries removed.
//
// Argument errors (a nil deleter, an empty or wildcard keyPrefix) are returned before deleter runs. A nil deleter
// returns an error matching ErrNilCallback, checked first, before any other argument check, and it never matches
// ErrCacheFailed. The deleter always runs after the argument checks, and a deleter error is returned unchanged with
// a zero count. A failed prefix eviction returns the count removed so far with DeletedNotEvicted and an
// ErrCacheFailed error (nil when the Manager tolerates cache failures). A store without prefix eviction still runs the
// deleter, and its error also matches ErrPrefixEvictNotSupported.
func (c *Cache[T]) DeleteByKeyPrefix(ctx context.Context, keyPrefix string, deleter Deleter) (int64, Outcome, error) {
	if deleter == nil {
		return 0, Deleted, c.resolve(ctx, nilCallbackError("DeleteByKeyPrefix", "deleter"), nil)
	}
	if err := validateKeyPrefix(keyPrefix); err != nil {
		return 0, Deleted, c.resolve(ctx, err, nil)
	}
	if callbackErr := c.runDeleter(ctx, deleter); callbackErr != nil {
		return 0, Deleted, c.resolve(ctx, callbackErr, nil)
	}
	n, evictErr := c.evictPrefixRaw(ctx, keyPrefix)
	if n > 0 {
		c.metrics.recordEvict(ctx, n)
	}
	// A store without prefix eviction is a cache-layer gap, and the delete has already committed. It is
	// reported as an eviction failure that wraps the unsupported error.
	if errors.Is(evictErr, ErrPrefixEvictNotSupported) {
		evictErr = cacheFailure(OperationEvict, evictErr)
	}
	outcome, err := c.deleteOutcome(ctx, evictErr)
	return n, outcome, err
}

// deleteOutcome records and returns the outcome of a delete whose deleter succeeded. A nil evictErr means
// the cache entry was evicted (Deleted). A non-nil evictErr means the row was deleted but the cache still
// holds the entry (DeletedNotEvicted).
func (c *Cache[T]) deleteOutcome(ctx context.Context, evictErr error) (Outcome, error) {
	if evictErr != nil {
		c.metrics.recordOutcome(ctx, DeletedNotEvicted)
		return DeletedNotEvicted, c.resolve(ctx, nil, evictErr)
	}
	c.metrics.recordOutcome(ctx, Deleted)
	return Deleted, c.resolve(ctx, nil, nil)
}
