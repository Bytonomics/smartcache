package redisstore

import (
	"context"
	_ "embed"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/internal/keyspace"
)

//go:embed scripts/colocated/get.lua
var colocatedGetScript string

//go:embed scripts/colocated/put.lua
var colocatedPutScript string

//go:embed scripts/colocated/evict_by_primary.lua
var colocatedEvictByPrimaryScript string

//go:embed scripts/colocated/evict_by_alias.lua
var colocatedEvictByAliasScript string

// colocatedOps implements smartcache.AliasOps with every key under one {namespace} slot, so each op is a
// single atomic Lua. Members are a HASH field->aliasValue; reverse pointers store the primary key.
type colocatedOps struct {
	conn      RedisConn
	namespace string
	// scanner runs EvictByPrimaryPrefix. It is never nil: New requires a KeyScanner connection.
	scanner KeyScanner
}

var (
	_ smartcache.AliasOps       = (*colocatedOps)(nil)
	_ smartcache.PrefixAliasOps = (*colocatedOps)(nil)
)

func (o *colocatedOps) GetValue(ctx context.Context, primary string) ([]byte, error) {
	b, err := o.conn.Get(ctx, keyspace.ValueKey(o.namespace, primary, false)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, smartcache.ErrStoreMiss
	}
	return b, err
}

func (o *colocatedOps) SetValue(ctx context.Context, primary string, val []byte, ttl time.Duration) error {
	return o.put(ctx, primary, smartcache.AliasRef{}, val, ttl)
}

func (o *colocatedOps) SetByAlias(ctx context.Context, primary string, ref smartcache.AliasRef, val []byte, ttl time.Duration) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	return o.put(ctx, primary, ref, val, ttl)
}

func (o *colocatedOps) put(ctx context.Context, primary string, ref smartcache.AliasRef, val []byte, ttl time.Duration) error {
	keys := []string{keyspace.ValueKey(o.namespace, primary, false), keyspace.MembersKey(o.namespace, primary, false)}
	args := []any{
		val, ttl.Milliseconds(), ref.Field, ref.Value, primary,
		keyspace.ColocatedGrpPrefix(o.namespace), keyspace.ColocatedMembersPrefix(o.namespace),
	}
	return o.conn.Eval(ctx, colocatedPutScript, keys, args...).Err()
}

func (o *colocatedOps) GetByAlias(ctx context.Context, ref smartcache.AliasRef) ([]byte, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	res, err := o.conn.Eval(ctx, colocatedGetScript,
		[]string{keyspace.PointerKey(o.namespace, ref.Field, ref.Value, false)},
		keyspace.ColocatedValuePrefix(o.namespace)).Result()
	if errors.Is(err, redis.Nil) {
		return nil, smartcache.ErrStoreMiss
	}
	if err != nil {
		return nil, err
	}
	switch v := res.(type) {
	case string:
		return []byte(v), nil
	case []byte:
		return v, nil
	default:
		return nil, smartcache.ErrStoreMiss
	}
}

func (o *colocatedOps) EvictByPrimary(ctx context.Context, primary string) error {
	keys := []string{keyspace.ValueKey(o.namespace, primary, false), keyspace.MembersKey(o.namespace, primary, false)}
	return o.conn.Eval(ctx, colocatedEvictByPrimaryScript, keys, keyspace.ColocatedGrpPrefix(o.namespace)).Err()
}

func (o *colocatedOps) EvictByAlias(ctx context.Context, ref smartcache.AliasRef) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	return o.conn.Eval(ctx, colocatedEvictByAliasScript,
		[]string{keyspace.PointerKey(o.namespace, ref.Field, ref.Value, false)},
		keyspace.ColocatedValuePrefix(o.namespace), keyspace.ColocatedMembersPrefix(o.namespace), keyspace.ColocatedGrpPrefix(o.namespace)).Err()
}

// EvictByPrimaryPrefix evicts every record whose primary key starts with primaryPrefix, one
// EvictByPrimary per record. It returns the number of records evicted.
func (o *colocatedOps) EvictByPrimaryPrefix(ctx context.Context, primaryPrefix string) (int64, error) {
	return evictByPrimaryPrefix(ctx, o.scanner, o.namespace, false, primaryPrefix, o.EvictByPrimary)
}
