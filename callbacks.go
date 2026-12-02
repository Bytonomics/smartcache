package smartcache

import (
	"context"
)

// This file is the only place that calls the Callbacks: the Loader, the Writer, the Deleter, the Keys deleter, and the
// Load-missing function. Each helper returns the Callback's result and error unchanged.

// runLoader calls loader and records its latency.
func (c *Cache[T]) runLoader(ctx context.Context, loader Loader[T]) (*T, error) {
	start := c.clock.Now()
	val, err := loader(ctx)
	elapsed := c.clock.Now().Sub(start)
	c.metrics.recordLoadLatencySeconds(ctx, elapsed.Seconds())
	return val, err
}

// loadOnce runs load once per key across concurrent callers (singleflight), or directly when singleflight is
// disabled. Every caller whose load was shared with another caller is counted in the load_shared metric.
func (c *Cache[T]) loadOnce(ctx context.Context, key string, load func() (any, error)) (any, error) {
	if c.group == nil {
		return load()
	}
	res, err, shared := c.group.Do(key, load)
	if shared {
		c.metrics.recordLoadShared(ctx)
	}
	return res, err
}

// runWriter calls writer.
func (c *Cache[T]) runWriter(ctx context.Context, writer Writer[T]) (*T, error) {
	return writer(ctx)
}

// runDeleter calls deleter.
func (c *Cache[T]) runDeleter(ctx context.Context, deleter Deleter) error {
	return deleter(ctx)
}

// runKeysDeleter calls keysDeleter.
func (c *Cache[T]) runKeysDeleter(ctx context.Context, keysDeleter KeysDeleter) ([]string, error) {
	return keysDeleter(ctx)
}

// runLoadMissing calls the batch loader for the missing keys and records its latency.
func (c *Cache[T]) runLoadMissing(
	ctx context.Context,
	loadMissing func(ctx context.Context, missing []string) (map[string]*T, error),
	missing []string,
) (map[string]*T, error) {
	start := c.clock.Now()
	loaded, err := loadMissing(ctx, missing)
	elapsed := c.clock.Now().Sub(start)
	c.metrics.recordLoadLatencySeconds(ctx, elapsed.Seconds())
	return loaded, err
}
