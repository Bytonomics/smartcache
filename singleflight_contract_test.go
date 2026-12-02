package smartcache_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// gatedStore sends one value on gets per Get call, so a loader can wait for n callers to read the store.
type gatedStore struct {
	smartcache.CacheStore
	gets chan struct{}
}

// Get signals the call and delegates it.
func (g *gatedStore) Get(ctx context.Context, key string) ([]byte, error) {
	g.gets <- struct{}{}
	return g.CacheStore.Get(ctx, key)
}

// awaitCallers returns a func that waits, once, until n callers have read store. Later calls return at once.
//
// Known limit: singleflight exposes no join signal. A caller that is descheduled between its store Get and its
// singleflight call can start a second load after the first one finishes, and the one-load assertions then fail.
// Four -race runs did not show it. A fix needs a library hook.
func awaitCallers(store *gatedStore, n int) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			for range n {
				<-store.gets
			}
		})
	}
}

// TestS4_Singleflight_ConcurrentColdReadsShareOneLoad checks one loader run and one shared pointer for concurrent reads.
func TestS4_Singleflight_ConcurrentColdReadsShareOneLoad(t *testing.T) {
	for _, n := range []int{2, 8} {
		t.Run(fmt.Sprintf("callers=%d", n), func(t *testing.T) {
			ctx := context.Background()
			store := &gatedStore{CacheStore: memstore.New(), gets: make(chan struct{}, n)}
			c := newCacheOver[sample](t, store, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			await := awaitCallers(store, n)
			var loads atomic.Int64
			loader := func(context.Context) (*sample, error) {
				loads.Add(1)
				await()
				return &sample{N: 42}, nil
			}
			results := make([]*sample, n)
			var wg sync.WaitGroup
			for i := range n {
				wg.Add(1)
				go func() {
					defer wg.Done()
					var err error
					results[i], _, err = c.GetByKey(ctx, "k", loader)
					if err != nil {
						t.Errorf("caller %d: %v", i, err)
					}
				}()
			}
			wg.Wait()
			if got := loads.Load(); got != 1 {
				t.Errorf("loader ran %d times, want 1", got)
			}
			for i := range n {
				if results[i] != results[0] {
					t.Errorf("caller %d got pointer %p, want the shared %p", i, results[i], results[0])
				}
			}
		})
	}
}

// ctxKey carries a caller's id in its context.
type ctxKey struct{}

// TestSingleflight_LoaderGetsFirstCallerContext checks that the loader runs with the context of the caller that
// started the load.
func TestSingleflight_LoaderGetsFirstCallerContext(t *testing.T) {
	for _, n := range []int{2, 4} {
		t.Run(fmt.Sprintf("callers=%d", n), func(t *testing.T) {
			c := newMemCache[sample](t, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			seen := make(chan int, n)
			release := make(chan struct{})
			loader := func(ctx context.Context) (*sample, error) {
				seen <- ctx.Value(ctxKey{}).(int)
				<-release
				return &sample{N: 1}, nil
			}
			var wg sync.WaitGroup
			call := func(id int) {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, _, err := c.GetByKey(context.WithValue(context.Background(), ctxKey{}, id), "k", loader); err != nil {
						t.Errorf("caller %d: %v", id, err)
					}
				}()
			}
			call(1)
			first := <-seen
			for id := 2; id <= n; id++ {
				call(id)
			}
			close(release)
			wg.Wait()
			if first != 1 {
				t.Errorf("loader received caller %d's context, want caller 1's", first)
			}
		})
	}
}

// runConcurrently runs fn on callers goroutines and waits until all of them return.
func runConcurrently(callers int, fn func()) {
	var wg sync.WaitGroup
	for range callers {
		wg.Go(fn)
	}
	wg.Wait()
}

// TestR7_Singleflight_ScopeAndDisable verifies where singleflight applies. Concurrent deleters, concurrent read-many
// loads and concurrent Gets with DisableSingleflight each run their callback once per concurrent caller.
func TestR7_Singleflight_ScopeAndDisable(t *testing.T) {
	const callers = 4
	ctx := context.Background()
	tests := []struct {
		name string
		run  func(t *testing.T) int64
	}{
		{name: "DeleteByKey deleter runs once per caller", run: func(t *testing.T) int64 {
			c := newMemCache[sample](t, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			var calls atomic.Int64
			deleter := func(context.Context) error {
				calls.Add(1)
				time.Sleep(20 * time.Millisecond)
				return nil
			}
			runConcurrently(callers, func() {
				if _, err := c.DeleteByKey(ctx, "same", deleter); err != nil {
					t.Errorf("DeleteByKey: %v", err)
				}
			})
			return calls.Load()
		}},
		{name: "GetManyByKey loadMissing runs once per caller", run: func(t *testing.T) int64 {
			store := &gatedStore{CacheStore: memstore.New(), gets: make(chan struct{}, callers)}
			c := newCacheOver[sample](t, store, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			await := awaitCallers(store, callers)
			var loads atomic.Int64
			loadMissing := func(context.Context, []string) (map[string]*sample, error) {
				loads.Add(1)
				await()
				return map[string]*sample{"same": {N: 1}}, nil
			}
			runConcurrently(callers, func() {
				if _, err := c.GetManyByKey(ctx, []string{"same"}, loadMissing); err != nil {
					t.Errorf("GetManyByKey: %v", err)
				}
			})
			return loads.Load()
		}},
		{name: "GetByKey with DisableSingleflight runs the loader once per caller", run: func(t *testing.T) int64 {
			store := &gatedStore{CacheStore: memstore.New(), gets: make(chan struct{}, callers)}
			c := newCacheOver[sample](t, store, &smartcache.EntityOptions{TTL: ptr(time.Minute), DisableSingleflight: ptr(true)})
			await := awaitCallers(store, callers)
			var loads atomic.Int64
			loader := func(context.Context) (*sample, error) {
				loads.Add(1)
				await()
				return &sample{N: 1}, nil
			}
			runConcurrently(callers, func() {
				if _, _, err := c.GetByKey(ctx, "same", loader); err != nil {
					t.Errorf("GetByKey: %v", err)
				}
			})
			return loads.Load()
		}},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.run(t); got != callers {
				t.Errorf("callback runs = %d, want %d (one per concurrent caller)", got, callers)
			}
		})
	}
}

// TestSingleflight_LoaderPanicReachesEveryCaller checks that a loader panic makes every caller panic.
func TestSingleflight_LoaderPanicReachesEveryCaller(t *testing.T) {
	for _, n := range []int{1, 3} {
		t.Run(fmt.Sprintf("callers=%d", n), func(t *testing.T) {
			store := &gatedStore{CacheStore: memstore.New(), gets: make(chan struct{}, n)}
			c := newCacheOver[sample](t, store, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			await := awaitCallers(store, n)
			loader := func(context.Context) (*sample, error) {
				await()
				panic("loader boom")
			}
			msgs := make(chan string, n)
			var wg sync.WaitGroup
			for range n {
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() { msgs <- fmt.Sprint(recover()) }()
					if _, _, err := c.GetByKey(context.Background(), "k", loader); err != nil {
						t.Errorf("GetByKey returned %v instead of panicking", err)
					}
				}()
			}
			wg.Wait()
			close(msgs)
			count := 0
			for msg := range msgs {
				count++
				if !strings.Contains(msg, "loader boom") {
					t.Errorf("recovered %q, want the loader panic", msg)
				}
			}
			if count != n {
				t.Errorf("%d callers panicked, want %d", count, n)
			}
		})
	}
}
