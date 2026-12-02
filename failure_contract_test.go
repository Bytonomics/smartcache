package smartcache_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// faultStore fails the plain store operations whose error field is set. It embeds CacheStore, so it is not a
// batch store, and GetManyByKey reads it key by key.
type faultStore struct {
	smartcache.CacheStore
	getErr error
	setErr error
	delErr error
}

// Get fails with getErr when it is set.
func (s faultStore) Get(ctx context.Context, key string) ([]byte, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return s.CacheStore.Get(ctx, key)
}

// Set fails with setErr when it is set.
func (s faultStore) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	if s.setErr != nil {
		return s.setErr
	}
	return s.CacheStore.Set(ctx, key, val, ttl)
}

// Delete fails with delErr when it is set.
func (s faultStore) Delete(ctx context.Context, key string) error {
	if s.delErr != nil {
		return s.delErr
	}
	return s.CacheStore.Delete(ctx, key)
}

// rawStore returns raw for every Get. It simulates a cached entry that cannot be decoded.
type rawStore struct {
	smartcache.CacheStore
	raw []byte
}

// Get returns the configured raw bytes for every key.
func (s rawStore) Get(context.Context, string) ([]byte, error) {
	return s.raw, nil
}

// faultMGetStore fails the batch read (GetMany's MGET) with mgetErr.
type faultMGetStore struct {
	smartcache.BatchCacheStore
	mgetErr error
}

// GetMany fails with mgetErr.
func (s faultMGetStore) GetMany(context.Context, []string) (map[string][]byte, error) {
	return nil, s.mgetErr
}

// failCodec fails every Marshal with err, so every populate fails to encode. Unmarshal is plain JSON.
type failCodec struct{ err error }

// Marshal always fails with the configured error.
func (c failCodec) Marshal(any) ([]byte, error) { return nil, c.err }

// Unmarshal decodes JSON.
func (c failCodec) Unmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// faultAliasStore is an AliasCacheStore whose alias ops fail with the configured errors.
type faultAliasStore struct {
	smartcache.AliasCacheStore
	getErr   error
	putErr   error
	evictErr error
}

// AliasGroup wraps the inner ops so their failures follow this store's error fields.
func (s faultAliasStore) AliasGroup(namespace string, mode smartcache.AliasMode) smartcache.AliasOps {
	return faultAliasOps{AliasOps: s.AliasCacheStore.AliasGroup(namespace, mode), getErr: s.getErr, putErr: s.putErr, evictErr: s.evictErr}
}

// faultAliasOps fails the alias read, write, and evict operations with the configured errors.
type faultAliasOps struct {
	smartcache.AliasOps
	getErr   error
	putErr   error
	evictErr error
}

// GetValue fails with getErr when it is set.
func (o faultAliasOps) GetValue(ctx context.Context, primary string) ([]byte, error) {
	if o.getErr != nil {
		return nil, o.getErr
	}
	return o.AliasOps.GetValue(ctx, primary)
}

// GetByAlias fails with getErr when it is set.
func (o faultAliasOps) GetByAlias(ctx context.Context, ref smartcache.AliasRef) ([]byte, error) {
	if o.getErr != nil {
		return nil, o.getErr
	}
	return o.AliasOps.GetByAlias(ctx, ref)
}

// SetValue fails with putErr when it is set.
func (o faultAliasOps) SetValue(ctx context.Context, primary string, val []byte, ttl time.Duration) error {
	if o.putErr != nil {
		return o.putErr
	}
	return o.AliasOps.SetValue(ctx, primary, val, ttl)
}

// SetByAlias fails with putErr when it is set.
func (o faultAliasOps) SetByAlias(ctx context.Context, primary string, ref smartcache.AliasRef, val []byte, ttl time.Duration) error {
	if o.putErr != nil {
		return o.putErr
	}
	return o.AliasOps.SetByAlias(ctx, primary, ref, val, ttl)
}

// EvictByAlias fails with evictErr when it is set.
func (o faultAliasOps) EvictByAlias(ctx context.Context, ref smartcache.AliasRef) error {
	if o.evictErr != nil {
		return o.evictErr
	}
	return o.AliasOps.EvictByAlias(ctx, ref)
}

// errContract is what a call must return. nilErr requires no error. Otherwise each target in is must match
// with errors.Is, no target in not may match, and text, when set, must appear in the message.
type errContract struct {
	nilErr bool
	// same is the exact error the callback returned: the very same value, not an error that wraps it and not a copy.
	same error
	is   []error
	not  []error
	text string
}

// checkErr asserts err against want.
func checkErr(t *testing.T, err error, want *errContract) {
	t.Helper()
	if want.nilErr {
		if err != nil {
			t.Errorf("error = %v, want nil", err)
		}
		return
	}
	if err == nil {
		t.Errorf("error = nil, want an error matching %v", want.is)
		return
	}
	if want.same != nil {
		// Identity, not just a matching chain: an error that wraps the callback's error and keeps its text must fail.
		if !sameError(err, want.same) {
			t.Errorf("error %q is not the callback's error %q", err, want.same)
		}
		if errors.Is(err, smartcache.ErrCacheFailed) {
			t.Errorf("error %q must not match ErrCacheFailed: the source of truth answer is returned alone", err)
		}
		return
	}
	for _, target := range want.is {
		if !errors.Is(err, target) {
			t.Errorf("error %q does not match %v", err, target)
		}
	}
	for _, target := range want.not {
		if errors.Is(err, target) {
			t.Errorf("error %q must not match %v", err, target)
		}
	}
	if want.text != "" && !strings.Contains(err.Error(), want.text) {
		t.Errorf("error %q does not contain %q", err, want.text)
	}
}

// fcPlain registers a plain sample cache over store. A nil codec means JSON.
func fcPlain(t *testing.T, store smartcache.CacheStore, codec smartcache.Codec, negTTL bool) *smartcache.Cache[sample] {
	t.Helper()
	mgr, err := smartcache.NewManager(store)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	eo := &smartcache.EntityOptions{TTL: ptr(time.Minute), Codec: codec}
	if negTTL {
		eo.NegativeTTL = ptr(time.Minute)
	}
	c, err := smartcache.Register[sample](mgr, "fc", eo)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return c
}

// fcPlainUser registers a plain aliasUser cache over store, without alias groups.
func fcPlainUser(t *testing.T, store smartcache.CacheStore, codec smartcache.Codec) *smartcache.Cache[aliasUser] {
	t.Helper()
	mgr, err := smartcache.NewManager(store)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[aliasUser](mgr, "fc-user", &smartcache.EntityOptions{TTL: ptr(time.Minute), Codec: codec})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return c
}

// fcAlias registers an alias-group aliasUser cache over store.
func fcAlias(t *testing.T, store smartcache.AliasCacheStore, codec smartcache.Codec, mode smartcache.AliasMode) *smartcache.Cache[aliasUser] {
	t.Helper()
	mgr, err := smartcache.NewManager(store)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, "fc-alias", &smartcache.EntityOptions{
		TTL:       ptr(time.Minute),
		AliasMode: ptr(mode),
		Codec:     codec,
	})
	if err != nil {
		t.Fatalf("RegisterAliasGroup: %v", err)
	}
	return c
}

// TestS7_GetByKey_CacheFailureContract verifies that a cache-layer failure never stops the loader, is returned
// with ErrCacheFailed and the real cause, and that a loader error is returned unchanged.
func TestS7_GetByKey_CacheFailureContract(t *testing.T) {
	cause := errors.New("forced cache failure")
	cbErr := errors.New("forced loader failure")
	wrappedNotFound := fmt.Errorf("repo: %w", smartcache.ErrNotFound)
	wrappedCbErr := fmt.Errorf("repo: %w", cbErr)
	tests := []struct {
		name        string
		store       smartcache.CacheStore
		codec       smartcache.Codec
		negTTL      bool
		cb          error
		missing     bool
		wantOutcome smartcache.Outcome
		wantValue   bool
		wantRuns    int
		wantErr     errContract
	}{
		{name: "read failure still runs the loader", store: faultStore{CacheStore: memstore.New(), getErr: cause},
			wantOutcome: smartcache.Loaded, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "undecodable entry still runs the loader", store: rawStore{CacheStore: memstore.New(), raw: []byte("not json")},
			wantOutcome: smartcache.Loaded, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed}, text: ": decode: "}},
		{name: "write failure reports LoadedNotCached", store: faultStore{CacheStore: memstore.New(), setErr: cause},
			wantOutcome: smartcache.LoadedNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "encode failure reports LoadedNotCached", store: memstore.New(), codec: failCodec{err: cause},
			wantOutcome: smartcache.LoadedNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "loader error is returned unchanged", store: memstore.New(), cb: cbErr,
			wantOutcome: smartcache.Loaded, wantRuns: 1,
			wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "loader error wins over a failed read", store: faultStore{CacheStore: memstore.New(), getErr: cause}, cb: cbErr,
			wantOutcome: smartcache.Loaded, wantRuns: 1,
			wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "not found: the source of truth answer wins over a failed negative write", store: faultStore{CacheStore: memstore.New(), setErr: cause}, negTTL: true, missing: true,
			wantOutcome: smartcache.Loaded, wantRuns: 1,
			wantErr: errContract{same: smartcache.ErrNotFound, not: []error{smartcache.ErrCacheFailed}}},
		{name: "wrapped not found is returned unchanged with a failed negative write", store: faultStore{CacheStore: memstore.New(), setErr: cause}, negTTL: true, cb: wrappedNotFound,
			wantOutcome: smartcache.Loaded, wantRuns: 1,
			wantErr: errContract{same: wrappedNotFound, not: []error{smartcache.ErrCacheFailed}}},
		{name: "wrapped Callback error is returned unchanged with a failed read", store: faultStore{CacheStore: memstore.New(), getErr: cause}, cb: wrappedCbErr,
			wantOutcome: smartcache.Loaded, wantRuns: 1,
			wantErr: errContract{same: wrappedCbErr, not: []error{smartcache.ErrCacheFailed}}},
		{name: "success", store: memstore.New(), wantOutcome: smartcache.Loaded, wantValue: true, wantRuns: 1,
			wantErr: errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			c := fcPlain(t, tc.store, tc.codec, tc.negTTL)
			runs := 0
			loader := func(context.Context) (*sample, error) {
				runs++
				switch {
				case tc.cb != nil:
					return nil, tc.cb
				case tc.missing:
					return nil, smartcache.ErrNotFound
				}
				return &sample{N: 1}, nil
			}
			v, outcome, err := c.GetByKey(context.Background(), "k", loader)
			if outcome != tc.wantOutcome {
				t.Errorf("outcome = %v, want %v", outcome, tc.wantOutcome)
			}
			if (v != nil) != tc.wantValue {
				t.Errorf("value present = %v, want %v", v != nil, tc.wantValue)
			}
			if runs != tc.wantRuns {
				t.Errorf("loader runs = %d, want %d", runs, tc.wantRuns)
			}
			checkErr(t, err, &tc.wantErr)
		})
	}
}

// TestGetByAlias_CacheFailureContract verifies the same contract for alias-group reads.
func TestGetByAlias_CacheFailureContract(t *testing.T) {
	cause := errors.New("forced alias cache failure")
	cbErr := errors.New("forced loader failure")
	email := smartcache.AliasRef{Field: "email", Value: "a1@x.com"}
	tests := []struct {
		name        string
		store       smartcache.AliasCacheStore
		codec       smartcache.Codec
		cb          error
		wantOutcome smartcache.Outcome
		wantValue   bool
		wantRuns    int
		wantErr     errContract
	}{
		{name: "read failure still runs the loader", store: faultAliasStore{AliasCacheStore: delMemAliasStore(t), getErr: cause},
			wantOutcome: smartcache.Loaded, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "write failure reports LoadedNotCached", store: faultAliasStore{AliasCacheStore: delMemAliasStore(t), putErr: cause},
			wantOutcome: smartcache.LoadedNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "encode failure reports LoadedNotCached", store: delMemAliasStore(t), codec: failCodec{err: cause},
			wantOutcome: smartcache.LoadedNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "loader error is returned unchanged", store: delMemAliasStore(t), cb: cbErr,
			wantOutcome: smartcache.Loaded, wantRuns: 1,
			wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "success", store: delMemAliasStore(t), wantOutcome: smartcache.Loaded, wantValue: true, wantRuns: 1,
			wantErr: errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			c := fcAlias(t, tc.store, tc.codec, smartcache.AliasColocated)
			runs := 0
			loader := func(context.Context) (*aliasUser, error) {
				runs++
				if tc.cb != nil {
					return nil, tc.cb
				}
				return &aliasUser{ID: "app-1::u1", Name: "Ada", Email: "a1@x.com"}, nil
			}
			v, outcome, err := c.GetByAlias(context.Background(), email, loader)
			if outcome != tc.wantOutcome {
				t.Errorf("outcome = %v, want %v", outcome, tc.wantOutcome)
			}
			if (v != nil) != tc.wantValue {
				t.Errorf("value present = %v, want %v", v != nil, tc.wantValue)
			}
			if runs != tc.wantRuns {
				t.Errorf("loader runs = %d, want %d", runs, tc.wantRuns)
			}
			checkErr(t, err, &tc.wantErr)
		})
	}
}

// TestGetManyByKey_CacheFailureContract verifies that a failed read, decode, or populate still returns the
// loaded map together with the joined cache failure, and that a loadMissing error returns no map.
func TestGetManyByKey_CacheFailureContract(t *testing.T) {
	cause := errors.New("forced cache failure")
	cbErr := errors.New("forced loader failure")
	keys := []string{"app-1::a", "app-1::b"}
	tests := []struct {
		name    string
		store   smartcache.CacheStore
		codec   smartcache.Codec
		cb      error
		keys    []string
		wantLen int
		wantNil bool
		wantRun int
		wantErr errContract
	}{
		{name: "batch read failure treats every key as a miss",
			store: faultMGetStore{BatchCacheStore: fcBatch(t), mgetErr: cause}, keys: keys,
			wantLen: 2, wantRun: 1, wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "per-key read failure treats the key as a miss",
			store: faultStore{CacheStore: memstore.New(), getErr: cause}, keys: keys[:1],
			wantLen: 1, wantRun: 1, wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "populate write failure keeps the loaded value",
			store: faultStore{CacheStore: memstore.New(), setErr: cause}, keys: keys[:1],
			wantLen: 1, wantRun: 1, wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "populate encode failure keeps the loaded value",
			store: memstore.New(), codec: failCodec{err: cause}, keys: keys[:1],
			wantLen: 1, wantRun: 1, wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "loadMissing error returns no map", store: memstore.New(), cb: cbErr, keys: keys,
			wantNil: true, wantRun: 1, wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "success", store: memstore.New(), keys: keys, wantLen: 2, wantRun: 1, wantErr: errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			c := fcPlain(t, tc.store, tc.codec, false)
			runs := 0
			got, err := c.GetManyByKey(context.Background(), tc.keys, func(_ context.Context, missing []string) (map[string]*sample, error) {
				runs++
				if tc.cb != nil {
					return nil, tc.cb
				}
				out := make(map[string]*sample, len(missing))
				for _, k := range missing {
					out[k] = &sample{N: 1}
				}
				return out, nil
			})
			if len(got) != tc.wantLen {
				t.Errorf("map length = %d, want %d", len(got), tc.wantLen)
			}
			if (got == nil) != tc.wantNil {
				t.Errorf("map nil = %v, want %v", got == nil, tc.wantNil)
			}
			if runs != tc.wantRun {
				t.Errorf("loadMissing runs = %d, want %d", runs, tc.wantRun)
			}
			checkErr(t, err, &tc.wantErr)
		})
	}
}

// fcBatch returns a fresh in-memory store that also implements BatchCacheStore.
func fcBatch(t *testing.T) smartcache.BatchCacheStore {
	t.Helper()
	bs, ok := memstore.New().(smartcache.BatchCacheStore)
	if !ok {
		t.Fatal("memstore must implement smartcache.BatchCacheStore")
	}
	return bs
}

// TestS7_PutByKey_CacheFailureContract verifies that the writer always runs, and that a cache failure returns the
// written value with WrittenNotCached and ErrCacheFailed, while a writer error is returned unchanged.
func TestS7_PutByKey_CacheFailureContract(t *testing.T) {
	cause := errors.New("forced cache failure")
	cbErr := errors.New("forced writer failure")
	tests := []struct {
		name        string
		store       smartcache.CacheStore
		codec       smartcache.Codec
		cb          error
		wantOutcome smartcache.Outcome
		wantValue   bool
		wantRuns    int
		wantErr     errContract
	}{
		{name: "write failure reports WrittenNotCached", store: faultStore{CacheStore: memstore.New(), setErr: cause},
			wantOutcome: smartcache.WrittenNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "encode failure reports WrittenNotCached", store: memstore.New(), codec: failCodec{err: cause},
			wantOutcome: smartcache.WrittenNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "writer error is returned unchanged", store: memstore.New(), cb: cbErr,
			wantOutcome: smartcache.Written, wantRuns: 1,
			wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "success", store: memstore.New(), wantOutcome: smartcache.Written, wantValue: true, wantRuns: 1,
			wantErr: errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			c := fcPlain(t, tc.store, tc.codec, false)
			runs := 0
			v, outcome, err := c.PutByKey(context.Background(), "k", func(context.Context) (*sample, error) {
				runs++
				if tc.cb != nil {
					return nil, tc.cb
				}
				return &sample{N: 1}, nil
			})
			if outcome != tc.wantOutcome {
				t.Errorf("outcome = %v, want %v", outcome, tc.wantOutcome)
			}
			if (v != nil) != tc.wantValue {
				t.Errorf("value present = %v, want %v", v != nil, tc.wantValue)
			}
			if runs != tc.wantRuns {
				t.Errorf("writer runs = %d, want %d", runs, tc.wantRuns)
			}
			checkErr(t, err, &tc.wantErr)
		})
	}
}

// TestPut_CacheFailureContract verifies the value-derived Put, including a value whose key cannot be derived:
// the writer has committed, so the value is returned with WrittenNotCached and both errors match.
func TestPut_CacheFailureContract(t *testing.T) {
	cause := errors.New("forced cache failure")
	cbErr := errors.New("forced writer failure")
	tests := []struct {
		name        string
		store       smartcache.CacheStore
		codec       smartcache.Codec
		id          string
		cb          error
		wantOutcome smartcache.Outcome
		wantValue   bool
		wantRuns    int
		wantErr     errContract
	}{
		{name: "write failure reports WrittenNotCached", store: faultStore{CacheStore: memstore.New(), setErr: cause}, id: "app-1::u1",
			wantOutcome: smartcache.WrittenNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "encode failure reports WrittenNotCached", store: memstore.New(), codec: failCodec{err: cause}, id: "app-1::u1",
			wantOutcome: smartcache.WrittenNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "underivable key reports WrittenNotCached", store: memstore.New(), id: "",
			wantOutcome: smartcache.WrittenNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, smartcache.ErrNotUniqueKeyed}}},
		{name: "writer error is returned unchanged", store: memstore.New(), id: "app-1::u1", cb: cbErr,
			wantOutcome: smartcache.Written, wantRuns: 1,
			wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "success", store: memstore.New(), id: "app-1::u1", wantOutcome: smartcache.Written, wantValue: true, wantRuns: 1,
			wantErr: errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			c := fcPlainUser(t, tc.store, tc.codec)
			runs := 0
			v, outcome, err := c.Put(context.Background(), func(context.Context) (*aliasUser, error) {
				runs++
				if tc.cb != nil {
					return nil, tc.cb
				}
				return &aliasUser{ID: tc.id, Name: "Ada"}, nil
			})
			if outcome != tc.wantOutcome {
				t.Errorf("outcome = %v, want %v", outcome, tc.wantOutcome)
			}
			if (v != nil) != tc.wantValue {
				t.Errorf("value present = %v, want %v", v != nil, tc.wantValue)
			}
			if runs != tc.wantRuns {
				t.Errorf("writer runs = %d, want %d", runs, tc.wantRuns)
			}
			checkErr(t, err, &tc.wantErr)
		})
	}
}

// TestPutAliased_CacheFailureContract verifies the alias-group source-of-truth-first write contract.
func TestPutAliased_CacheFailureContract(t *testing.T) {
	cause := errors.New("forced alias cache failure")
	cbErr := errors.New("forced writer failure")
	email := smartcache.AliasRef{Field: "email", Value: "a1@x.com"}
	tests := []struct {
		name        string
		store       smartcache.AliasCacheStore
		codec       smartcache.Codec
		cb          error
		wantOutcome smartcache.Outcome
		wantValue   bool
		wantRuns    int
		wantErr     errContract
	}{
		{name: "write failure reports WrittenNotCached", store: faultAliasStore{AliasCacheStore: delMemAliasStore(t), putErr: cause},
			wantOutcome: smartcache.WrittenNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "encode failure reports WrittenNotCached", store: delMemAliasStore(t), codec: failCodec{err: cause},
			wantOutcome: smartcache.WrittenNotCached, wantValue: true, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "writer error is returned unchanged", store: delMemAliasStore(t), cb: cbErr,
			wantOutcome: smartcache.Written, wantRuns: 1,
			wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "success", store: delMemAliasStore(t), wantOutcome: smartcache.Written, wantValue: true, wantRuns: 1,
			wantErr: errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			c := fcAlias(t, tc.store, tc.codec, smartcache.AliasColocated)
			runs := 0
			v, outcome, err := c.PutAliased(context.Background(), "app-1::u1", email, func(context.Context) (*aliasUser, error) {
				runs++
				if tc.cb != nil {
					return nil, tc.cb
				}
				return &aliasUser{ID: "app-1::u1", Name: "Ada", Email: "a1@x.com"}, nil
			})
			if outcome != tc.wantOutcome {
				t.Errorf("outcome = %v, want %v", outcome, tc.wantOutcome)
			}
			if (v != nil) != tc.wantValue {
				t.Errorf("value present = %v, want %v", v != nil, tc.wantValue)
			}
			if runs != tc.wantRuns {
				t.Errorf("writer runs = %d, want %d", runs, tc.wantRuns)
			}
			checkErr(t, err, &tc.wantErr)
		})
	}
}

// TestSet_CacheFailureContract verifies the callback-free writes. A cache failure returns ErrCacheFailed with
// the cause, and a nil value returns ErrNilValue without ErrCacheFailed.
func TestSet_CacheFailureContract(t *testing.T) {
	cause := errors.New("forced cache failure")
	email := smartcache.AliasRef{Field: "email", Value: "a1@x.com"}
	user := &aliasUser{ID: "app-1::u1", Name: "Ada", Email: "a1@x.com"}
	tests := []struct {
		name       string
		store      smartcache.CacheStore
		aliasStore smartcache.AliasCacheStore
		codec      smartcache.Codec
		run        func(ctx context.Context, c *smartcache.Cache[aliasUser]) error
		wantErr    errContract
	}{
		{name: "SetByKey write failure", store: faultStore{CacheStore: memstore.New(), setErr: cause},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
				return c.SetByKey(ctx, "app-1::u1", user)
			},
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "SetByKey encode failure", store: memstore.New(), codec: failCodec{err: cause},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
				return c.SetByKey(ctx, "app-1::u1", user)
			},
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "Set write failure", store: faultStore{CacheStore: memstore.New(), setErr: cause},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
				return c.Set(ctx, user)
			},
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "Set nil value is ErrNilValue", store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
				return c.Set(ctx, nil)
			},
			wantErr: errContract{is: []error{smartcache.ErrNilValue}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "SetAliased write failure", aliasStore: faultAliasStore{AliasCacheStore: delMemAliasStore(t), putErr: cause},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
				return c.SetAliased(ctx, "app-1::u1", email, user)
			},
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "SetAliased encode failure", aliasStore: delMemAliasStore(t), codec: failCodec{err: cause},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
				return c.SetAliased(ctx, "app-1::u1", email, user)
			},
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "SetAliased nil value is ErrNilValue", aliasStore: delMemAliasStore(t),
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
				return c.SetAliased(ctx, "app-1::u1", email, nil)
			},
			wantErr: errContract{is: []error{smartcache.ErrNilValue}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "SetByKey success", store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) error {
				return c.SetByKey(ctx, "app-1::u1", user)
			},
			wantErr: errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			var c *smartcache.Cache[aliasUser]
			if tc.aliasStore != nil {
				c = fcAlias(t, tc.aliasStore, tc.codec, smartcache.AliasColocated)
			} else {
				c = fcPlainUser(t, tc.store, tc.codec)
			}
			checkErr(t, tc.run(context.Background(), c), &tc.wantErr)
		})
	}
}

// TestEvict_CacheFailureContract verifies that eviction failures return ErrCacheFailed with the cause, and that
// contract errors (nil value, not an alias group, empty prefix, unsupported prefix) stay bare.
func TestEvict_CacheFailureContract(t *testing.T) {
	cause := errors.New("forced cache failure")
	errPrefix := errors.New("forced prefix failure")
	email := smartcache.AliasRef{Field: "email", Value: "a1@x.com"}
	user := &aliasUser{ID: "app-1::u1", Name: "Ada"}
	tests := []struct {
		name       string
		store      smartcache.CacheStore
		aliasStore smartcache.AliasCacheStore
		run        func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error)
		wantN      int64
		wantErr    errContract
	}{
		{name: "EvictByKey delete failure", store: faultStore{CacheStore: memstore.New(), delErr: cause},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return 0, c.EvictByKey(ctx, "app-1::u1")
			},
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "EvictManyByKey delete failure", store: faultStore{CacheStore: memstore.New(), delErr: cause},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return 0, c.EvictManyByKey(ctx, "app-1::u1", "app-1::u2")
			},
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "Evict delete failure", store: faultStore{CacheStore: memstore.New(), delErr: cause},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return 0, c.Evict(ctx, user)
			},
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "Evict nil value is ErrNilValue", store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return 0, c.Evict(ctx, nil)
			},
			wantErr: errContract{is: []error{smartcache.ErrNilValue}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "EvictByAlias delete failure", aliasStore: faultAliasStore{AliasCacheStore: delMemAliasStore(t), evictErr: cause},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return 0, c.EvictByAlias(ctx, email)
			},
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "EvictByAlias on a plain cache is ErrNotAliasGroup", store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return 0, c.EvictByAlias(ctx, email)
			},
			wantErr: errContract{is: []error{smartcache.ErrNotAliasGroup}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "EvictByKeyPrefix store failure keeps the count", store: evictPrefixFailingStore{CacheStore: memstore.New(), err: errPrefix},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return c.EvictByKeyPrefix(ctx, "app-1::")
			},
			wantN:   3,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, errPrefix}}},
		{name: "EvictByKeyPrefix without prefix support stays bare", store: evictPrefixNoPrefixStore{CacheStore: memstore.New()},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return c.EvictByKeyPrefix(ctx, "app-1::")
			},
			wantErr: errContract{is: []error{smartcache.ErrPrefixEvictNotSupported}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "EvictByKeyPrefix empty prefix stays bare", store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return c.EvictByKeyPrefix(ctx, "")
			},
			wantErr: errContract{is: []error{smartcache.ErrEmptyKeyPrefix}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "success", store: memstore.New(),
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser]) (int64, error) {
				return 0, c.EvictByKey(ctx, "app-1::u1")
			},
			wantErr: errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			var c *smartcache.Cache[aliasUser]
			if tc.aliasStore != nil {
				c = fcAlias(t, tc.aliasStore, nil, smartcache.AliasColocated)
			} else {
				c = fcPlainUser(t, tc.store, nil)
			}
			n, err := tc.run(context.Background(), c)
			if n != tc.wantN {
				t.Errorf("count = %d, want %d", n, tc.wantN)
			}
			checkErr(t, err, &tc.wantErr)
		})
	}
}

// cbSpec describes the callback of a delete call: the counter it increments, the error it returns, and whether
// the callback is nil.
type cbSpec struct {
	runs  *int
	err   error
	nilCb bool
}

// deleter returns the Deleter for the spec, or nil when the spec is a nil callback.
func (cb cbSpec) deleter() smartcache.Deleter {
	if cb.nilCb {
		return nil
	}
	return delCountingDeleter(cb.runs, cb.err)
}

// keysDeleter returns the KeysDeleter for the spec, or nil when the spec is a nil callback.
func (cb cbSpec) keysDeleter() smartcache.KeysDeleter {
	if cb.nilCb {
		return nil
	}
	return delKeysDeleter(cb.runs, []string{"app-1::u1"}, cb.err)
}

// TestS7_Delete_CacheFailureContract verifies the delete family. The deleter always runs after argument checks, a
// deleter error is returned unchanged with the cache untouched, and an eviction failure returns
// DeletedNotEvicted with ErrCacheFailed and the cause.
func TestS7_Delete_CacheFailureContract(t *testing.T) {
	cause := errors.New("forced cache failure")
	cbErr := errors.New("forced deleter failure")
	errPrefix := errors.New("forced prefix failure")
	type runFn func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error)
	tests := []struct {
		name       string
		store      smartcache.CacheStore
		aliasStore smartcache.AliasCacheStore
		seed       []string
		kept       []string
		cb         cbSpec
		run        runFn
		wantN      int64
		wantOut    smartcache.Outcome
		wantRuns   int
		wantErr    errContract
	}{
		{name: "DeleteByKey eviction failure", store: faultStore{CacheStore: memstore.New(), delErr: cause}, cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteByKey(ctx, "app-1::u1", cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.DeletedNotEvicted, wantRuns: 1, wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "DeleteByKey deleter error keeps the entry", store: memstore.New(), seed: []string{"app-1::u1"}, kept: []string{"app-1::u1"},
			cb: cbSpec{err: cbErr},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteByKey(ctx, "app-1::u1", cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantRuns: 1, wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "DeleteByKey success", store: memstore.New(), cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteByKey(ctx, "app-1::u1", cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantRuns: 1, wantErr: errContract{nilErr: true}},
		{name: "DeleteByKey nil deleter is ErrNilCallback", store: memstore.New(), cb: cbSpec{nilCb: true},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteByKey(ctx, "app-1::u1", cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantErr: errContract{is: []error{smartcache.ErrNilCallback}, text: "smartcache: nil callback: deleter passed to DeleteByKey", not: []error{smartcache.ErrCacheFailed}}},
		{name: "Delete eviction failure", store: faultStore{CacheStore: memstore.New(), delErr: cause}, cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.Delete(ctx, &aliasUser{ID: "app-1::u1"}, cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.DeletedNotEvicted, wantRuns: 1, wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "Delete deleter error", store: memstore.New(), cb: cbSpec{err: cbErr},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.Delete(ctx, &aliasUser{ID: "app-1::u1"}, cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantRuns: 1, wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "Delete nil value is ErrNilValue and runs no deleter", store: memstore.New(), cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.Delete(ctx, nil, cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantErr: errContract{is: []error{smartcache.ErrNilValue}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "Delete underivable key is ErrNotUniqueKeyed and runs no deleter", store: memstore.New(), cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.Delete(ctx, &aliasUser{ID: ""}, cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantErr: errContract{is: []error{smartcache.ErrNotUniqueKeyed}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "DeleteManyByKey eviction failure", store: faultStore{CacheStore: memstore.New(), delErr: cause}, cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteManyByKey(ctx, cb.keysDeleter())
				return 0, o, err
			},
			wantOut: smartcache.DeletedNotEvicted, wantRuns: 1, wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "DeleteManyByKey deleter error", store: memstore.New(), cb: cbSpec{err: cbErr},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteManyByKey(ctx, cb.keysDeleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantRuns: 1, wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "DeleteManyByKey nil keys deleter is ErrNilCallback", store: memstore.New(), cb: cbSpec{nilCb: true},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteManyByKey(ctx, cb.keysDeleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantErr: errContract{is: []error{smartcache.ErrNilCallback}, text: "smartcache: nil callback: keysDeleter passed to DeleteManyByKey", not: []error{smartcache.ErrCacheFailed}}},
		{name: "DeleteByAlias eviction failure", aliasStore: faultAliasStore{AliasCacheStore: delMemAliasStore(t), evictErr: cause}, cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteByAlias(ctx, delEmail("a1@x.com"), cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.DeletedNotEvicted, wantRuns: 1, wantErr: errContract{is: []error{smartcache.ErrCacheFailed, cause}}},
		{name: "DeleteByAlias deleter error", aliasStore: delMemAliasStore(t), cb: cbSpec{err: cbErr},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteByAlias(ctx, delEmail("a1@x.com"), cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantRuns: 1, wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "DeleteByAlias on a plain cache is ErrNotAliasGroup", store: memstore.New(), cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				o, err := c.DeleteByAlias(ctx, delEmail("a1@x.com"), cb.deleter())
				return 0, o, err
			},
			wantOut: smartcache.Deleted, wantErr: errContract{is: []error{smartcache.ErrNotAliasGroup}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "DeleteByKeyPrefix eviction failure keeps the count", store: evictPrefixFailingStore{CacheStore: memstore.New(), err: errPrefix}, cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				return c.DeleteByKeyPrefix(ctx, "app-1::", cb.deleter())
			},
			wantN: 3, wantOut: smartcache.DeletedNotEvicted, wantRuns: 1, wantErr: errContract{is: []error{smartcache.ErrCacheFailed, errPrefix}}},
		{name: "DeleteByKeyPrefix without prefix support still runs the deleter", store: evictPrefixNoPrefixStore{CacheStore: memstore.New()}, cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				return c.DeleteByKeyPrefix(ctx, "app-1::", cb.deleter())
			},
			wantOut: smartcache.DeletedNotEvicted, wantRuns: 1,
			wantErr: errContract{is: []error{smartcache.ErrCacheFailed, smartcache.ErrPrefixEvictNotSupported}}},
		{name: "DeleteByKeyPrefix deleter error keeps the entries", store: memstore.New(), seed: []string{"app-1::u1"}, kept: []string{"app-1::u1"},
			cb: cbSpec{err: cbErr},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				return c.DeleteByKeyPrefix(ctx, "app-1::", cb.deleter())
			},
			wantOut: smartcache.Deleted, wantRuns: 1, wantErr: errContract{is: []error{cbErr}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "DeleteByKeyPrefix empty prefix runs no deleter", store: memstore.New(), cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				return c.DeleteByKeyPrefix(ctx, "", cb.deleter())
			},
			wantOut: smartcache.Deleted, wantErr: errContract{is: []error{smartcache.ErrEmptyKeyPrefix}, not: []error{smartcache.ErrCacheFailed}}},
		{name: "DeleteByKeyPrefix success", store: memstore.New(), cb: cbSpec{},
			run: func(ctx context.Context, c *smartcache.Cache[aliasUser], cb cbSpec) (int64, smartcache.Outcome, error) {
				return c.DeleteByKeyPrefix(ctx, "app-1::", cb.deleter())
			},
			wantOut: smartcache.Deleted, wantRuns: 1, wantErr: errContract{nilErr: true}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var c *smartcache.Cache[aliasUser]
			if tc.aliasStore != nil {
				c = fcAlias(t, tc.aliasStore, nil, smartcache.AliasColocated)
			} else {
				c = fcPlainUser(t, tc.store, nil)
			}
			for _, key := range tc.seed {
				if err := c.SetByKey(ctx, key, &aliasUser{ID: key, Name: "Ada"}); err != nil {
					t.Fatalf("seed %q: %v", key, err)
				}
			}
			runs := 0
			cb := tc.cb
			cb.runs = &runs
			n, outcome, err := tc.run(ctx, c, cb)
			if n != tc.wantN {
				t.Errorf("count = %d, want %d", n, tc.wantN)
			}
			if outcome != tc.wantOut {
				t.Errorf("outcome = %v, want %v", outcome, tc.wantOut)
			}
			if runs != tc.wantRuns {
				t.Errorf("deleter runs = %d, want %d", runs, tc.wantRuns)
			}
			checkErr(t, err, &tc.wantErr)
			for _, key := range tc.kept {
				mustHit := func(context.Context) (*aliasUser, error) {
					t.Errorf("loader must not run for %q: the entry must still be cached", key)
					return nil, errors.New("unexpected load")
				}
				if _, hit, getErr := c.GetByKey(ctx, key, mustHit); getErr != nil || hit != smartcache.Hit {
					t.Errorf("GetByKey(%q) after failed delete: outcome=%v err=%v, want Hit", key, hit, getErr)
				}
			}
		})
	}
}
