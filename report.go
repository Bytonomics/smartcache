package smartcache

import "fmt"

// nilCallbackError builds the argument error for a nil callback. method is the exported method name and arg is the
// callback parameter name, for example nilCallbackError("GetByKey", "loader").
func nilCallbackError(method, arg string) error {
	return fmt.Errorf("%w: %s passed to %s", ErrNilCallback, arg, method)
}

// resolve decides what a method returns. This is the only place that decides whether a cache failure is returned
// or tolerated. Every exported method ends with a call to resolve.
//
// dbErr is the callback's error, or a contract error. If it is set, it is returned alone and unchanged, and the
// cache failure is dropped. So when a result matches ErrCacheFailed, the callback succeeded and its value is valid.
// Otherwise a cache failure is returned as an ErrCacheFailed error, or dropped when TolerateCacheErrors is set.
func (c *Cache[T]) resolve(dbErr, cacheErr error) error {
	if dbErr != nil {
		return dbErr
	}
	if cacheErr != nil && !c.opts.TolerateCacheErrors {
		return cacheErr
	}
	return nil
}
