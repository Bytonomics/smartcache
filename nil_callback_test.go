package smartcache_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
)

// touchSpy wraps an AliasCacheStore and counts every store call that reaches it, including the alias ops that
// AliasGroup returns. It serves plain and alias-group caches alike.
type touchSpy struct {
	smartcache.AliasCacheStore
	touches *atomic.Int64
}

// Get counts the call and delegates it.
func (s touchSpy) Get(ctx context.Context, key string) ([]byte, error) {
	s.touches.Add(1)
	return s.AliasCacheStore.Get(ctx, key)
}

// Set counts the call and delegates it.
func (s touchSpy) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	s.touches.Add(1)
	return s.AliasCacheStore.Set(ctx, key, val, ttl)
}

// Delete counts the call and delegates it.
func (s touchSpy) Delete(ctx context.Context, key string) error {
	s.touches.Add(1)
	return s.AliasCacheStore.Delete(ctx, key)
}

// AliasGroup counts the call and returns alias ops that count every call they receive.
func (s touchSpy) AliasGroup(namespace string, mode smartcache.AliasMode) smartcache.AliasOps {
	s.touches.Add(1)
	return touchAliasOps{AliasOps: s.AliasCacheStore.AliasGroup(namespace, mode), touches: s.touches}
}

// touchAliasOps counts every alias operation it receives and delegates it.
type touchAliasOps struct {
	smartcache.AliasOps
	touches *atomic.Int64
}

// GetValue counts the call and delegates it.
func (o touchAliasOps) GetValue(ctx context.Context, primary string) ([]byte, error) {
	o.touches.Add(1)
	return o.AliasOps.GetValue(ctx, primary)
}

// SetValue counts the call and delegates it.
func (o touchAliasOps) SetValue(ctx context.Context, primary string, val []byte, ttl time.Duration) error {
	o.touches.Add(1)
	return o.AliasOps.SetValue(ctx, primary, val, ttl)
}

// EvictByPrimary counts the call and delegates it.
func (o touchAliasOps) EvictByPrimary(ctx context.Context, primary string) error {
	o.touches.Add(1)
	return o.AliasOps.EvictByPrimary(ctx, primary)
}

// GetByAlias counts the call and delegates it.
func (o touchAliasOps) GetByAlias(ctx context.Context, ref smartcache.AliasRef) ([]byte, error) {
	o.touches.Add(1)
	return o.AliasOps.GetByAlias(ctx, ref)
}

// SetByAlias counts the call and delegates it.
func (o touchAliasOps) SetByAlias(ctx context.Context, primary string, ref smartcache.AliasRef, val []byte, ttl time.Duration) error {
	o.touches.Add(1)
	return o.AliasOps.SetByAlias(ctx, primary, ref, val, ttl)
}

// EvictByAlias counts the call and delegates it.
func (o touchAliasOps) EvictByAlias(ctx context.Context, ref smartcache.AliasRef) error {
	o.touches.Add(1)
	return o.AliasOps.EvictByAlias(ctx, ref)
}

// nilCallbackCache registers an aliasUser cache over store with the manager options of one mode. alias selects an
// alias-group cache instead of a plain cache, and mode is the alias slot mode of an alias-group cache.
func nilCallbackCache(t *testing.T, store smartcache.AliasCacheStore, alias bool, mode smartcache.AliasMode, opts []smartcache.ManagerOption) *smartcache.Cache[aliasUser] {
	t.Helper()
	mgr, err := smartcache.NewManager(store, opts...)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	eo := &smartcache.EntityOptions{TTL: ptr(time.Minute), AliasMode: ptr(mode)}
	var c *smartcache.Cache[aliasUser]
	if alias {
		c, err = smartcache.RegisterAliasGroup[aliasUser](mgr, "nil-cb-alias", eo)
	} else {
		c, err = smartcache.Register[aliasUser](mgr, "nil-cb", eo)
	}
	if err != nil {
		t.Fatalf("register cache: %v", err)
	}
	return c
}

// nilCallbackRow is one method call with a nil callback argument. The call must return ErrNilCallback with the exact
// text wantMsg, return a nil value, and leave the store untouched.
type nilCallbackRow struct {
	name string
	// alias runs the row on an alias-group cache. Otherwise the row runs on a plain cache.
	alias bool
	// mode is the alias slot mode of an alias-group row. The zero value is AliasColocated.
	mode smartcache.AliasMode
	// wantMsg is the exact error text: "smartcache: nil callback: <argument> passed to <Method>".
	wantMsg string
	// call runs the method with a nil callback. It reports whether the returned value is zero (a nil pointer, a nil
	// map, or a zero count) and returns the Outcome. The Delete methods return no value, so they report true.
	call func(ctx context.Context, c *smartcache.Cache[aliasUser]) (zero bool, outcome smartcache.Outcome, err error)
	// hasOutcome is false for GetManyByKey, which returns no Outcome. When it is true, wantOutcome is the placeholder
	// that the same method returns on its nil-value path.
	hasOutcome  bool
	wantOutcome smartcache.Outcome
}

// nilCallbackRows lists every method that takes a callback, once for each nil argument, and the order rows that
// prove the nil callback is checked before every other argument and cache-type error.
func nilCallbackRows() []nilCallbackRow {
	alias := smartcache.AliasRef{Field: "email", Value: "a@x.io"}
	return []nilCallbackRow{
		{
			name: "GetByKey loader", wantMsg: "smartcache: nil callback: loader passed to GetByKey",
			hasOutcome: true, wantOutcome: smartcache.Loaded,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				v, o, err := c.GetByKey(ctx, "k", nil)
				return v == nil, o, err
			},
		},
		{
			name: "GetByAlias loader", alias: true, wantMsg: "smartcache: nil callback: loader passed to GetByAlias",
			hasOutcome: true, wantOutcome: smartcache.Loaded,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				v, o, err := c.GetByAlias(ctx, alias, nil)
				return v == nil, o, err
			},
		},
		{
			name: "GetManyByKey loadMissing", wantMsg: "smartcache: nil callback: loadMissing passed to GetManyByKey",
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				m, err := c.GetManyByKey(ctx, []string{"a", "b"}, nil)
				return m == nil, 0, err
			},
		},
		{
			name: "PutByKey writer", wantMsg: "smartcache: nil callback: writer passed to PutByKey",
			hasOutcome: true, wantOutcome: smartcache.Written,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				v, o, err := c.PutByKey(ctx, "k", nil)
				return v == nil, o, err
			},
		},
		{
			name: "Put writer", wantMsg: "smartcache: nil callback: writer passed to Put",
			hasOutcome: true, wantOutcome: smartcache.Written,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				v, o, err := c.Put(ctx, nil)
				return v == nil, o, err
			},
		},
		{
			name: "PutAliased writer", alias: true, wantMsg: "smartcache: nil callback: writer passed to PutAliased",
			hasOutcome: true, wantOutcome: smartcache.Written,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				v, o, err := c.PutAliased(ctx, "app-1::u1", alias, nil)
				return v == nil, o, err
			},
		},
		{
			name: "DeleteByKey deleter", wantMsg: "smartcache: nil callback: deleter passed to DeleteByKey",
			hasOutcome: true, wantOutcome: smartcache.Deleted,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				o, err := c.DeleteByKey(ctx, "app-1::u1", nil)
				return true, o, err
			},
		},
		{
			name: "Delete deleter", wantMsg: "smartcache: nil callback: deleter passed to Delete",
			hasOutcome: true, wantOutcome: smartcache.Deleted,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				o, err := c.Delete(ctx, &aliasUser{ID: "app-1::u1"}, nil)
				return true, o, err
			},
		},
		{
			name: "DeleteManyByKey keysDeleter", wantMsg: "smartcache: nil callback: keysDeleter passed to DeleteManyByKey",
			hasOutcome: true, wantOutcome: smartcache.Deleted,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				o, err := c.DeleteManyByKey(ctx, nil)
				return true, o, err
			},
		},
		{
			name: "DeleteByAlias deleter", alias: true, wantMsg: "smartcache: nil callback: deleter passed to DeleteByAlias",
			hasOutcome: true, wantOutcome: smartcache.Deleted,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				o, err := c.DeleteByAlias(ctx, alias, nil)
				return true, o, err
			},
		},
		{
			name: "DeleteByKeyPrefix deleter", wantMsg: "smartcache: nil callback: deleter passed to DeleteByKeyPrefix",
			hasOutcome: true, wantOutcome: smartcache.Deleted,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				n, o, err := c.DeleteByKeyPrefix(ctx, "app-1::", nil)
				return n == 0, o, err
			},
		},
		// Order rows: the nil callback wins over ErrNotAliasGroup, ErrNilValue, ErrEmptyKeyPrefix and ErrNotUniqueKeyed.
		{
			name: "PutAliased on a plain cache checks the writer first", wantMsg: "smartcache: nil callback: writer passed to PutAliased",
			hasOutcome: true, wantOutcome: smartcache.Written,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				v, o, err := c.PutAliased(ctx, "app-1::u1", alias, nil)
				return v == nil, o, err
			},
		},
		{
			name: "GetByAlias on a plain cache checks the loader first", wantMsg: "smartcache: nil callback: loader passed to GetByAlias",
			hasOutcome: true, wantOutcome: smartcache.Loaded,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				v, o, err := c.GetByAlias(ctx, alias, nil)
				return v == nil, o, err
			},
		},
		{
			name: "DeleteByAlias on a plain cache checks the deleter first", wantMsg: "smartcache: nil callback: deleter passed to DeleteByAlias",
			hasOutcome: true, wantOutcome: smartcache.Deleted,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				o, err := c.DeleteByAlias(ctx, alias, nil)
				return true, o, err
			},
		},
		{
			name: "Delete with a nil value checks the deleter first", wantMsg: "smartcache: nil callback: deleter passed to Delete",
			hasOutcome: true, wantOutcome: smartcache.Deleted,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				o, err := c.Delete(ctx, nil, nil)
				return true, o, err
			},
		},
		{
			name: "DeleteByKeyPrefix with an empty prefix checks the deleter first", wantMsg: "smartcache: nil callback: deleter passed to DeleteByKeyPrefix",
			hasOutcome: true, wantOutcome: smartcache.Deleted,
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				n, o, err := c.DeleteByKeyPrefix(ctx, "", nil)
				return n == 0, o, err
			},
		},
		{
			name: "GetManyByKey with no keys checks loadMissing first", wantMsg: "smartcache: nil callback: loadMissing passed to GetManyByKey",
			call: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (bool, smartcache.Outcome, error) {
				m, err := c.GetManyByKey(ctx, nil, nil)
				return m == nil, 0, err
			},
		},
	}
}

// nilCallbackShardedRows returns a copy of every alias-group row that runs with AliasSharded, so the alias methods
// are also checked in the sharded slot mode. Each copy keeps the same wantMsg, call, and outcome as its original.
func nilCallbackShardedRows() []nilCallbackRow {
	var out []nilCallbackRow
	for _, row := range nilCallbackRows() {
		if !row.alias {
			continue
		}
		row.mode = smartcache.AliasSharded
		row.name += " (AliasSharded)"
		out = append(out, row)
	}
	return out
}

// runNilCallbackRow calls the row's method. A panic becomes a failure of this row only, so the other rows still run.
func runNilCallbackRow(t *testing.T, c *smartcache.Cache[aliasUser], row *nilCallbackRow) (bool, smartcache.Outcome, error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panicked: %v", r)
		}
	}()
	return row.call(context.Background(), c)
}

// checkNilCallbackRow runs one row on a fresh cache over a counting store and asserts the nil-callback contract.
func checkNilCallbackRow(t *testing.T, opts []smartcache.ManagerOption, row *nilCallbackRow) {
	t.Helper()
	touches := new(atomic.Int64)
	store := touchSpy{AliasCacheStore: delMemAliasStore(t), touches: touches}
	c := nilCallbackCache(t, store, row.alias, row.mode, opts)
	before := touches.Load()

	zero, outcome, err := runNilCallbackRow(t, c, row)

	if !errors.Is(err, smartcache.ErrNilCallback) {
		t.Errorf("error = %v, want an error matching ErrNilCallback", err)
	}
	if errors.Is(err, smartcache.ErrCacheFailed) {
		t.Errorf("error %q must not match ErrCacheFailed: a nil callback is an argument error", err)
	}
	if got := fmt.Sprint(err); got != row.wantMsg {
		t.Errorf("error text = %q, want %q", got, row.wantMsg)
	}
	if !zero {
		t.Error("returned value is not nil or zero, want nil")
	}
	if row.hasOutcome && outcome != row.wantOutcome {
		t.Errorf("outcome = %v, want %v", outcome, row.wantOutcome)
	}
	if n := touches.Load() - before; n != 0 {
		t.Errorf("the store was touched %d times, want 0: a nil callback is rejected before any cache work", n)
	}
}

// TestS11_NilCallback_ReturnsErrNilCallback verifies that every method with a callback argument rejects a nil callback
// before any work. The error wraps ErrNilCallback with the exact text, the value is nil, the outcome is the placeholder,
// and the store is never touched. Both manager modes must agree.
func TestS11_NilCallback_ReturnsErrNilCallback(t *testing.T) {
	rows := append(nilCallbackRows(), nilCallbackShardedRows()...)
	for _, mode := range managerModes() {
		for i := range rows {
			row := &rows[i]
			t.Run(mode.name+"/"+row.name, func(t *testing.T) {
				checkNilCallbackRow(t, mode.opts, row)
			})
		}
	}
}
