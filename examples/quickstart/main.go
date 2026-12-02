// Command quickstart is the smallest complete smartcache program: create a manager, register a cache, then
// set, get, and delete one value. It needs no external infrastructure:
//
//	go run ./examples/quickstart
package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// User is the cached type. Any type works.
type User struct {
	ID   string
	Name string
}

func main() {
	ctx := context.Background()

	// 1. Create a manager over a store. memstore keeps entries in memory.
	mgr, err := smartcache.NewManager(memstore.New())
	if err != nil {
		panic(err)
	}

	// 2. Register a cache for one type. Every entry expires after the TTL.
	ttl := time.Hour
	users, err := smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{TTL: &ttl})
	if err != nil {
		panic(err)
	}

	// source is a stand-in for the source of truth.
	source := map[string]*User{"u_1": {ID: "u_1", Name: "Ada Lovelace"}}
	load := func(context.Context) (*User, error) {
		user, ok := source["u_1"]
		if !ok {
			return nil, smartcache.ErrNotFound
		}
		return user, nil
	}

	// 3. Set: put a value you already hold into the cache.
	if err := users.SetByKey(ctx, "u_1", source["u_1"]); err != nil {
		panic(err)
	}

	// 4. Get: a cached value is returned without calling load.
	user, outcome, err := users.GetByKey(ctx, "u_1", load)
	if err != nil {
		panic(err)
	}
	fmt.Println(user.Name, outcome) // Ada Lovelace Hit

	// 5. Delete: run your delete first, then remove the cache entry.
	outcome, err = users.DeleteByKey(ctx, "u_1", func(context.Context) error {
		delete(source, "u_1")
		return nil
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(outcome) // Deleted

	// The entry is gone, so Get calls load, and the source of truth reports not found.
	_, _, err = users.GetByKey(ctx, "u_1", load)
	fmt.Println(errors.Is(err, smartcache.ErrNotFound)) // true
}
