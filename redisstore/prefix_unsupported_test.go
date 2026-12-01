package redisstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/redisstore"
)

// prefixCache is the prefix API that plain and alias-group caches share.
type prefixCache interface {
	EvictByKeyPrefix(ctx context.Context, keyPrefix string) (int64, error)
	DeleteByKeyPrefix(ctx context.Context, keyPrefix string, deleter smartcache.Deleter) (int64, smartcache.Outcome, error)
}

// wireCacheKind selects the cache shape that a wire-backed test registers.
type wireCacheKind struct {
	name  string
	alias bool
	mode  smartcache.AliasMode
}

// wireCacheKinds lists a plain cache and an alias-group cache in each alias mode.
func wireCacheKinds() []wireCacheKind {
	return []wireCacheKind{
		{name: "plain"},
		{name: "alias colocated", alias: true, mode: smartcache.AliasColocated},
		{name: "alias sharded", alias: true, mode: smartcache.AliasSharded},
	}
}

// newWirePrefixCache registers a cache of kind over a real go-redis connection to a server whose every
// SCAN is answered with reply.
func newWirePrefixCache(t *testing.T, kind wireCacheKind, reply string) prefixCache {
	t.Helper()
	srv := newRespServer(t, func([]string) string { return reply })
	mgr, err := smartcache.NewManager(redisstore.New(scanningClient{srv.client(t)}))
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	ttl := time.Minute
	opts := &smartcache.EntityOptions{TTL: &ttl}
	if kind.alias {
		mode := kind.mode
		opts.AliasMode = &mode
		c, err := smartcache.RegisterAliasGroup[capUser](mgr, "user", opts)
		if err != nil {
			t.Fatalf("RegisterAliasGroup: %v", err)
		}
		return c
	}
	c, err := smartcache.Register[capUser](mgr, "user", opts)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return c
}

// TestPrefixEviction_ScanRefusal_ThroughCacheAPI drives the public Cache prefix methods over a real
// go-redis connection whose SCAN is refused. A refusal (NOPERM) or a proxy's unknown-command reply for SCAN
// is ErrPrefixEvictNotSupported. EvictByKeyPrefix returns it bare, and DeleteByKeyPrefix runs its deleter
// first and returns it with ErrCacheFailed. Any other SCAN failure stays a cache failure.
func TestPrefixEviction_ScanRefusal_ThroughCacheAPI(t *testing.T) {
	rows := []struct {
		name            string
		reply           string
		wantUnsupported bool
	}{
		{
			name:            "NOPERM refusal is unsupported",
			reply:           errReply("NOPERM this user has no permissions to run the 'scan' command"),
			wantUnsupported: true,
		},
		{
			name:            "unknown command for scan is unsupported",
			reply:           errReply("ERR unknown command 'scan', with args beginning with: '0' '*' '100'"),
			wantUnsupported: true,
		},
		{
			name:  "other SCAN error stays a cache failure",
			reply: errReply("ERR syntax error"),
		},
	}
	for _, row := range rows {
		for _, kind := range wireCacheKinds() {
			t.Run(row.name+"/"+kind.name, func(t *testing.T) {
				ctx := context.Background()
				c := newWirePrefixCache(t, kind, row.reply)
				assertEvictByKeyPrefix(ctx, t, c, row.wantUnsupported)
				assertDeleteByKeyPrefix(ctx, t, c, row.wantUnsupported)
			})
		}
	}
}

// assertEvictByKeyPrefix checks that EvictByKeyPrefix removes nothing and returns the expected error shape.
// An unsupported store returns the error bare: it must not match ErrCacheFailed.
func assertEvictByKeyPrefix(ctx context.Context, t *testing.T, c prefixCache, wantUnsupported bool) {
	t.Helper()
	n, err := c.EvictByKeyPrefix(ctx, "app-1::")
	if err == nil {
		t.Fatal("EvictByKeyPrefix returned nil, want an error")
	}
	if n != 0 {
		t.Errorf("EvictByKeyPrefix count = %d, want 0", n)
	}
	if got := errors.Is(err, smartcache.ErrPrefixEvictNotSupported); got != wantUnsupported {
		t.Errorf("EvictByKeyPrefix err = %v, errors.Is(ErrPrefixEvictNotSupported) = %t, want %t", err, got, wantUnsupported)
	}
	if got := errors.Is(err, smartcache.ErrCacheFailed); got == wantUnsupported {
		t.Errorf("EvictByKeyPrefix err = %v, errors.Is(ErrCacheFailed) = %t, want %t", err, got, !wantUnsupported)
	}
}

// assertDeleteByKeyPrefix checks that DeleteByKeyPrefix runs the deleter exactly once, reports
// DeletedNotEvicted, and returns an error that matches ErrCacheFailed and, when unsupported, also
// ErrPrefixEvictNotSupported.
func assertDeleteByKeyPrefix(ctx context.Context, t *testing.T, c prefixCache, wantUnsupported bool) {
	t.Helper()
	runs := 0
	n, outcome, err := c.DeleteByKeyPrefix(ctx, "app-1::", func(context.Context) error {
		runs++
		return nil
	})
	if runs != 1 {
		t.Errorf("deleter runs = %d, want 1", runs)
	}
	if n != 0 {
		t.Errorf("DeleteByKeyPrefix count = %d, want 0", n)
	}
	if outcome != smartcache.DeletedNotEvicted {
		t.Errorf("outcome = %v, want DeletedNotEvicted", outcome)
	}
	if !errors.Is(err, smartcache.ErrCacheFailed) {
		t.Errorf("DeleteByKeyPrefix err = %v, want ErrCacheFailed", err)
	}
	if got := errors.Is(err, smartcache.ErrPrefixEvictNotSupported); got != wantUnsupported {
		t.Errorf("DeleteByKeyPrefix err = %v, errors.Is(ErrPrefixEvictNotSupported) = %t, want %t", err, got, wantUnsupported)
	}
}
