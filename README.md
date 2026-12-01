---
type: Overview
title: "smartcache"
status: stable
tags:
- readme
stale_after: 2026-12-31
generated:
  by: Tushar Dwivedi
  at: 2026-08-25T00:00:00Z
---

# smartcache

A type-safe Go cache that reads and writes through your database, over Redis, memory, or a store you write.

| Section | What it covers |
|---------|----------------|
| [Install](#install) | Add the module to your project. |
| [Quick start](#quick-start) | Create a manager, register a cache, then set, get and delete. |
| [Errors and your database](#errors-and-your-database) | Your database runs first. A cache failure comes back as `ErrCacheFailed`. |
| [Documentation](#documentation) | Guides and reference pages in `docs/`. |
| [Examples](#examples) | Runnable programs in `examples/`. |
| [License](#license) | MIT |

1. One generic `Cache[T]` reads through the cache. It writes and deletes in your database first, then in the cache.
2. Any store works. `redisstore` and `memstore` are included.
3. Concurrent misses on one key share a single load.
4. Every entry has a TTL, with jitter, so entries written together do not expire together.
5. Your database always runs first, so a cache failure never loses a write.

I wrote about this project on dev.to: [Part 1](https://dev.to/tushar_bytonomics/let-us-talk-about-caching-29f7) and [Part 2](https://dev.to/tushar_bytonomics/let-us-talk-about-caching-part-2-4l4m).

## Install

```bash
go get github.com/Bytonomics/smartcache
```

## Quick start

The full program is in [`examples/quickstart/main.go`](./examples/quickstart/main.go).

1. Create a manager over a store. `memstore` keeps entries in memory.

   ```go
   type User struct {
   	ID   string
   	Name string
   }

   mgr, err := smartcache.NewManager(memstore.New())
   ```

2. Register a cache for one type. Every entry expires after the TTL.

   ```go
   ttl := time.Hour
   users, err := smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{TTL: &ttl})
   ```

3. Set a value you already hold.

   ```go
   err = users.SetByKey(ctx, "u_1", &User{ID: "u_1", Name: "Ada Lovelace"})
   ```

4. Get it. The loader runs only on a miss. Return `smartcache.ErrNotFound` when the row does not exist.

   ```go
   user, outcome, err := users.GetByKey(ctx, "u_1", func(ctx context.Context) (*User, error) {
   	return loadUser(ctx, "u_1") // your database read
   })
   // user.Name is "Ada Lovelace" and outcome is smartcache.Hit
   ```

5. Delete it. Your delete runs first, then the cache entry is removed.

   ```go
   outcome, err = users.DeleteByKey(ctx, "u_1", func(ctx context.Context) error {
   	return deleteUser(ctx, "u_1") // your database delete
   })
   // outcome is smartcache.Deleted
   ```

To use Redis instead of memory, see [Stores](./docs/stores.md).

## Errors and your database

smartcache always runs your database code first. A cache problem never stops it.

If only the cache fails, the method returns your value together with an error that matches `smartcache.ErrCacheFailed`. The value is still valid. Log the error and carry on.

To ignore cache failures completely, build the manager with `smartcache.WithTolerateCacheErrors()`. Database errors are still returned.

See [Error handling](./docs/error-handling.md) for every case.

## Documentation

- [Concepts](./docs/concepts.md): manager, caches, TTL, jitter and stampede protection.
- [Reading](./docs/reading.md): `GetByKey`, `GetManyByKey` and `GetByAlias`.
- [Writing](./docs/writing.md): `PutByKey`, `Put`, `SetByKey` and `Set`.
- [Deleting and evicting](./docs/deleting.md): `Delete*`, `Evict*` and prefix eviction.
- [Alias groups](./docs/alias-groups.md): one value with several lookup keys.
- [Error handling](./docs/error-handling.md): the error rules and how to branch on them.
- [Configuration](./docs/configuration.md): manager options, per-cache options and metrics.
- [Stores](./docs/stores.md): `memstore`, `redisstore`, custom stores and codecs.
- [API reference](./docs/reference.md): every method, outcome and error.
- [Alias cache design](./docs/1-alias-cache-design.md) and [bloom-filter routing notes](./docs/2-future-bloom-filter-routing.md): design records.

## Examples

Runnable programs live in [`examples/`](./examples). It is its own Go module, so it never touches the dependencies of the library.

```bash
cd examples
make deps            # first time only
make run-quickstart  # no infrastructure needed
make run-memstore    # no infrastructure needed

docker run --rm -p 6379:6379 redis:7
make run-redisstore  # needs the Redis above
```

## License

MIT
