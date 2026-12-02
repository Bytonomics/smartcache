package smartcache

import (
	"context"
	"errors"
	"time"

	"github.com/Bytonomics/smartcache/internal/keyspace"
)

// This file is the only place that touches the cache backend: the store, the batch store, the prefix store,
// the alias ops, and the codec. Every primitive returns a cache-layer failure already tagged by cacheFailure,
// or nil. A store miss is not a failure.

// cacheFailure tags a failure of the cache layer. The result wraps ErrCacheFailed, the operation, and the real
// cause. Several causes of one operation are joined first and wrapped once. It returns nil when no cause is given.
func cacheFailure(op CacheOperation, causes ...error) error {
	cause := errors.Join(causes...)
	if cause == nil {
		return nil
	}
	return &cacheFailureError{op: op, cause: cause}
}

// bindAliasGroup attaches the alias strategy for the cache's namespace and mode. It also records the prefix
// capability when the strategy has it. It runs once, from RegisterAliasGroup.
func (c *Cache[T]) bindAliasGroup(store AliasCacheStore, mode AliasMode) {
	c.aliasOps = store.AliasGroup(c.opts.Namespace, mode)
	if pa, ok := c.aliasOps.(PrefixAliasOps); ok {
		c.prefixAlias = pa
	}
	c.isAliasGroup = true
}

// readRaw reads the bytes stored under key. found is false for a miss, which is not a failure.
func (c *Cache[T]) readRaw(ctx context.Context, key string) (raw []byte, found bool, err error) {
	var b []byte
	var gErr error
	if c.isAliasGroup {
		b, gErr = c.aliasOps.GetValue(ctx, key)
	} else {
		b, gErr = c.store.Get(ctx, c.fullKey(key))
	}
	if errors.Is(gErr, ErrStoreMiss) {
		return nil, false, nil
	}
	if gErr != nil {
		return nil, false, cacheFailure(OperationRead, gErr)
	}
	return b, true, nil
}

// writeRaw stores b under key with ttl. Alias-group caches refresh the group TTL through SetValue.
func (c *Cache[T]) writeRaw(ctx context.Context, key string, b []byte, ttl time.Duration) error {
	var err error
	if c.isAliasGroup {
		err = c.aliasOps.SetValue(ctx, key, b, ttl)
	} else {
		err = c.store.Set(ctx, c.fullKey(key), b, ttl)
	}
	return cacheFailure(OperationWrite, err)
}

// evictRaw deletes the entry for key. Alias-group caches cascade through EvictByPrimary.
func (c *Cache[T]) evictRaw(ctx context.Context, key string) error {
	var err error
	if c.isAliasGroup {
		err = c.aliasOps.EvictByPrimary(ctx, key)
	} else {
		err = c.store.Delete(ctx, c.fullKey(key))
	}
	return cacheFailure(OperationEvict, err)
}

// readAliasRaw reads the record that ref resolves to. found is false for a miss.
func (c *Cache[T]) readAliasRaw(ctx context.Context, ref AliasRef) (raw []byte, found bool, err error) {
	b, gErr := c.aliasOps.GetByAlias(ctx, ref)
	if errors.Is(gErr, ErrStoreMiss) {
		return nil, false, nil
	}
	if gErr != nil {
		return nil, false, cacheFailure(OperationRead, gErr)
	}
	return b, true, nil
}

// writeAliasRaw registers ref for primary and stores b.
func (c *Cache[T]) writeAliasRaw(ctx context.Context, primary string, ref AliasRef, b []byte, ttl time.Duration) error {
	return cacheFailure(OperationWrite, c.aliasOps.SetByAlias(ctx, primary, ref, b, ttl))
}

// evictAliasRaw removes the whole group reachable through ref.
func (c *Cache[T]) evictAliasRaw(ctx context.Context, ref AliasRef) error {
	return cacheFailure(OperationEvict, c.aliasOps.EvictByAlias(ctx, ref))
}

// encodeRaw serializes v.
func (c *Cache[T]) encodeRaw(v *T) ([]byte, error) {
	b, err := c.codec.Marshal(v)
	if err != nil {
		return nil, cacheFailure(OperationEncode, err)
	}
	return b, nil
}

// decodeRaw deserializes raw into v.
func (c *Cache[T]) decodeRaw(raw []byte, v *T) error {
	return cacheFailure(OperationDecode, c.codec.Unmarshal(raw, v))
}

// readManyRaw reads the bytes of every key in one batch when the store supports it, and key by key otherwise.
// A key that cannot be read is absent from the result, and the read failures come back as one error.
func (c *Cache[T]) readManyRaw(ctx context.Context, keys []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(keys))
	if !c.isAliasGroup && c.batch != nil {
		full := make([]string, len(keys))
		fullToLogical := make(map[string]string, len(keys))
		for i, k := range keys {
			fk := c.fullKey(k)
			full[i] = fk
			fullToLogical[fk] = k
		}
		got, err := c.batch.GetMany(ctx, full)
		if err != nil {
			return out, cacheFailure(OperationRead, err)
		}
		for fk, b := range got {
			out[fullToLogical[fk]] = b
		}
		return out, nil
	}
	var errs []error
	for _, k := range keys {
		b, found, err := c.readRaw(ctx, k)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if found {
			out[k] = b
		}
	}
	return out, errors.Join(errs...)
}

// evictPrefixRaw removes every entry whose key starts with keyPrefix. It returns the count removed so far with
// any failure. A store without prefix eviction returns ErrPrefixEvictNotSupported, untagged.
func (c *Cache[T]) evictPrefixRaw(ctx context.Context, keyPrefix string) (int64, error) {
	if c.isAliasGroup {
		if c.prefixAlias == nil {
			return 0, ErrPrefixEvictNotSupported
		}
		n, err := c.prefixAlias.EvictByPrimaryPrefix(ctx, keyPrefix)
		return n, prefixEvictFailure(err)
	}
	if c.prefixStore == nil {
		return 0, ErrPrefixEvictNotSupported
	}
	n, err := c.prefixStore.DeleteByPrefix(ctx, keyspace.NonAliasKeyPrefix(c.opts.Namespace, keyPrefix))
	return n, prefixEvictFailure(err)
}

// prefixEvictFailure tags a failure of prefix eviction. A store that cannot prefix-evict is a contract error,
// not a cache failure, so an error that matches ErrPrefixEvictNotSupported is returned untagged, the same as a
// store that has no prefix eviction at all. Every other error is tagged by cacheFailure.
func prefixEvictFailure(err error) error {
	if errors.Is(err, ErrPrefixEvictNotSupported) {
		return err
	}
	return cacheFailure(OperationEvict, err)
}
