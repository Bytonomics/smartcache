package memstore

import (
	"context"
	"strings"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/internal/keyspace"
)

// memAliasOps is memstore's single, mode-agnostic AliasOps. Members are a field->aliasValue HASH;
// reads validate the alias against that HASH (parity with the redisstore Sharded read-repair).
type memAliasOps struct {
	s         *store
	namespace string
	sharded   bool
}

var (
	_ smartcache.AliasOps       = (*memAliasOps)(nil)
	_ smartcache.PrefixAliasOps = (*memAliasOps)(nil)
)

func (o *memAliasOps) valueKey(pk string) string {
	return keyspace.ValueKey(o.namespace, pk, o.sharded)
}
func (o *memAliasOps) membersKey(pk string) string {
	return keyspace.MembersKey(o.namespace, pk, o.sharded)
}
func (o *memAliasOps) pointerKey(field, value string) string {
	return keyspace.PointerKey(o.namespace, field, value, o.sharded)
}

func (o *memAliasOps) GetValue(ctx context.Context, primary string) ([]byte, error) {
	o.s.mu.RLock()
	defer o.s.mu.RUnlock()
	e, ok := o.s.data[o.valueKey(primary)]
	if !ok || o.s.expired(e.expiresAt) {
		return nil, smartcache.ErrStoreMiss
	}
	return cloneBytes(e.val), nil
}

func (o *memAliasOps) SetValue(ctx context.Context, primary string, val []byte, ttl time.Duration) error {
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	o.writeValueLocked(primary, val, ttl)
	o.refreshGroupLocked(primary, ttl)
	return nil
}

func (o *memAliasOps) SetByAlias(ctx context.Context, primary string, ref smartcache.AliasRef, val []byte, ttl time.Duration) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	o.writeValueLocked(primary, val, ttl)

	mkey := o.membersKey(primary)
	mh := o.s.members[mkey]
	if mh != nil {
		if oldVal, ok := mh.fields[ref.Field]; ok && oldVal != ref.Value {
			delete(o.s.data, o.pointerKey(ref.Field, oldVal)) // one-per-field: drop replaced value's pointer
		}
	}
	pkey := o.pointerKey(ref.Field, ref.Value)
	if pe, ok := o.s.data[pkey]; ok { // steal: pointer already targets a different primary
		if oldPk := string(pe.val); oldPk != primary {
			if oldMh := o.s.members[o.membersKey(oldPk)]; oldMh != nil {
				delete(oldMh.fields, ref.Field)
			}
		}
	}
	o.s.data[pkey] = entry{val: []byte(primary), expiresAt: o.s.expAt(ttl)}
	if mh == nil {
		mh = &membersHash{fields: make(map[string]string)}
		o.s.members[mkey] = mh
	}
	mh.fields[ref.Field] = ref.Value
	o.refreshGroupLocked(primary, ttl)
	return nil
}

func (o *memAliasOps) GetByAlias(ctx context.Context, ref smartcache.AliasRef) ([]byte, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	o.s.mu.RLock()
	defer o.s.mu.RUnlock()
	pe, ok := o.s.data[o.pointerKey(ref.Field, ref.Value)]
	if !ok || o.s.expired(pe.expiresAt) {
		return nil, smartcache.ErrStoreMiss
	}
	pk := string(pe.val)
	mh := o.s.members[o.membersKey(pk)]
	if mh == nil || o.s.expired(mh.expiresAt) || mh.fields[ref.Field] != ref.Value { // validate-on-read
		return nil, smartcache.ErrStoreMiss
	}
	e, ok := o.s.data[o.valueKey(pk)]
	if !ok || o.s.expired(e.expiresAt) {
		return nil, smartcache.ErrStoreMiss
	}
	return cloneBytes(e.val), nil
}

func (o *memAliasOps) EvictByPrimary(ctx context.Context, primary string) error {
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	o.evictLocked(primary)
	return nil
}

// EvictByPrimaryPrefix removes every record whose primary key starts with primaryPrefix (a literal
// prefix), cascading to each record's members hash and alias pointers exactly like EvictByPrimary.
// It does not require the record's value to be unexpired. It returns the number of distinct records
// removed: a record counts when its value or its members hash was present.
func (o *memAliasOps) EvictByPrimaryPrefix(ctx context.Context, primaryPrefix string) (int64, error) {
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	// Collect the matching primaries first, then evict, so no map is mutated while it is ranged.
	primaries := make(map[string]struct{})
	for k := range o.s.data {
		if pk, ok := keyspace.PrimaryFromValueKey(o.namespace, k, o.sharded); ok && strings.HasPrefix(pk, primaryPrefix) {
			primaries[pk] = struct{}{}
		}
	}
	for mk := range o.s.members {
		if pk, ok := keyspace.PrimaryFromMembersKey(o.namespace, mk, o.sharded); ok && strings.HasPrefix(pk, primaryPrefix) {
			primaries[pk] = struct{}{}
		}
	}
	for pk := range primaries {
		o.evictLocked(pk)
	}
	return int64(len(primaries)), nil
}

func (o *memAliasOps) EvictByAlias(ctx context.Context, ref smartcache.AliasRef) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	pe, ok := o.s.data[o.pointerKey(ref.Field, ref.Value)]
	if !ok {
		return nil
	}
	o.evictLocked(string(pe.val))
	return nil
}

func (o *memAliasOps) writeValueLocked(primary string, val []byte, ttl time.Duration) {
	o.s.data[o.valueKey(primary)] = entry{val: cloneBytes(val), expiresAt: o.s.expAt(ttl)}
}

func (o *memAliasOps) refreshGroupLocked(primary string, ttl time.Duration) {
	mh := o.s.members[o.membersKey(primary)]
	if mh == nil {
		return
	}
	exp := o.s.expAt(ttl)
	mh.expiresAt = exp
	for field, value := range mh.fields {
		pkey := o.pointerKey(field, value)
		if e, ok := o.s.data[pkey]; ok {
			e.expiresAt = exp
			o.s.data[pkey] = e
		}
	}
}

func (o *memAliasOps) evictLocked(primary string) {
	delete(o.s.data, o.valueKey(primary))
	mkey := o.membersKey(primary)
	if mh := o.s.members[mkey]; mh != nil {
		for field, value := range mh.fields {
			delete(o.s.data, o.pointerKey(field, value))
		}
	}
	delete(o.s.members, mkey)
}

// expAt returns the expiry for a write with ttl: now plus ttl by the store's clock, or the zero time (no
// expiry) when ttl <= 0.
func (s *store) expAt(ttl time.Duration) time.Time {
	if ttl > 0 {
		return s.clock.Now().Add(ttl)
	}
	return time.Time{}
}

// expired reports whether a non-zero expiry is in the past by the store's clock. A zero expiry never expires.
func (s *store) expired(t time.Time) bool {
	return !t.IsZero() && s.clock.Now().After(t)
}

func cloneBytes(b []byte) []byte {
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp
}
