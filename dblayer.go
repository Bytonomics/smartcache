package smartcache

import (
	"context"
	"time"
)

// This file is the only place that calls the caller's callbacks: the loader, the writer, the deleter, the keys
// deleter, and the batch loader. Each helper returns the callback's result and error unchanged.

// runLoader calls loader and records its latency.
func (c *Cache[T]) runLoader(ctx context.Context, loader Loader[T]) (*T, error) {
	start := time.Now()
	val, err := loader(ctx)
	c.metrics.recordLoadLatencySeconds(ctx, time.Since(start).Seconds())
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
	start := time.Now()
	loaded, err := loadMissing(ctx, missing)
	c.metrics.recordLoadLatencySeconds(ctx, time.Since(start).Seconds())
	return loaded, err
}
