// Package memstore provides an in-memory smartcache.CacheStore for unit tests and
// light use.
package memstore

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Bytonomics/smartcache"
)

// entry holds a stored value and its optional expiry. A zero expiresAt means
// the entry never expires.
type entry struct {
	val       []byte
	expiresAt time.Time
}

// store is an in-memory smartcache.CacheStore.
type store struct {
	mu      sync.RWMutex
	data    map[string]entry
	members map[string]*membersHash // membersKey -> field->aliasValue (alias-group bookkeeping)
	clock   smartcache.Clock        // stamps expiries and checks them; shared with the alias ops
}

// membersHash is an in-memory members HASH (field -> aliasValue for one primary) with optional expiry.
type membersHash struct {
	fields    map[string]string
	expiresAt time.Time
}

var (
	_ smartcache.CacheStore       = (*store)(nil)
	_ smartcache.BatchCacheStore  = (*store)(nil)
	_ smartcache.AliasCacheStore  = (*store)(nil)
	_ smartcache.PrefixCacheStore = (*store)(nil)
)

// Option configures the store that New builds.
type Option func(*store)

// WithClock sets the clock that stamps and checks expiries. The alias ops that AliasGroup returns use the
// same clock. It panics with smartcache.ErrNilClock when c is nil, because a store without a clock cannot
// expire entries.
func WithClock(c smartcache.Clock) Option {
	if c == nil {
		panic(smartcache.ErrNilClock)
	}
	return func(s *store) { s.clock = c }
}

// New returns a new in-memory smartcache.CacheStore. Without options it expires entries by the system clock.
func New(opts ...Option) smartcache.CacheStore {
	s := &store{data: make(map[string]entry), members: make(map[string]*membersHash), clock: smartcache.SystemClock{}}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// AliasGroup returns memstore's single mode-agnostic AliasOps bound to namespace. One process has no
// Cluster slots, so AliasColocated and AliasSharded behave identically here; the mode only selects
// the key strings (via internal/keyspace) so they match an equivalent redis deployment.
func (s *store) AliasGroup(namespace string, mode smartcache.AliasMode) smartcache.AliasOps {
	return &memAliasOps{s: s, namespace: namespace, sharded: mode == smartcache.AliasSharded}
}

func (s *store) Get(ctx context.Context, key string) ([]byte, error) {
	s.mu.RLock()
	e, ok := s.data[key]
	s.mu.RUnlock()
	if !ok {
		return nil, smartcache.ErrStoreMiss
	}
	if s.expired(e.expiresAt) {
		s.mu.Lock()
		if cur, stillThere := s.data[key]; stillThere && cur.expiresAt.Equal(e.expiresAt) {
			delete(s.data, key)
		}
		s.mu.Unlock()
		return nil, smartcache.ErrStoreMiss
	}
	cp := make([]byte, len(e.val))
	copy(cp, e.val)
	return cp, nil
}

func (s *store) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	cp := make([]byte, len(val))
	copy(cp, val)

	expiresAt := s.expAt(ttl)

	s.mu.Lock()
	s.data[key] = entry{val: cp, expiresAt: expiresAt}
	s.mu.Unlock()
	return nil
}

func (s *store) Delete(ctx context.Context, key string) error {
	s.mu.Lock()
	delete(s.data, key)
	s.mu.Unlock()
	return nil
}

// DeleteByPrefix removes every entry whose storage key starts with keyPrefix (a literal prefix) and returns how many unexpired entries it removed. Expired entries that match are deleted too but not counted. ctx is unused (an in-memory scan does not block).
func (s *store) DeleteByPrefix(ctx context.Context, keyPrefix string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var removed int64
	for key, e := range s.data {
		if !strings.HasPrefix(key, keyPrefix) {
			continue
		}
		if !s.expired(e.expiresAt) {
			removed++
		}
		delete(s.data, key) // deleting during range is safe; members are untouched
	}
	return removed, nil
}

func (s *store) Exists(ctx context.Context, key string) (bool, error) {
	s.mu.RLock()
	e, ok := s.data[key]
	s.mu.RUnlock()
	if !ok {
		return false, nil
	}
	if s.expired(e.expiresAt) {
		return false, nil
	}
	return true, nil
}

// GetMany reads several keys, reusing Get so per-key expiry and the defensive
// copy apply. Absent/expired keys (ErrStoreMiss) are omitted; any other error
// aborts.
func (s *store) GetMany(ctx context.Context, keys []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(keys))
	for _, k := range keys {
		b, err := s.Get(ctx, k)
		switch {
		case err == nil:
			out[k] = b
		case errors.Is(err, smartcache.ErrStoreMiss):
			// absent or expired: omit from the result
		default:
			return nil, err
		}
	}
	return out, nil
}
