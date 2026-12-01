package redisstore_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/redisstore"
)

// capUser is a UniqueKeyed value for the capability tests.
type capUser struct{ ID string }

// CacheUniqueKey returns the primary key of capUser.
func (u capUser) CacheUniqueKey() string { return u.ID }

// plainConn hides ScanKeys: it embeds only the RedisConn interface, so it is not a KeyScanner.
type plainConn struct {
	redisstore.RedisConn
}

// capScanner is a scanning fake that reports the same batch of keys for every pattern. Its deletes are
// recorded by the embedded scanFake.
type capScanner struct {
	*scanFake
	keys []string
}

// ScanKeys calls fn once with the configured keys, whatever the pattern.
func (c *capScanner) ScanKeys(_ context.Context, _ string, fn func(keys []string) error) error {
	return fn(c.keys)
}

// recoverPanic runs f and returns the value it panicked with, or nil when f returns normally.
func recoverPanic(f func()) (v any) {
	defer func() { v = recover() }()
	f()
	return nil
}

// TestNew_PanicsWithoutKeyScanner verifies that New panics with ErrKeyScannerRequired when the connection
// cannot scan keys, and when the connection is nil. The panic value is the sentinel itself.
func TestNew_PanicsWithoutKeyScanner(t *testing.T) {
	tests := []struct {
		name string
		conn redisstore.RedisConn
	}{
		{name: "conn without ScanKeys panics with ErrKeyScannerRequired", conn: plainConn{RedisConn: &fakeConn{}}},
		{name: "nil conn panics with ErrKeyScannerRequired", conn: nil},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			got := recoverPanic(func() { redisstore.New(tc.conn) })
			err, ok := got.(error)
			if !ok || !errors.Is(err, redisstore.ErrKeyScannerRequired) {
				t.Errorf("panic value = %v, want redisstore.ErrKeyScannerRequired", got)
			}
		})
	}
}

// TestNew_ScanningConn_ExposesPrefixEviction verifies that a scanning connection yields a store that
// implements PrefixCacheStore, and alias-group ops that implement PrefixAliasOps in both modes.
func TestNew_ScanningConn_ExposesPrefixEviction(t *testing.T) {
	tests := []struct {
		name  string
		alias bool
		mode  smartcache.AliasMode
	}{
		{name: "store implements PrefixCacheStore"},
		{name: "AliasColocated ops implement PrefixAliasOps", alias: true, mode: smartcache.AliasColocated},
		{name: "AliasSharded ops implement PrefixAliasOps", alias: true, mode: smartcache.AliasSharded},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			st := redisstore.New(&scanFake{fakeConn: &fakeConn{}})
			if !tc.alias {
				if _, ok := st.(smartcache.PrefixCacheStore); !ok {
					t.Fatal("store must implement smartcache.PrefixCacheStore")
				}
				return
			}
			ac, ok := st.(smartcache.AliasCacheStore)
			if !ok {
				t.Fatal("store must implement smartcache.AliasCacheStore")
			}
			if _, ok := ac.AliasGroup("user", tc.mode).(smartcache.PrefixAliasOps); !ok {
				t.Errorf("ops for mode %d do not implement smartcache.PrefixAliasOps", tc.mode)
			}
		})
	}
}

// TestDeleteByKeyPrefix_ScanningConn_DeletesScannedKeys verifies, through a real plain Cache, that
// DeleteByKeyPrefix runs the deleter, deletes every scanned key, and returns Deleted with the count.
func TestDeleteByKeyPrefix_ScanningConn_DeletesScannedKeys(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "plain cache over a scanning conn"},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			fc := &capScanner{scanFake: &scanFake{fakeConn: &fakeConn{}}, keys: []string{"app-1::a", "app-1::b"}}
			mgr, err := smartcache.NewManager(redisstore.New(fc))
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			ttl := time.Minute
			c, err := smartcache.Register[capUser](mgr, "cap-plain-delete", &smartcache.EntityOptions{TTL: &ttl})
			if err != nil {
				t.Fatalf("register: %v", err)
			}

			var runs int
			n, outcome, delErr := c.DeleteByKeyPrefix(ctx, "app-1::", func(context.Context) error {
				runs++
				return nil
			})
			if delErr != nil || outcome != smartcache.Deleted || n != 2 {
				t.Errorf("DeleteByKeyPrefix = (%d, %v, %v), want (2, Deleted, nil)", n, outcome, delErr)
			}
			if runs != 1 {
				t.Errorf("deleter runs = %d, want 1", runs)
			}
			if !slices.Equal(fc.dels, fc.keys) {
				t.Errorf("deleted keys = %v, want %v", fc.dels, fc.keys)
			}
		})
	}
}
