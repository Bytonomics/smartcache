// Command memstore-example demonstrates smartcache.Cache[T] backed by the
// in-memory memstore.Store. It needs no external infrastructure — just run:
//
//	go run ./examples/memstore
package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// User is the example's cached type. Any type works with Cache[T] — there is
// nothing memstore- or redisstore-specific about it.
type User struct {
	ID   string
	Name string
}

// CacheUniqueKey returns the key the value-derived methods (Put, Set, Evict, Delete) use.
func (u *User) CacheUniqueKey() string { return u.ID }

// fakeSourceOfTruth stands in for your source of truth. Loads read its rows, and deleters remove them.
type fakeSourceOfTruth struct {
	rows map[string]*User
}

// newFakeSourceOfTruth returns a source of truth seeded with four users.
func newFakeSourceOfTruth() *fakeSourceOfTruth {
	return &fakeSourceOfTruth{rows: map[string]*User{
		"u_1": {ID: "u_1", Name: "Ada Lovelace"},
		"u_2": {ID: "u_2", Name: "Grace Hopper"},
		"u_5": {ID: "u_5", Name: "Margaret Hamilton"},
		"u_7": {ID: "u_7", Name: "Barbara Liskov"},
	}}
}

// load stands in for a real SELECT. A missing row is reported as smartcache.ErrNotFound.
func (source *fakeSourceOfTruth) load(_ context.Context, id string) (*User, error) {
	fmt.Printf("  [source of truth] loading %s...\n", id)
	u, ok := source.rows[id]
	if !ok {
		return nil, smartcache.ErrNotFound
	}
	return u, nil
}

// deleter returns a Deleter that stands in for a real DELETE of one row.
func (source *fakeSourceOfTruth) deleter(id string) smartcache.Deleter {
	return func(context.Context) error {
		fmt.Printf("  [source of truth] deleting %s...\n", id)
		delete(source.rows, id)
		return nil
	}
}

// readUser reads id through users, loading it from the source of truth on a cache miss.
func readUser(ctx context.Context, users *smartcache.Cache[User], source *fakeSourceOfTruth, id string) (*User, smartcache.Outcome, error) {
	return users.GetByKey(ctx, id, func(ctx context.Context) (*User, error) {
		return source.load(ctx, id)
	})
}

func main() {
	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		panic(err)
	}

	users, err := smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{
		TTL:         ptrDuration(time.Hour),
		NegativeTTL: ptrDuration(30 * time.Second), // cache "not found" briefly too
	})
	if err != nil {
		panic(err)
	}

	ctx := context.Background()
	source := newFakeSourceOfTruth()
	loader := func(ctx context.Context) (*User, error) {
		return source.load(ctx, "u_1")
	}

	fmt.Println("=== Step 1: First Get for \"u_1\" (the cache is empty) ===")
	fmt.Println("There is nothing under this key yet, so Get calls the loader you passed in —")
	fmt.Println("simulating a real source of truth read. The loaded value is then written to the cache")
	fmt.Println("so the next lookup for the same key can skip the source of truth entirely.")
	user, outcome, err := users.GetByKey(ctx, "u_1", loader)
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (fetched from the source and cached for next time)\n\n", outcome)

	fmt.Println("=== Step 2: Second Get for \"u_1\" (same key, right after Step 1) ===")
	fmt.Println("The value is already cached, so the loader is NOT called — notice there is no")
	fmt.Println("[source of truth] line below. This is the whole point of a read-through cache: repeat reads")
	fmt.Println("for a hot key stop touching the source of truth at all.")
	user, outcome, err = users.GetByKey(ctx, "u_1", loader)
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (served entirely from cache, no source of truth round trip)\n\n", outcome)

	fmt.Println("=== Step 3: Get for \"u_404\" (a user that does not exist) ===")
	fmt.Println("The loader reports \"not found\" for this id. Because EntityOptions.NegativeTTL was set")
	fmt.Println("to 30s, smartcache also remembers this \"not found\" result — so repeated lookups")
	fmt.Println("of the same missing id (a common source of cache-penetration load) skip the")
	fmt.Println("source of truth too, for as long as the negative entry stays valid.")
	_, outcome, err = users.GetByKey(ctx, "u_404", func(ctx context.Context) (*User, error) {
		return source.load(ctx, "u_404")
	})
	fmt.Printf("Result: err=%v\n", err)
	fmt.Printf("Outcome: %s  (this call reached the loader; a repeat within 30s would report NegativeHit instead)\n", outcome)
	fmt.Printf("Caller check: errors.Is(err, smartcache.ErrNotFound) = %v\n\n", errors.Is(err, smartcache.ErrNotFound))

	fmt.Println("=== Step 4: Set \"u_2\" directly, without going through Get ===")
	fmt.Println("Set is for when you already hold the fresh value — e.g. right after your own")
	fmt.Println("code just inserted it into the source of truth — and want to warm the cache immediately")
	fmt.Println("instead of waiting for the next Get to trigger a load.")
	must(users.SetByKey(ctx, "u_2", &User{ID: "u_2", Name: "Grace Hopper"}))
	fmt.Println("Set(ctx, val) is the value-derived form: it takes the key from User.CacheUniqueKey().")
	must(users.Set(ctx, &User{ID: "u_6", Name: "Radia Perlman"}))
	user, outcome, err = users.GetByKey(ctx, "u_2", loader)
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (served from what Set stored; the loader above was never invoked)\n\n", outcome)

	fmt.Println("=== Step 5: Put \"u_3\" through a writer function (source of truth first, then cache) ===")
	fmt.Println("Put is for when the write itself should go through smartcache: it calls your")
	fmt.Println("writer function to persist the value to the source of truth, then caches exactly")
	fmt.Println("the value writer returned. Unlike Get's loader, writer is never deduplicated —")
	fmt.Println("every Put call performs its own write, since dropping a concurrent write would")
	fmt.Println("silently lose data.")
	newUser := &User{ID: "u_3", Name: "Katherine Johnson"}
	_, outcome, err = users.PutByKey(ctx, "u_3", func(_ context.Context) (*User, error) {
		fmt.Printf("  [source of truth] writing %s...\n", newUser.ID)
		source.rows[newUser.ID] = newUser
		return newUser, nil
	})
	must(err)
	fmt.Printf("Outcome: %s  (writer ran and the value it returned was cached)\n\n", outcome)

	user, outcome, err = users.GetByKey(ctx, "u_3", loader)
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (served from what Put cached; the loader above was never invoked)\n\n", outcome)

	fmt.Println("=== Step 6: Evict \"u_1\" (the row changed outside your code) ===")
	fmt.Println("Evict touches only the cache. It removes the entry right away and never calls your")
	fmt.Println("source of truth. Use it when a row changed somewhere your code does not control, so")
	fmt.Println("the stale entry must go. The next Get for this key is a cold read again.")
	must(users.EvictByKey(ctx, "u_1"))
	user, outcome, err = readUser(ctx, users, source, "u_1")
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (Evict forced this back to a cache miss)\n\n", outcome)

	fmt.Println("=== Step 7: DeleteByKey \"u_1\" (delete the row through your source of truth) ===")
	fmt.Println("DeleteByKey runs your deleter first. The cache entry is evicted only after the deleter")
	fmt.Println("succeeds, so the cache never forgets a row that still exists in the source of truth.")
	outcome, err = users.DeleteByKey(ctx, "u_1", source.deleter("u_1"))
	must(err)
	fmt.Printf("Outcome: %s  (the row is gone and the cache entry was evicted)\n", outcome)
	_, outcome, err = readUser(ctx, users, source, "u_1")
	fmt.Printf("Next Get: err=%v, outcome=%s  (a cold read; the row is gone, so the source reports not found)\n", err, outcome)
	fmt.Println("Now a deleter that fails. We read u_5 into the cache first, so there is an entry to keep.")
	user, outcome, err = readUser(ctx, users, source, "u_5")
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (cached, so the next Get needs no source of truth call)\n", outcome)
	failure := errors.New("source of truth connection reset")
	_, err = users.DeleteByKey(ctx, "u_5", func(context.Context) error {
		fmt.Println("  [source of truth] deleting u_5... connection reset")
		return failure
	})
	fmt.Printf("Returned error is the deleter's own error: %v\n", errors.Is(err, failure))
	fmt.Println("The deleter failed, so the outcome is a placeholder and none is printed here.")
	user, outcome, err = readUser(ctx, users, source, "u_5")
	must(err)
	fmt.Printf("Next Get: outcome=%s  (the entry is still a Hit; nothing was evicted)\n\n", outcome)

	fmt.Println("=== Step 8: Delete(val, deleter) for \"u_2\" (the value-derived form) ===")
	fmt.Println("Delete takes the value instead of a key. The key comes from User.CacheUniqueKey(), and")
	fmt.Println("the deleter runs before any eviction, exactly as in DeleteByKey.")
	outcome, err = users.Delete(ctx, &User{ID: "u_2"}, source.deleter("u_2"))
	must(err)
	fmt.Printf("Outcome: %s\n", outcome)
	_, outcome, err = readUser(ctx, users, source, "u_2")
	fmt.Printf("Next Get: err=%v, outcome=%s  (a cold read)\n\n", err, outcome)

	fmt.Println("=== Step 9: DeleteManyByKey (the keys deleter returns the keys it removed) ===")
	fmt.Println("Think of a DELETE ... RETURNING id statement. The keys deleter removes the rows and")
	fmt.Println("returns their keys, and only those keys are evicted.")
	outcome, err = users.DeleteManyByKey(ctx, func(context.Context) ([]string, error) {
		fmt.Println("  [source of truth] DELETE ... WHERE id IN ('u_3', 'u_5') RETURNING id")
		delete(source.rows, "u_3")
		delete(source.rows, "u_5")
		return []string{"u_3", "u_5"}, nil
	})
	must(err)
	fmt.Printf("Outcome: %s\n", outcome)
	for _, id := range []string{"u_3", "u_5"} {
		_, outcome, err = readUser(ctx, users, source, id)
		fmt.Printf("Next Get for %s: err=%v, outcome=%s  (a cold read)\n", id, err, outcome)
	}
	fmt.Println()

	fmt.Println("=== Step 10: DeleteByKeyPrefix (one tenant's cache entries, in one call) ===")
	fmt.Println("Two tenant-a rows and one tenant-b row go into the cache with SetByKey.")
	must(users.SetByKey(ctx, "tenant-a::u_1", &User{ID: "tenant-a::u_1", Name: "Ada (tenant A)"}))
	must(users.SetByKey(ctx, "tenant-a::u_2", &User{ID: "tenant-a::u_2", Name: "Grace (tenant A)"}))
	must(users.SetByKey(ctx, "tenant-b::u_1", &User{ID: "tenant-b::u_1", Name: "Ada (tenant B)"}))
	removed, outcome, err := users.DeleteByKeyPrefix(ctx, "tenant-a::", func(context.Context) error {
		fmt.Println("  [source of truth] DELETE FROM users WHERE tenant = 'tenant-a'")
		return nil
	})
	must(err)
	fmt.Printf("Removed %d cache entries, outcome: %s\n", removed, outcome)
	neverLoad := func(context.Context) (*User, error) {
		return nil, errors.New("tenant-b::u_1 should be served from the cache")
	}
	tenantB, outcome, err := users.GetByKey(ctx, "tenant-b::u_1", neverLoad)
	must(err)
	fmt.Printf("tenant-b::u_1: %+v, outcome=%s  (untouched by the prefix delete)\n\n", *tenantB, outcome)

	fmt.Println("=== Step 11: GetMany for [\"u_6\", \"u_7\", \"u_404\"] (one cached hit, one cold miss, one not-found) ===")
	fmt.Println("GetMany batches a read-through lookup: cached keys are served without touching")
	fmt.Println("your source of truth at all; every key that misses is loaded in ONE call to your batch")
	fmt.Println("loader (not one call per key), then each result is cached individually.")
	loadManyCalls := 0
	got, err := users.GetManyByKey(ctx, []string{"u_6", "u_7", "u_404"}, func(ctx context.Context, missing []string) (map[string]*User, error) {
		loadManyCalls++
		fmt.Printf("  [source of truth] batch-loading %v...\n", missing)
		out := make(map[string]*User, len(missing))
		for _, id := range missing {
			if u, lErr := source.load(ctx, id); lErr == nil {
				out[id] = u
			}
		}
		return out, nil
	})
	must(err)
	fmt.Printf("Batch loader calls: %d (u_6 was already cached; u_7 was loaded in one call; u_404 is a cached not-found)\n", loadManyCalls)
	for _, id := range []string{"u_6", "u_7", "u_404"} {
		if u, ok := got[id]; ok {
			fmt.Printf("  %s: %+v\n", id, *u)
		} else {
			fmt.Printf("  %s: not found (omitted from the result)\n", id)
		}
	}
	fmt.Println()

	fmt.Println("=== Step 12: An alias group (read by email, and why an empty Alias is rejected) ===")
	aliasDemo(ctx, mgr, source)

	fmt.Println("=== Step 13: Deterministic expiry (inject a Clock into memstore) ===")
	expiryDemo(ctx, source)

	fmt.Println("=== Step 14: Deterministic jitter (inject a Clock and a RandomSource into the Manager) ===")
	seamsDemo(ctx, source)

	fmt.Println("=== Step 15: Tolerate cache failures (a handler receives each one) ===")
	tolerateDemo(ctx)

	fmt.Println("=== Step 16: Cleanup ===")
	fmt.Println("EvictManyByKey touches only the cache. It clears this example's keys so re-running starts")
	fmt.Println("clean. The stand-in source of truth lives in memory, so it needs no cleanup.")
	must(users.EvictManyByKey(ctx, "u_1", "u_2", "u_3", "u_5", "u_6", "u_7", "u_404",
		"tenant-a::u_1", "tenant-a::u_2", "tenant-b::u_1"))

	must(mgr.Shutdown(ctx))
}

// aliasDemo registers an alias group and reads one user by email. An Alias with an empty field or value
// is an Argument error: the Cache returns smartcache.ErrEmptyAlias before it calls the Loader or the Store.
func aliasDemo(ctx context.Context, mgr *smartcache.Manager, source *fakeSourceOfTruth) {
	byEmail, err := smartcache.RegisterAliasGroup[User](mgr, "user_by_email", &smartcache.EntityOptions{TTL: ptrDuration(time.Hour)})
	must(err)

	email := smartcache.AliasRef{Field: "email", Value: "ada@example.com"}
	loadByEmail := func(ctx context.Context) (*User, error) { return source.load(ctx, "u_7") }
	for range 2 {
		user, outcome, rErr := byEmail.GetByAlias(ctx, email, loadByEmail)
		must(rErr)
		fmt.Printf("GetByAlias(%s=%s): %+v, outcome=%s\n", email.Field, email.Value, *user, outcome)
	}

	for _, alias := range []smartcache.AliasRef{{Field: "email"}, {Value: "ada@example.com"}, {}} {
		_, _, rErr := byEmail.GetByAlias(ctx, alias, loadByEmail)
		fmt.Printf("GetByAlias(%+v): errors.Is(err, smartcache.ErrEmptyAlias) = %v\n", alias, errors.Is(rErr, smartcache.ErrEmptyAlias))
	}
	must(byEmail.EvictByAlias(ctx, email))
	fmt.Println()
}

// fakeClock is a smartcache.Clock that the caller advances by hand.
type fakeClock struct{ now time.Time }

// Now returns the time the caller last set.
func (c *fakeClock) Now() time.Time { return c.now }

// expiryDemo expires an Entry without waiting: memstore takes a Clock, and the example advances it. The
// default Clock of a Manager is smartcache.SystemClock.
func expiryDemo(ctx context.Context, source *fakeSourceOfTruth) {
	clock := &fakeClock{now: time.Date(2026, time.January, 1, 9, 0, 0, 0, time.UTC)}
	mgr, err := smartcache.NewManager(memstore.New(memstore.WithClock(clock)))
	must(err)
	users, err := smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{TTL: ptrDuration(time.Minute)})
	must(err)
	load := func(ctx context.Context) (*User, error) { return source.load(ctx, "u_7") }

	for _, step := range []struct {
		advance time.Duration
		note    string
	}{
		{0, "cold read"},
		{30 * time.Second, "30s later, inside the TTL"},
		{2 * time.Minute, "2m later, past the TTL"},
	} {
		clock.now = clock.now.Add(step.advance)
		_, outcome, rErr := users.GetByKey(ctx, "u_7", load)
		must(rErr)
		fmt.Printf("%s: outcome=%s\n", step.note, outcome)
	}
	must(mgr.Shutdown(ctx))
	fmt.Println()
}

// fixedRandom is a smartcache.RandomSource that always returns the same number.
type fixedRandom float64

// Float64 returns the fixed number.
func (r fixedRandom) Float64() float64 { return float64(r) }

// seamsDemo hands the Manager a Clock and a RandomSource. The Manager times Loader calls with the Clock and draws
// each Jitter from the RandomSource, so the jittered TTL is the same on every run. With a TTL of 1 minute, a Jitter
// fraction of 0.2 and a random number of 0.5, the TTL is shortened by 0.5 * 0.2 * 1 minute, so it is 54 seconds. The
// same Clock goes to memstore, so the Entry expires by the Clock that the example advances by hand. Without these
// options the Manager uses smartcache.SystemClock and a random source that draws from crypto/rand.
func seamsDemo(ctx context.Context, source *fakeSourceOfTruth) {
	clock := &fakeClock{now: time.Date(2026, time.January, 1, 9, 0, 0, 0, time.UTC)}
	mgr, err := smartcache.NewManager(memstore.New(memstore.WithClock(clock)),
		smartcache.WithClock(clock),
		smartcache.WithRandomSource(fixedRandom(0.5)),
		smartcache.WithDefaultJitterFraction(0.2),
	)
	must(err)
	users, err := smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{TTL: ptrDuration(time.Minute)})
	must(err)
	load := func(ctx context.Context) (*User, error) { return source.load(ctx, "u_7") }

	for _, step := range []struct {
		advance time.Duration
		note    string
	}{
		{0, "cold read"},
		{53 * time.Second, "53s later, inside the jittered TTL of 54s"},
		{2 * time.Second, "55s after the cold read, past the jittered TTL of 54s"},
	} {
		clock.now = clock.now.Add(step.advance)
		_, outcome, rErr := users.GetByKey(ctx, "u_7", load)
		must(rErr)
		fmt.Printf("%s: outcome=%s\n", step.note, outcome)
	}
	must(mgr.Shutdown(ctx))
	fmt.Println()
}

// failingWriteStore is a Store whose Set always fails, as a cache does during an outage on writes.
type failingWriteStore struct {
	smartcache.CacheStore
}

// Set always fails.
func (failingWriteStore) Set(context.Context, string, []byte, time.Duration) error {
	return errors.New("cache outage on write")
}

// tolerateDemo shows WithTolerateCacheFailures. The source of truth write succeeds and the cache write fails. The
// handler receives the cache failure, and the call returns nil.
func tolerateDemo(ctx context.Context) {
	onCacheFailure := func(_ context.Context, f smartcache.CacheFailure) {
		fmt.Printf("  [handler] cache %s failed at %s: %v\n", f.CacheName, f.Operation, f.Err)
	}
	mgr, err := smartcache.NewManager(failingWriteStore{CacheStore: memstore.New()},
		smartcache.WithTolerateCacheFailures(onCacheFailure))
	must(err)
	users, err := smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{TTL: ptrDuration(time.Minute)})
	must(err)

	user, outcome, err := users.PutByKey(ctx, "u_9", func(context.Context) (*User, error) {
		fmt.Println("  [source of truth] writing u_9...")
		return &User{ID: "u_9", Name: "Hedy Lamarr"}, nil
	})
	must(err)
	fmt.Printf("Result: %+v, outcome=%s, err=%v  (the write committed, only caching failed)\n\n", *user, outcome, err)
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func ptrDuration(d time.Duration) *time.Duration { return &d }
