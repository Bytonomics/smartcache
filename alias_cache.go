package smartcache

import (
	"bytes"
	"context"
	"errors"
)

// GetByAlias reads a value by one of its alias keys (read-through: on a miss it runs loader, reads
// the value's CacheUniqueKey, and rebuilds the group). Only valid on an alias-group cache. A nil loader returns an
// error matching ErrNilCallback before any work, and never matches ErrCacheFailed. An empty alias field or value
// returns ErrEmptyAlias before any work.
func (c *Cache[T]) GetByAlias(ctx context.Context, alias AliasRef, loader Loader[T]) (*T, Outcome, error) {
	if loader == nil {
		return nil, Loaded, c.resolve(ctx, nilCallbackError("GetByAlias", "loader"), nil)
	}
	if !c.isAliasGroup {
		return nil, Hit, c.resolve(ctx, ErrNotAliasGroup, nil)
	}
	if err := alias.Validate(); err != nil {
		return nil, Loaded, c.resolve(ctx, err, nil)
	}
	// A read or decode failure is a cache failure. The loader still runs, and the failure is reported at the end.
	raw, found, readErr := c.readAliasRaw(ctx, alias)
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
	type loadResult struct {
		val       *T
		populated bool
		cacheErr  error
	}
	doLoad := func() (any, error) {
		val, lerr := c.runLoader(ctx, loader)
		switch {
		case errors.Is(lerr, ErrNotFound):
			// The callback's own not-found error is returned, so the caller gets the source-of-truth answer unchanged.
			return nil, lerr
		case lerr != nil:
			c.metrics.recordLoadError(ctx)
			return nil, lerr
		case val == nil:
			// The loader returned (nil, nil): a contract violation, returned as ErrNilValue and never cached.
			c.metrics.recordLoadError(ctx)
			return nil, ErrNilValue
		}
		pkd, ok := any(val).(UniqueKeyed)
		if !ok {
			return &loadResult{val: val, cacheErr: cacheFailure(OperationKey, ErrNotUniqueKeyed)}, nil
		}
		primary := pkd.CacheUniqueKey()
		if primary == "" {
			return &loadResult{val: val, cacheErr: cacheFailure(OperationKey, ErrNotUniqueKeyed)}, nil
		}
		b, eErr := c.encodeRaw(val)
		if eErr != nil {
			return &loadResult{val: val, cacheErr: eErr}, nil
		}
		if wErr := c.writeAliasRaw(ctx, primary, alias, b, c.positiveTTL()); wErr != nil {
			return &loadResult{val: val, cacheErr: wErr}, nil
		}
		return &loadResult{val: val, populated: true}, nil
	}
	res, lerr := c.loadOnce(ctx, "alias:"+alias.Field+":"+alias.Value, doLoad)
	// Each caller joins its own read or decode failure with the populate failure that singleflight shared.
	var shared error
	if sharedRes, ok := res.(*loadResult); ok && sharedRes != nil {
		shared = sharedRes.cacheErr
	}
	cacheErr := errors.Join(localErr, shared)
	if errors.Is(lerr, ErrNotFound) {
		c.metrics.recordOutcome(ctx, Loaded)
		return nil, Loaded, c.resolve(ctx, lerr, cacheErr)
	}
	if lerr != nil {
		return nil, Loaded, c.resolve(ctx, lerr, cacheErr)
	}
	out, ok := res.(*loadResult)
	if !ok {
		// doLoad returns a *loadResult whenever it returns no error, so this is unreachable.
		return nil, Loaded, c.resolve(ctx, ErrNotFound, cacheErr)
	}
	if out.populated {
		c.metrics.recordOutcome(ctx, Loaded)
		return out.val, Loaded, c.resolve(ctx, nil, cacheErr)
	}
	c.metrics.recordOutcome(ctx, LoadedNotCached)
	return out.val, LoadedNotCached, c.resolve(ctx, nil, cacheErr)
}

// PutAliased runs writer against the source of truth first, then caches writer's value under primaryKey and
// registers alias (one-alias-per-field: re-registering a field replaces its old value). Only valid on
// an alias-group cache. A nil writer returns an error matching ErrNilCallback before any work, and never matches
// ErrCacheFailed.
func (c *Cache[T]) PutAliased(ctx context.Context, primaryKey string, alias AliasRef, writer Writer[T]) (*T, Outcome, error) {
	if writer == nil {
		return nil, Written, c.resolve(ctx, nilCallbackError("PutAliased", "writer"), nil)
	}
	if !c.isAliasGroup {
		return nil, Written, c.resolve(ctx, ErrNotAliasGroup, nil)
	}
	// The alias is checked before the writer runs, so a rejected call never changes the source of truth.
	if err := alias.Validate(); err != nil {
		return nil, Written, c.resolve(ctx, err, nil)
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
		cacheErr = c.writeAliasRaw(ctx, primaryKey, alias, b, c.positiveTTL())
	}
	if cacheErr != nil {
		// The write already committed. Only caching it failed, so the value is still returned.
		c.metrics.recordOutcome(ctx, WrittenNotCached)
		return val, WrittenNotCached, c.resolve(ctx, nil, cacheErr)
	}
	c.metrics.recordOutcome(ctx, Written)
	return val, Written, c.resolve(ctx, nil, nil)
}

// SetAliased caches a value you already hold under primaryKey and registers alias, with no
// writer. Only valid on an alias-group cache. An empty alias field or value returns ErrEmptyAlias before any work.
func (c *Cache[T]) SetAliased(ctx context.Context, primaryKey string, alias AliasRef, val *T) error {
	if !c.isAliasGroup {
		return c.resolve(ctx, ErrNotAliasGroup, nil)
	}
	if err := alias.Validate(); err != nil {
		return c.resolve(ctx, err, nil)
	}
	if val == nil {
		return c.resolve(ctx, ErrNilValue, nil)
	}
	b, err := c.encodeRaw(val)
	if err == nil {
		err = c.writeAliasRaw(ctx, primaryKey, alias, b, c.positiveTTL())
	}
	return c.resolve(ctx, nil, err)
}

// EvictByAlias deletes the whole group reachable through alias. Only valid on an alias-group cache. An empty alias
// field or value returns ErrEmptyAlias before any work.
func (c *Cache[T]) EvictByAlias(ctx context.Context, alias AliasRef) error {
	if !c.isAliasGroup {
		return c.resolve(ctx, ErrNotAliasGroup, nil)
	}
	if err := alias.Validate(); err != nil {
		return c.resolve(ctx, err, nil)
	}
	c.metrics.recordEvict(ctx, 1)
	return c.resolve(ctx, nil, c.evictAliasRaw(ctx, alias))
}
