package smartcache

import (
	"context"
	"fmt"
)

// nilCallbackError builds the argument error for a nil callback. method is the exported method name and arg is the
// callback parameter name, for example nilCallbackError("GetByKey", "loader").
func nilCallbackError(method, arg string) error {
	return fmt.Errorf("%w: %s passed to %s", ErrNilCallback, arg, method)
}

// resolve decides what a method returns. This is the only place that decides whether a cache failure is returned,
// reported to the handler, or dropped. Every exported method ends with a call to resolve.
//
// callbackErr is the Callback error, or a contract error. If it is set, it is returned alone and unchanged, and the
// cache failure is dropped. So when a result matches ErrCacheFailed, the Callback succeeded and its value is valid.
// Otherwise a cache failure is returned as an ErrCacheFailed error. When the Manager tolerates cache failures, the
// failure goes to the handler once, and nil is returned instead.
func (c *Cache[T]) resolve(ctx context.Context, callbackErr, cacheErr error) error {
	if callbackErr != nil {
		return callbackErr
	}
	if cacheErr == nil {
		return nil
	}
	if c.opts.OnCacheFailure == nil {
		return cacheErr
	}
	c.opts.OnCacheFailure(ctx, CacheFailure{
		CacheName: c.name,
		Operation: cacheFailureOperation(cacheErr),
		Err:       cacheErr,
	})
	return nil
}
