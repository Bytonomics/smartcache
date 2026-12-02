package smartcache_test

import (
	"context"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// TestSharedKeyspace_ReaderFindsWriterEntry checks which cache pairs read each other's entries. Two caches share a
// storage key when they share a Namespace, when one cache's key contains "::" and builds the other's key, or when two
// managers over one store register one name.
func TestSharedKeyspace_ReaderFindsWriterEntry(t *testing.T) {
	tests := []struct {
		name                string
		leftName, rightName string
		leftNamespace       *string
		rightNamespace      *string
		twoManagers         bool
		writeKey, readKey   string
		wantHit             bool
	}{
		{name: "same namespace", leftName: "left", rightName: "right", leftNamespace: ptr("shared"), rightNamespace: ptr("shared"), writeKey: "1", readKey: "1", wantHit: true},
		{name: "different namespaces", leftName: "left", rightName: "right", leftNamespace: ptr("l"), rightNamespace: ptr("r"), writeKey: "1", readKey: "1"},
		{name: "key b::1 of a equals key 1 of a::b", leftName: "a", rightName: "a::b", writeKey: "b::1", readKey: "1", wantHit: true},
		{name: "same name on two managers", leftName: "shared-users", rightName: "shared-users", twoManagers: true, writeKey: "u1", readKey: "u1", wantHit: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := memstore.New()
			leftMgr := newSharedManager(t, store)
			rightMgr := leftMgr
			if tc.twoManagers {
				rightMgr = newSharedManager(t, store)
			}
			writer := registerSharedCache(t, leftMgr, tc.leftName, tc.leftNamespace)
			reader := registerSharedCache(t, rightMgr, tc.rightName, tc.rightNamespace)
			if err := writer.SetByKey(ctx, tc.writeKey, &aliasUser{ID: tc.writeKey, Name: "written"}); err != nil {
				t.Fatalf("SetByKey: %v", err)
			}
			got, outcome, err := reader.GetByKey(ctx, tc.readKey, loadSharedUser)
			wantOutcome, wantName := smartcache.Loaded, "loaded"
			if tc.wantHit {
				wantOutcome, wantName = smartcache.Hit, "written"
			}
			if err != nil || outcome != wantOutcome || got == nil || got.Name != wantName {
				t.Errorf("GetByKey = (%+v, %v, %v), want outcome %v with Name %q", got, outcome, err, wantOutcome, wantName)
			}
		})
	}
}

// TestSharedKeyspace_EvictionCrossesCacheNames checks EvictByKeyPrefix on cache "a" against the entries of cache "a::b".
func TestSharedKeyspace_EvictionCrossesCacheNames(t *testing.T) {
	tests := []struct {
		name        string
		prefix      string
		wantRemoved int64
		wantHit     bool
	}{
		{name: "prefix b:: removes the a::b entry", prefix: "b::", wantRemoved: 1},
		{name: "prefix 1 matches no a::b entry", prefix: "1", wantHit: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			mgr := newSharedManager(t, memstore.New())
			cacheA := registerSharedCache(t, mgr, "a", nil)
			cacheAB := registerSharedCache(t, mgr, "a::b", nil)
			if err := cacheAB.SetByKey(ctx, "1", &aliasUser{ID: "1", Name: "written"}); err != nil {
				t.Fatalf("SetByKey: %v", err)
			}
			removed, err := cacheA.EvictByKeyPrefix(ctx, tc.prefix)
			if err != nil || removed != tc.wantRemoved {
				t.Fatalf("EvictByKeyPrefix = (%d, %v), want %d removed", removed, err, tc.wantRemoved)
			}
			_, outcome, err := cacheAB.GetByKey(ctx, "1", loadSharedUser)
			if err != nil {
				t.Fatalf("GetByKey: %v", err)
			}
			if (outcome == smartcache.Hit) != tc.wantHit {
				t.Errorf("cache a::b outcome = %v, want hit %v", outcome, tc.wantHit)
			}
		})
	}
}

// newSharedManager returns a manager over store.
func newSharedManager(t *testing.T, store smartcache.CacheStore) *smartcache.Manager {
	t.Helper()
	mgr, err := smartcache.NewManager(store)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return mgr
}

// registerSharedCache registers an aliasUser cache with a one-minute TTL. A nil namespace keeps the default.
func registerSharedCache(t *testing.T, mgr *smartcache.Manager, name string, namespace *string) *smartcache.Cache[aliasUser] {
	t.Helper()
	c, err := smartcache.Register[aliasUser](mgr, name, &smartcache.EntityOptions{TTL: ptr(time.Minute), Namespace: namespace})
	if err != nil {
		t.Fatalf("Register %q: %v", name, err)
	}
	return c
}

// loadSharedUser is the loader for a key the test did not write. It returns a value named "loaded".
func loadSharedUser(context.Context) (*aliasUser, error) {
	return &aliasUser{ID: "loaded", Name: "loaded"}, nil
}
