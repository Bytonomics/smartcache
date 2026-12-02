package redisstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/redis/go-redis/v9"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/internal/keyspace"
)

// KeyScanner is the RedisConn extension that New requires, because prefix eviction needs it. ScanKeys calls fn
// with batches of every key that matches the Redis glob pattern match, visiting every node of a
// cluster. The keys passed to fn are in the same key space as the other RedisConn methods accept
// (a connection that adds an environment key prefix to every key must apply it to match and remove
// it from the returned keys). fn is never called concurrently. ScanKeys stops and returns the first
// error fn returns.
type KeyScanner interface {
	ScanKeys(ctx context.Context, match string, fn func(keys []string) error) error
}

// scanBatchSize is the COUNT hint sent with every SCAN call. It bounds how many keys one fn call sees.
const scanBatchSize = 100

// nodeScanner is the subset of a go-redis client that scanNode needs. *redis.Client,
// *redis.ClusterClient and redis.UniversalClient all satisfy it.
type nodeScanner interface {
	Scan(ctx context.Context, cursor uint64, match string, count int64) *redis.ScanCmd
}

// scanNode runs the SCAN cursor loop against one node. It starts at cursor 0, passes every
// non-empty page to fn, and stops when the server returns cursor 0. A fn error is returned unchanged.
// addr names the node in a SCAN error (see scanFailure); it is empty for a single-node client.
func scanNode(ctx context.Context, s nodeScanner, addr, match string, fn func(keys []string) error) error {
	var cursor uint64
	for {
		keys, next, err := s.Scan(ctx, cursor, match, scanBatchSize).Result()
		if err != nil {
			return scanFailure(addr, err)
		}
		if len(keys) > 0 {
			if fnErr := fn(keys); fnErr != nil {
				return fnErr
			}
		}
		if next == 0 {
			return nil
		}
		cursor = next
	}
}

// ScanAll is the cluster-aware SCAN loop behind KeyScanner for a go-redis client. A
// *redis.ClusterClient is scanned on every master node; any other client is scanned once.
// fn is never called concurrently, and the first error it returns stops the scan on every node.
// A KeyScanner that embeds the client calls ScanAll with its own prefixed pattern and strips that prefix inside fn.
func ScanAll(ctx context.Context, client redis.UniversalClient, match string, fn func(keys []string) error) error {
	var (
		mu       sync.Mutex
		firstErr error
	)
	// ForEachMaster scans nodes concurrently, so batches are serialized here. Once fn has failed,
	// later batches on other nodes return that error without calling fn again.
	serialized := func(keys []string) error {
		mu.Lock()
		defer mu.Unlock()
		if firstErr == nil {
			firstErr = fn(keys)
		}
		return firstErr
	}
	if cc, ok := client.(*redis.ClusterClient); ok {
		return cc.ForEachMaster(ctx, func(nodeCtx context.Context, node *redis.Client) error {
			return scanNode(nodeCtx, node, node.Options().Addr, match, serialized)
		})
	}
	return scanNode(ctx, client, "", match, serialized)
}

// classifyScanError tags a SCAN failure that means the connection cannot scan at all: a permission refusal
// (NOPERM), or an unknown-command reply for SCAN from a proxy that does not forward it. Such a failure
// matches smartcache.ErrPrefixEvictNotSupported, and the original error stays reachable. Every other error
// is returned unchanged, and an error that already matches is not wrapped again. Prefix eviction calls it
// on every ScanKeys error, so the rule holds for consumer-written KeyScanner adapters too.
func classifyScanError(err error) error {
	if err == nil || errors.Is(err, smartcache.ErrPrefixEvictNotSupported) {
		return err
	}
	if redis.IsPermissionError(err) || isUnknownScanCommand(err) {
		return fmt.Errorf("%w: %w", smartcache.ErrPrefixEvictNotSupported, err)
	}
	return err
}

// isUnknownScanCommand reports whether err is a server reply that names SCAN as the unknown command. The
// command name is compared exactly, so "unknown command 'hscan'", or a reply for another command that only
// mentions scan in its arguments, does not match. The match ignores case and the quote style.
func isUnknownScanCommand(err error) bool {
	_, rest, found := strings.Cut(strings.ToLower(err.Error()), "unknown command")
	if !found {
		return false
	}
	rest = strings.TrimLeft(rest, " '\"`")
	end := 0
	for end < len(rest) && rest[end] >= 'a' && rest[end] <= 'z' {
		end++
	}
	return rest[:end] == "scan"
}

// scanFailure returns the error for a SCAN that failed on one node. addr is the node address in a cluster
// scan. It is empty for a single-node scan, which keeps the text "redisstore: scan: <cause>". The cause is
// always reachable with errors.Is.
func scanFailure(addr string, err error) error {
	if addr == "" {
		return fmt.Errorf("redisstore: scan: %w", err)
	}
	return fmt.Errorf("redisstore: scan node %s: %w", addr, err)
}

// globLiteral escapes the Redis glob metacharacters \ * ? [ ] so that s matches itself literally
// inside a SCAN MATCH pattern. Every other character, including { and }, is copied unchanged.
func globLiteral(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\\', '*', '?', '[', ']':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// matchPattern returns the SCAN MATCH glob that selects every key inside m. The prefix and suffix
// are matched literally, so only the gap between them is a wildcard.
func matchPattern(m keyspace.Match) string {
	return globLiteral(m.Prefix) + "*" + globLiteral(m.Suffix)
}
