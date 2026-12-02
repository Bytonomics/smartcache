package smartcache_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// r20CacheName is the name of the cache that every R20 test registers.
const r20CacheName = "r20"

// r20Manager builds a manager over store with opts, failing the test on error.
func r20Manager(t *testing.T, store smartcache.CacheStore, opts ...smartcache.ManagerOption) *smartcache.Manager {
	t.Helper()
	mgr, err := smartcache.NewManager(store, opts...)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return mgr
}

// r20Plain registers the sample cache on mgr with a one-minute TTL. A nil codec means JSON.
func r20Plain(t *testing.T, mgr *smartcache.Manager, codec smartcache.Codec) *smartcache.Cache[sample] {
	t.Helper()
	c, err := smartcache.Register[sample](mgr, r20CacheName, &smartcache.EntityOptions{TTL: ptr(time.Minute), Codec: codec})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return c
}

// r20Alias registers the aliasUser alias-group cache on mgr with a one-minute TTL.
func r20Alias(t *testing.T, mgr *smartcache.Manager) *smartcache.Cache[aliasUser] {
	t.Helper()
	c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, r20CacheName, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
	if err != nil {
		t.Fatalf("RegisterAliasGroup: %v", err)
	}
	return c
}

// r20Loader is a loader that always finds a sample.
func r20Loader(context.Context) (*sample, error) { return &sample{N: 1}, nil }

// r20Writer is a writer that always succeeds with a sample.
func r20Writer(context.Context) (*sample, error) { return &sample{N: 1}, nil }

// r20Deleter is a deleter that always succeeds.
func r20Deleter(context.Context) error { return nil }

// r20UserWriter is a writer that always succeeds with an aliasUser.
func r20UserWriter(context.Context) (*aliasUser, error) {
	return &aliasUser{ID: "app-1::u1", Name: "Ada", Email: "a1@x.com"}, nil
}

// r20LoadMissing is a loadMissing function that finds every missing key.
func r20LoadMissing(_ context.Context, missing []string) (map[string]*sample, error) {
	out := make(map[string]*sample, len(missing))
	for _, k := range missing {
		out[k] = &sample{N: 1}
	}
	return out, nil
}

// TestR20_WithTolerateCacheFailures_NilHandlerIsRejected verifies that tolerating cache failures needs a handler.
// A nil handler is rejected, and an empty handler is allowed.
func TestR20_WithTolerateCacheFailures_NilHandlerIsRejected(t *testing.T) {
	tests := []struct {
		name    string
		handler smartcache.CacheFailureHandler
		want    *errContract
	}{
		{name: "nil handler is rejected", handler: nil, want: &errContract{is: []error{smartcache.ErrNilCacheFailureHandler}}},
		{name: "empty handler is allowed", handler: func(context.Context, smartcache.CacheFailure) {}, want: &errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			_, err := smartcache.NewManager(memstore.New(), smartcache.WithTolerateCacheFailures(tc.handler))
			checkErr(t, err, tc.want)
		})
	}
}

// TestR20_TolerateCacheFailures_ReportsEachFailureOnce verifies that the handler receives each tolerated Cache
// failure once, with the cache name, the operation and an error that matches ErrCacheFailed. When one call has
// several failed steps, the handler is still called once and names the first step.
func TestR20_TolerateCacheFailures_ReportsEachFailureOnce(t *testing.T) {
	cause := errors.New("forced cache failure")
	ctx := context.Background()
	tests := []struct {
		name      string
		store     smartcache.CacheStore
		run       func(t *testing.T, mgr *smartcache.Manager) error
		wantOp    smartcache.CacheOperation
		wantCause error
	}{
		{
			name:  "read failure after the loader succeeded",
			store: faultStore{CacheStore: memstore.New(), getErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).GetByKey(ctx, "k", r20Loader)
				return err
			},
			wantOp:    smartcache.OperationRead,
			wantCause: cause,
		},
		{
			name:  "decode failure after the loader succeeded",
			store: rawStore{CacheStore: memstore.New(), raw: []byte("not json")},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).GetByKey(ctx, "k", r20Loader)
				return err
			},
			wantOp: smartcache.OperationDecode,
		},
		{
			name:  "write failure after the writer succeeded",
			store: faultStore{CacheStore: memstore.New(), setErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).PutByKey(ctx, "k", r20Writer)
				return err
			},
			wantOp:    smartcache.OperationWrite,
			wantCause: cause,
		},
		{
			name:  "encode failure after the writer succeeded",
			store: memstore.New(),
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, failCodec{err: cause}).PutByKey(ctx, "k", r20Writer)
				return err
			},
			wantOp:    smartcache.OperationEncode,
			wantCause: cause,
		},
		{
			name:  "eviction failure after the deleter succeeded",
			store: faultStore{CacheStore: memstore.New(), delErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, err := r20Plain(t, mgr, nil).DeleteByKey(ctx, "k", r20Deleter)
				return err
			},
			wantOp:    smartcache.OperationEvict,
			wantCause: cause,
		},
		{
			name:  "prefix eviction failure",
			store: evictPrefixFailingStore{CacheStore: memstore.New(), err: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, err := r20Plain(t, mgr, nil).EvictByKeyPrefix(ctx, "app-1::")
				return err
			},
			wantOp:    smartcache.OperationEvict,
			wantCause: cause,
		},
		{
			name:  "underivable key in Put after the writer succeeded",
			store: memstore.New(),
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).Put(ctx, r20Writer)
				return err
			},
			wantOp:    smartcache.OperationKey,
			wantCause: smartcache.ErrNotUniqueKeyed,
		},
		{
			name:  "delete by prefix on a store without prefix support",
			store: evictPrefixNoPrefixStore{CacheStore: memstore.New()},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				deleter := func(context.Context) error { return nil }
				_, _, err := r20Plain(t, mgr, nil).DeleteByKeyPrefix(ctx, "app-1::", deleter)
				return err
			},
			wantOp:    smartcache.OperationEvict,
			wantCause: smartcache.ErrPrefixEvictNotSupported,
		},
		{
			name:  "alias write failure after the writer succeeded",
			store: faultAliasStore{AliasCacheStore: delMemAliasStore(t), putErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				email := smartcache.AliasRef{Field: "email", Value: "a1@x.com"}
				_, _, err := r20Alias(t, mgr).PutAliased(ctx, "app-1::u1", email, r20UserWriter)
				return err
			},
			wantOp:    smartcache.OperationWrite,
			wantCause: cause,
		},
		{
			name:  "alias eviction failure",
			store: faultAliasStore{AliasCacheStore: delMemAliasStore(t), evictErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				email := smartcache.AliasRef{Field: "email", Value: "a1@x.com"}
				return r20Alias(t, mgr).EvictByAlias(ctx, email)
			},
			wantOp:    smartcache.OperationEvict,
			wantCause: cause,
		},
		{
			name:  "read and write both fail in one call",
			store: faultStore{CacheStore: memstore.New(), getErr: cause, setErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).GetByKey(ctx, "k", r20Loader)
				return err
			},
			wantOp:    smartcache.OperationRead,
			wantCause: cause,
		},
		{
			name:  "two keys fail to read in one GetManyByKey",
			store: faultStore{CacheStore: memstore.New(), getErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, err := r20Plain(t, mgr, nil).GetManyByKey(ctx, []string{"a", "b"}, r20LoadMissing)
				return err
			},
			wantOp:    smartcache.OperationRead,
			wantCause: cause,
		},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			var got []smartcache.CacheFailure
			handler := func(_ context.Context, failure smartcache.CacheFailure) {
				got = append(got, failure)
			}
			mgr := r20Manager(t, tc.store, smartcache.WithTolerateCacheFailures(handler))
			checkErr(t, tc.run(t, mgr), &errContract{nilErr: true})
			if len(got) != 1 {
				t.Fatalf("handler calls = %d, want 1", len(got))
			}
			failure := got[0]
			if failure.CacheName != r20CacheName {
				t.Errorf("CacheName = %q, want %q", failure.CacheName, r20CacheName)
			}
			if failure.Operation != tc.wantOp {
				t.Errorf("Operation = %q, want %q", failure.Operation, tc.wantOp)
			}
			want := &errContract{is: []error{smartcache.ErrCacheFailed}}
			if tc.wantCause != nil {
				want.is = append(want.is, tc.wantCause)
			}
			checkErr(t, failure.Err, want)
		})
	}
}

// TestR20_Handler_NotCalledFor verifies that the handler never receives a Callback error, an argument error, an
// unsupported prefix eviction, or a call without a failure. Each of those keeps its own error.
func TestR20_Handler_NotCalledFor(t *testing.T) {
	cause := errors.New("forced cache failure")
	callbackErr := errors.New("forced source of truth failure")
	ctx := context.Background()
	tests := []struct {
		name  string
		store smartcache.CacheStore
		run   func(t *testing.T, mgr *smartcache.Manager) error
		want  *errContract
	}{
		{
			name:  "Callback error",
			store: memstore.New(),
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).PutByKey(ctx, "k", func(context.Context) (*sample, error) { return nil, callbackErr })
				return err
			},
			want: &errContract{same: callbackErr, not: []error{smartcache.ErrCacheFailed}},
		},
		{
			name:  "nil Callback",
			store: memstore.New(),
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).GetByKey(ctx, "k", nil)
				return err
			},
			want: &errContract{is: []error{smartcache.ErrNilCallback}, not: []error{smartcache.ErrCacheFailed}},
		},
		{
			name:  "empty alias",
			store: faultAliasStore{AliasCacheStore: delMemAliasStore(t), getErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				loader := func(context.Context) (*aliasUser, error) { return &aliasUser{ID: "app-1::u1"}, nil }
				_, _, err := r20Alias(t, mgr).GetByAlias(ctx, smartcache.AliasRef{Field: "", Value: "a1@x.com"}, loader)
				return err
			},
			want: &errContract{is: []error{smartcache.ErrEmptyAlias}, not: []error{smartcache.ErrCacheFailed}},
		},
		{
			name:  "prefix eviction not supported by the store",
			store: evictPrefixNoPrefixStore{CacheStore: memstore.New()},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, err := r20Plain(t, mgr, nil).EvictByKeyPrefix(ctx, "app-1::")
				return err
			},
			want: &errContract{is: []error{smartcache.ErrPrefixEvictNotSupported}, not: []error{smartcache.ErrCacheFailed}},
		},
		{
			name:  "nil value",
			store: memstore.New(),
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				return r20Plain(t, mgr, nil).SetByKey(ctx, "k", nil)
			},
			want: &errContract{is: []error{smartcache.ErrNilValue}, not: []error{smartcache.ErrCacheFailed}},
		},
		{
			name:  "no failure at all",
			store: memstore.New(),
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).GetByKey(ctx, "k", r20Loader)
				return err
			},
			want: &errContract{nilErr: true},
		},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			handler := func(context.Context, smartcache.CacheFailure) { calls++ }
			mgr := r20Manager(t, tc.store, smartcache.WithTolerateCacheFailures(handler))
			checkErr(t, tc.run(t, mgr), tc.want)
			if calls != 0 {
				t.Errorf("handler calls = %d, want 0", calls)
			}
		})
	}
}

// TestR20_NotTolerating_StillReturnsErrCacheFailed verifies that a Manager built without the option returns each
// Cache failure as an error that matches ErrCacheFailed and wraps the cause. Without the option no handler exists,
// so none is called.
func TestR20_NotTolerating_StillReturnsErrCacheFailed(t *testing.T) {
	cause := errors.New("forced cache failure")
	ctx := context.Background()
	tests := []struct {
		name  string
		store smartcache.CacheStore
		run   func(t *testing.T, mgr *smartcache.Manager) error
	}{
		{
			name:  "read failure",
			store: faultStore{CacheStore: memstore.New(), getErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).GetByKey(ctx, "k", r20Loader)
				return err
			},
		},
		{
			name:  "write failure",
			store: faultStore{CacheStore: memstore.New(), setErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				_, _, err := r20Plain(t, mgr, nil).PutByKey(ctx, "k", r20Writer)
				return err
			},
		},
		{
			name:  "eviction failure",
			store: faultStore{CacheStore: memstore.New(), delErr: cause},
			run: func(t *testing.T, mgr *smartcache.Manager) error {
				return r20Plain(t, mgr, nil).EvictByKey(ctx, "k")
			},
		},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			mgr := r20Manager(t, tc.store)
			checkErr(t, tc.run(t, mgr), &errContract{is: []error{smartcache.ErrCacheFailed, cause}})
		})
	}
}
