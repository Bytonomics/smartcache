// Package redisstore provides a go-redis-backed smartcache.CacheStore.
//
// New requires a connection that also implements KeyScanner. A raw *redis.Client does not, so wrap it
// (embed the client and add ScanKeys through ScanAll). New panics with ErrKeyScannerRequired otherwise.
package redisstore

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Bytonomics/smartcache"
)

// ErrKeyScannerRequired is the value New panics with when its connection does not implement KeyScanner.
// It is a wiring error, not a runtime condition: prefix eviction could never run on such a store.
var ErrKeyScannerRequired = errors.New("redisstore: conn must implement KeyScanner (ScanKeys)")

// RedisConn is the minimal slice of the go-redis client API that redisstore uses. It is also trivially
// fakeable in tests. A raw *redis.Client does not satisfy New's requirement; wrap it so it also implements
// KeyScanner.
type RedisConn interface {
	Get(ctx context.Context, key string) *redis.StringCmd
	Set(ctx context.Context, key string, value any, ttl time.Duration) *redis.StatusCmd
	Del(ctx context.Context, keys ...string) *redis.IntCmd
	Exists(ctx context.Context, keys ...string) *redis.IntCmd
	MGet(ctx context.Context, keys ...string) *redis.SliceCmd
	// Eval runs a Lua script server-side (used by the alias-group store). *redis.Client
	// satisfies this. Signature matches go-redis v9's Cmdable.Eval.
	Eval(ctx context.Context, script string, keys []string, args ...any) *redis.Cmd
}

// store is a go-redis-backed smartcache.CacheStore with prefix eviction. Its scanner is never nil, because
// New panics for a connection that cannot scan.
type store struct {
	conn    RedisConn
	scanner KeyScanner
}

var (
	_ smartcache.CacheStore       = (*store)(nil)
	_ smartcache.BatchCacheStore  = (*store)(nil)
	_ smartcache.AliasCacheStore  = (*store)(nil)
	_ smartcache.PrefixCacheStore = (*store)(nil)
)

// New returns a smartcache.CacheStore backed by conn. conn must implement KeyScanner, because prefix
// eviction needs it. New panics with ErrKeyScannerRequired when conn does not implement KeyScanner, and
// when conn is nil. Without a scanner, prefix eviction would be impossible: that is a wiring bug, not a
// runtime condition, so it fails at construction.
func New(conn RedisConn) smartcache.CacheStore {
	sc, ok := conn.(KeyScanner)
	if !ok {
		panic(ErrKeyScannerRequired)
	}
	return &store{conn: conn, scanner: sc}
}

// AliasGroup returns the alias strategy for the namespace and slot mode: colocatedOps for AliasColocated
// (single-slot atomic Lua) or shardedOps for AliasSharded (distributed, read-repair). Both implement
// smartcache.PrefixAliasOps.
func (s *store) AliasGroup(namespace string, mode smartcache.AliasMode) smartcache.AliasOps {
	if mode == smartcache.AliasSharded {
		return &shardedOps{conn: s.conn, namespace: namespace, scanner: s.scanner}
	}
	return &colocatedOps{conn: s.conn, namespace: namespace, scanner: s.scanner}
}

func (s *store) Get(ctx context.Context, key string) ([]byte, error) {
	b, err := s.conn.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, smartcache.ErrStoreMiss
	}
	return b, err
}

func (s *store) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	return s.conn.Set(ctx, key, val, ttl).Err()
}

func (s *store) Delete(ctx context.Context, key string) error {
	return s.conn.Del(ctx, key).Err()
}

func (s *store) Exists(ctx context.Context, key string) (bool, error) {
	n, err := s.conn.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// GetMany reads several keys with a single Redis MGET. Present values are
// returned as bytes keyed by the requested key; absent keys (nil in the MGET
// reply) are omitted. A transport error aborts.
func (s *store) GetMany(ctx context.Context, keys []string) (map[string][]byte, error) {
	if len(keys) == 0 {
		return map[string][]byte{}, nil
	}
	vals, err := s.conn.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(keys))
	for i, v := range vals {
		if i >= len(keys) {
			break
		}
		switch t := v.(type) {
		case string:
			out[keys[i]] = []byte(t)
		case []byte:
			out[keys[i]] = t
		default:
			// nil (absent) or an unexpected type: omit
		}
	}
	return out, nil
}

// DeleteByPrefix removes every key that starts with the literal keyPrefix. It finds the keys with
// SCAN and deletes them one DEL per key, so Redis Cluster never receives a cross-slot command. It
// returns the number of keys deleted. A failed DEL does not stop the sweep: the remaining keys
// are still deleted, and the joined errors are returned together with the count.
func (s *store) DeleteByPrefix(ctx context.Context, keyPrefix string) (int64, error) {
	var deleted int64
	var errs []error
	scanErr := classifyScanError(s.scanner.ScanKeys(ctx, globLiteral(keyPrefix)+"*", func(keys []string) error {
		for _, k := range keys {
			n, err := s.conn.Del(ctx, k).Result()
			if err != nil {
				errs = append(errs, err)
				continue
			}
			deleted += n
		}
		return nil
	}))
	if scanErr != nil {
		errs = append(errs, scanErr)
	}
	return deleted, errors.Join(errs...)
}
