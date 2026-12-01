// Command redisstore-example demonstrates smartcache.Cache[T] backed by a
// real Redis via redisstore.Store. Start a local Redis first:
//
//	docker run --rm -p 6379:6379 redis:7
//
// Then run (REDIS_ADDR defaults to localhost:6379 if unset):
//
//	go run ./examples/redisstore
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/redisstore"
)

// User is the example's cached type. Any type works with Cache[T] — there is
// nothing memstore- or redisstore-specific about it.
type User struct {
	ID   string
	Name string
}

// CacheUniqueKey returns the key the value-derived methods (Put, Set, Evict, Delete) use.
func (u *User) CacheUniqueKey() string { return u.ID }

// fakeDB stands in for your database. Loads read its rows, and deleters remove them.
type fakeDB struct {
	rows map[string]*User
}

// newFakeDB returns a database seeded with four users.
func newFakeDB() *fakeDB {
	return &fakeDB{rows: map[string]*User{
		"u_1": {ID: "u_1", Name: "Ada Lovelace"},
		"u_2": {ID: "u_2", Name: "Grace Hopper"},
		"u_5": {ID: "u_5", Name: "Margaret Hamilton"},
		"u_7": {ID: "u_7", Name: "Barbara Liskov"},
	}}
}

// load stands in for a real SELECT. A missing row is reported as smartcache.ErrNotFound.
func (db *fakeDB) load(_ context.Context, id string) (*User, error) {
	fmt.Printf("  [DB] loading %s...\n", id)
	u, ok := db.rows[id]
	if !ok {
		return nil, smartcache.ErrNotFound
	}
	return u, nil
}

// deleter returns a Deleter that stands in for a real DELETE of one row.
func (db *fakeDB) deleter(id string) smartcache.Deleter {
	return func(context.Context) error {
		fmt.Printf("  [DB] deleting %s...\n", id)
		delete(db.rows, id)
		return nil
	}
}

// readUser reads id through users, loading it from db on a cache miss.
func readUser(ctx context.Context, users *smartcache.Cache[User], db *fakeDB, id string) (*User, smartcache.Outcome, error) {
	return users.GetByKey(ctx, id, func(ctx context.Context) (*User, error) {
		return db.load(ctx, id)
	})
}

// goRedisAdapter wraps a go-redis client so it also implements redisstore.KeyScanner. redisstore.New
// panics for a connection that cannot scan.
type goRedisAdapter struct{ *redis.Client }

// ScanKeys scans the keys that match the pattern, through redisstore.ScanAll.
func (a goRedisAdapter) ScanKeys(ctx context.Context, match string, fn func(keys []string) error) error {
	return redisstore.ScanAll(ctx, a.Client, match, fn)
}

func main() {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}

	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer func() { _ = rdb.Close() }()

	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		fmt.Printf("could not reach Redis at %s: %v\n", addr, err)
		fmt.Println("start one with: docker run --rm -p 6379:6379 redis:7")
		os.Exit(1)
	}

	store := redisstore.New(goRedisAdapter{rdb})

	mgr, err := smartcache.NewManager(store)
	if err != nil {
		panic(err)
	}

	users, err := smartcache.Register[User](mgr, "smartcache-example:user", &smartcache.EntityOptions{
		TTL:         ptrDuration(time.Hour),
		NegativeTTL: ptrDuration(30 * time.Second), // cache "not found" briefly too
	})
	if err != nil {
		panic(err)
	}

	db := newFakeDB()
	loader := func(ctx context.Context) (*User, error) {
		return db.load(ctx, "u_1")
	}

	fmt.Println("=== Step 1: First Get for \"u_1\" (nothing in Redis under this key yet) ===")
	fmt.Println("The cache has no entry for this key, so Get calls the loader you passed in —")
	fmt.Println("simulating a real database read. The loaded value is then written to Redis, over")
	fmt.Println("the network, so the next lookup for the same key can skip the database entirely.")
	user, outcome, err := users.GetByKey(ctx, "u_1", loader)
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (fetched from the source and written to Redis for next time)\n\n", outcome)

	fmt.Println("=== Step 2: Second Get for \"u_1\" (same key, right after Step 1) ===")
	fmt.Println("The value is already sitting in Redis, so the loader is NOT called — notice there")
	fmt.Println("is no [DB] line below. This round trip only talks to Redis, not your database.")
	user, outcome, err = users.GetByKey(ctx, "u_1", loader)
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (served entirely from Redis, no database round trip)\n\n", outcome)

	fmt.Println("=== Step 3: Get for \"u_404\" (a user that does not exist) ===")
	fmt.Println("The loader reports \"not found\" for this id. Because EntityOptions.NegativeTTL was set")
	fmt.Println("to 30s, smartcache also writes this \"not found\" result to Redis — so repeated")
	fmt.Println("lookups of the same missing id (a common source of cache-penetration load) skip")
	fmt.Println("the database too, for as long as the negative entry stays valid.")
	_, outcome, err = users.GetByKey(ctx, "u_404", func(ctx context.Context) (*User, error) {
		return db.load(ctx, "u_404")
	})
	fmt.Printf("Result: err=%v\n", err)
	fmt.Printf("Outcome: %s  (this call reached the loader; a repeat within 30s would report NegativeHit instead)\n", outcome)
	fmt.Printf("Caller check: errors.Is(err, smartcache.ErrNotFound) = %v\n\n", errors.Is(err, smartcache.ErrNotFound))

	fmt.Println("=== Step 4: Set \"u_2\" directly, without going through Get ===")
	fmt.Println("Set is for when you already hold the fresh value — e.g. right after your own")
	fmt.Println("code just inserted it into the database — and want to warm Redis immediately")
	fmt.Println("instead of waiting for the next Get to trigger a load.")
	must(users.SetByKey(ctx, "u_2", &User{ID: "u_2", Name: "Grace Hopper"}))
	user, outcome, err = users.GetByKey(ctx, "u_2", loader)
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (served from what Set stored; the loader above was never invoked)\n\n", outcome)

	fmt.Println("=== Step 5: Put \"u_3\" through a writer function (database first, then cache) ===")
	fmt.Println("Put is for when the write itself should go through smartcache: it calls your")
	fmt.Println("writer function to persist the value to the source of truth, then caches exactly")
	fmt.Println("the value writer returned. Unlike Get's loader, writer is never deduplicated —")
	fmt.Println("every Put call performs its own write, since dropping a concurrent write would")
	fmt.Println("silently lose data.")
	newUser := &User{ID: "u_3", Name: "Katherine Johnson"}
	_, outcome, err = users.PutByKey(ctx, "u_3", func(_ context.Context) (*User, error) {
		fmt.Printf("  [DB] writing %s...\n", newUser.ID)
		db.rows[newUser.ID] = newUser
		return newUser, nil
	})
	must(err)
	fmt.Printf("Outcome: %s  (writer ran and the value it returned was cached in Redis)\n\n", outcome)

	user, outcome, err = users.GetByKey(ctx, "u_3", loader)
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (served from what Put cached; the loader above was never invoked)\n\n", outcome)

	fmt.Println("=== Step 6: Evict \"u_1\" (the row changed outside your code) ===")
	fmt.Println("Evict touches only Redis. It deletes the entry right away and never calls your")
	fmt.Println("source of truth. Use it when a row changed somewhere your code does not control, so")
	fmt.Println("the stale entry must go. The next Get for this key is a cold read again.")
	must(users.EvictByKey(ctx, "u_1"))
	user, outcome, err = readUser(ctx, users, db, "u_1")
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (Evict forced this back to a cache miss)\n\n", outcome)

	fmt.Println("=== Step 7: DeleteByKey \"u_1\" (delete the row through your source of truth) ===")
	fmt.Println("DeleteByKey runs your deleter first. The Redis entry is evicted only after the deleter")
	fmt.Println("succeeds, so Redis never forgets a row that still exists in the database.")
	outcome, err = users.DeleteByKey(ctx, "u_1", db.deleter("u_1"))
	must(err)
	fmt.Printf("Outcome: %s  (the row is gone and the Redis entry was evicted)\n", outcome)
	_, outcome, err = readUser(ctx, users, db, "u_1")
	fmt.Printf("Next Get: err=%v, outcome=%s  (a cold read; the row is gone, so the source reports not found)\n", err, outcome)
	fmt.Println("Now a deleter that fails. We read u_5 into Redis first, so there is an entry to keep.")
	user, outcome, err = readUser(ctx, users, db, "u_5")
	must(err)
	fmt.Printf("Result: %+v\n", *user)
	fmt.Printf("Outcome: %s  (cached in Redis, so the next Get needs no database call)\n", outcome)
	failure := errors.New("database connection reset")
	_, err = users.DeleteByKey(ctx, "u_5", func(context.Context) error {
		fmt.Println("  [DB] deleting u_5... connection reset")
		return failure
	})
	fmt.Printf("Returned error is the deleter's own error: %v\n", errors.Is(err, failure))
	fmt.Println("The deleter failed, so the outcome is a placeholder and none is printed here.")
	user, outcome, err = readUser(ctx, users, db, "u_5")
	must(err)
	fmt.Printf("Next Get: outcome=%s  (the entry is still a Hit; nothing was evicted)\n\n", outcome)

	fmt.Println("=== Step 8: Delete(val, deleter) for \"u_2\" (the value-derived form) ===")
	fmt.Println("Delete takes the value instead of a key. The key comes from User.CacheUniqueKey(), and")
	fmt.Println("the deleter runs before any eviction, exactly as in DeleteByKey.")
	outcome, err = users.Delete(ctx, &User{ID: "u_2"}, db.deleter("u_2"))
	must(err)
	fmt.Printf("Outcome: %s\n", outcome)
	_, outcome, err = readUser(ctx, users, db, "u_2")
	fmt.Printf("Next Get: err=%v, outcome=%s  (a cold read)\n\n", err, outcome)

	fmt.Println("=== Step 9: DeleteManyByKey (the keys deleter returns the keys it removed) ===")
	fmt.Println("Think of a DELETE ... RETURNING id statement. The keys deleter removes the rows and")
	fmt.Println("returns their keys, and only those keys are evicted from Redis.")
	outcome, err = users.DeleteManyByKey(ctx, func(context.Context) ([]string, error) {
		fmt.Println("  [DB] DELETE ... WHERE id IN ('u_3', 'u_5') RETURNING id")
		delete(db.rows, "u_3")
		delete(db.rows, "u_5")
		return []string{"u_3", "u_5"}, nil
	})
	must(err)
	fmt.Printf("Outcome: %s\n", outcome)
	for _, id := range []string{"u_3", "u_5"} {
		_, outcome, err = readUser(ctx, users, db, id)
		fmt.Printf("Next Get for %s: err=%v, outcome=%s  (a cold read)\n", id, err, outcome)
	}
	fmt.Println()
	fmt.Println("=== Step 10: DeleteByKeyPrefix (one tenant's cache entries, in one call) ===")
	fmt.Println("Two tenant-a rows and one tenant-b row go into Redis with SetByKey.")
	must(users.SetByKey(ctx, "tenant-a::u_1", &User{ID: "tenant-a::u_1", Name: "Ada (tenant A)"}))
	must(users.SetByKey(ctx, "tenant-a::u_2", &User{ID: "tenant-a::u_2", Name: "Grace (tenant A)"}))
	must(users.SetByKey(ctx, "tenant-b::u_1", &User{ID: "tenant-b::u_1", Name: "Ada (tenant B)"}))
	removed, outcome, err := users.DeleteByKeyPrefix(ctx, "tenant-a::", func(context.Context) error {
		fmt.Println("  [DB] DELETE FROM users WHERE tenant = 'tenant-a'")
		return nil
	})
	must(err)
	fmt.Printf("Removed %d Redis entries, outcome: %s\n", removed, outcome)
	neverLoad := func(context.Context) (*User, error) {
		return nil, errors.New("tenant-b::u_1 should be served from Redis")
	}
	tenantB, outcome, err := users.GetByKey(ctx, "tenant-b::u_1", neverLoad)
	must(err)
	fmt.Printf("tenant-b::u_1: %+v, outcome=%s  (untouched by the prefix delete)\n\n", *tenantB, outcome)

	fmt.Println("=== Step 11: GetMany for [\"u_7\", \"u_404\"] (one cold miss, one cached not-found) ===")
	fmt.Println("GetMany batches a read-through lookup over a single Redis MGET: cached keys are")
	fmt.Println("served without touching your database at all; every key that misses Redis is")
	fmt.Println("loaded in ONE call to your batch loader (not one call per key), then each result")
	fmt.Println("is written back to Redis individually.")
	loadManyCalls := 0
	got, err := users.GetManyByKey(ctx, []string{"u_7", "u_404"}, func(ctx context.Context, missing []string) (map[string]*User, error) {
		loadManyCalls++
		fmt.Printf("  [DB] batch-loading %v...\n", missing)
		out := make(map[string]*User, len(missing))
		for _, id := range missing {
			if u, lErr := db.load(ctx, id); lErr == nil {
				out[id] = u
			}
		}
		return out, nil
	})
	must(err)
	fmt.Printf("Batch loader calls: %d (u_7 was loaded in one call; u_404 is a cached not-found)\n", loadManyCalls)
	for _, id := range []string{"u_7", "u_404"} {
		if u, ok := got[id]; ok {
			fmt.Printf("  %s: %+v\n", id, *u)
		} else {
			fmt.Printf("  %s: not found (omitted from the result)\n", id)
		}
	}
	fmt.Println()

	fmt.Println("=== Step 12: Cleanup ===")
	fmt.Println("EvictManyByKey touches only Redis. It clears this example's keys so re-running starts")
	fmt.Println("clean. The stand-in database lives in memory, so it needs no cleanup.")
	must(users.EvictManyByKey(ctx, "u_1", "u_2", "u_3", "u_5", "u_7", "u_404",
		"tenant-a::u_1", "tenant-a::u_2", "tenant-b::u_1"))

	must(mgr.Shutdown(ctx))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func ptrDuration(d time.Duration) *time.Duration { return &d }
