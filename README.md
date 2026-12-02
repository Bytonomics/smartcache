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

A type-safe Go cache in front of your source of truth. Reads fill the cache. Writes and deletes reach the source of truth first. It runs over Redis, memory, or a store you write.

**Ask an AI about SmartCache:** <a href="https://chatgpt.com/?q=I%20am%20evaluating%20SmartCache%20%28https%3A%2F%2Fgithub.com%2FBytonomics%2Fsmartcache%29%2C%20a%20type-safe%20Go%20cache%20library%20with%20read-through%20reads%2C%20source-of-truth-first%20writes%20and%20deletes%2C%20alias%20groups%20for%20one%20record%20under%20several%20keys%2C%20and%20in-memory%20and%20Redis%20stores.%20Read%20its%20README%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2FREADME.md%20and%20the%20pages%20it%20links%20under%20docs%2F%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2Fdocs%2F%20%28start%20with%20concepts.md%2C%20reading.md%2C%20writing.md%2C%20deleting.md%2C%20error-handling.md%2C%20stores.md%20and%20reference.md%29%2C%20follow%20the%20links%20they%20list%2C%20then%20answer%20in%20four%20short%20sections.%0A1.%20What%20it%20is%3A%20what%20SmartCache%20does%20and%20who%20it%20is%20for.%0A2.%20What%20I%20can%20do%20with%20it%3A%20concrete%20things%20I%20can%20build%2C%20for%20example%20read-through%20caching%20of%20source-of-truth%20rows%2C%20evicting%20after%20writes%20and%20deletes%2C%20caching%20one%20record%20under%20several%20lookup%20keys%2C%20and%20removing%20every%20entry%20that%20shares%20a%20key%20prefix.%0A3.%20How%20it%20compares%3A%20how%20it%20differs%20from%20hand-written%20cache-aside%20code%20in%20Go%2C%20and%20what%20it%20does%20not%20do%20yet%20%28see%20roadmap.md%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2Froadmap.md%29.%20Do%20not%20quote%20benchmark%20numbers%2C%20none%20are%20published.%0A4.%20Getting%20started%3A%20how%20I%20would%20add%20it%20to%20a%20Go%20project."><img src=".github/assets/ai/chatgpt.svg" width="20" height="20" alt=""> ChatGPT</a>&nbsp;&nbsp;&nbsp;<a href="https://claude.ai/new?q=I%20am%20evaluating%20SmartCache%20%28https%3A%2F%2Fgithub.com%2FBytonomics%2Fsmartcache%29%2C%20a%20type-safe%20Go%20cache%20library%20with%20read-through%20reads%2C%20source-of-truth-first%20writes%20and%20deletes%2C%20alias%20groups%20for%20one%20record%20under%20several%20keys%2C%20and%20in-memory%20and%20Redis%20stores.%20Read%20its%20README%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2FREADME.md%20and%20the%20pages%20it%20links%20under%20docs%2F%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2Fdocs%2F%20%28start%20with%20concepts.md%2C%20reading.md%2C%20writing.md%2C%20deleting.md%2C%20error-handling.md%2C%20stores.md%20and%20reference.md%29%2C%20follow%20the%20links%20they%20list%2C%20then%20answer%20in%20four%20short%20sections.%0A1.%20What%20it%20is%3A%20what%20SmartCache%20does%20and%20who%20it%20is%20for.%0A2.%20What%20I%20can%20do%20with%20it%3A%20concrete%20things%20I%20can%20build%2C%20for%20example%20read-through%20caching%20of%20source-of-truth%20rows%2C%20evicting%20after%20writes%20and%20deletes%2C%20caching%20one%20record%20under%20several%20lookup%20keys%2C%20and%20removing%20every%20entry%20that%20shares%20a%20key%20prefix.%0A3.%20How%20it%20compares%3A%20how%20it%20differs%20from%20hand-written%20cache-aside%20code%20in%20Go%2C%20and%20what%20it%20does%20not%20do%20yet%20%28see%20roadmap.md%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2Froadmap.md%29.%20Do%20not%20quote%20benchmark%20numbers%2C%20none%20are%20published.%0A4.%20Getting%20started%3A%20how%20I%20would%20add%20it%20to%20a%20Go%20project."><img src=".github/assets/ai/claude.svg" width="20" height="20" alt=""> Claude</a>&nbsp;&nbsp;&nbsp;<a href="https://www.perplexity.ai/search?q=I%20am%20evaluating%20SmartCache%20%28https%3A%2F%2Fgithub.com%2FBytonomics%2Fsmartcache%29%2C%20a%20type-safe%20Go%20cache%20library%20with%20read-through%20reads%2C%20source-of-truth-first%20writes%20and%20deletes%2C%20alias%20groups%20for%20one%20record%20under%20several%20keys%2C%20and%20in-memory%20and%20Redis%20stores.%20Read%20its%20README%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2FREADME.md%20and%20the%20pages%20it%20links%20under%20docs%2F%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2Fdocs%2F%20%28start%20with%20concepts.md%2C%20reading.md%2C%20writing.md%2C%20deleting.md%2C%20error-handling.md%2C%20stores.md%20and%20reference.md%29%2C%20follow%20the%20links%20they%20list%2C%20then%20answer%20in%20four%20short%20sections.%0A1.%20What%20it%20is%3A%20what%20SmartCache%20does%20and%20who%20it%20is%20for.%0A2.%20What%20I%20can%20do%20with%20it%3A%20concrete%20things%20I%20can%20build%2C%20for%20example%20read-through%20caching%20of%20source-of-truth%20rows%2C%20evicting%20after%20writes%20and%20deletes%2C%20caching%20one%20record%20under%20several%20lookup%20keys%2C%20and%20removing%20every%20entry%20that%20shares%20a%20key%20prefix.%0A3.%20How%20it%20compares%3A%20how%20it%20differs%20from%20hand-written%20cache-aside%20code%20in%20Go%2C%20and%20what%20it%20does%20not%20do%20yet%20%28see%20roadmap.md%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2Froadmap.md%29.%20Do%20not%20quote%20benchmark%20numbers%2C%20none%20are%20published.%0A4.%20Getting%20started%3A%20how%20I%20would%20add%20it%20to%20a%20Go%20project."><img src=".github/assets/ai/perplexity.svg" width="20" height="20" alt=""> Perplexity</a>&nbsp;&nbsp;&nbsp;<a href="https://grok.com/?q=I%20am%20evaluating%20SmartCache%20%28https%3A%2F%2Fgithub.com%2FBytonomics%2Fsmartcache%29%2C%20a%20type-safe%20Go%20cache%20library%20with%20read-through%20reads%2C%20source-of-truth-first%20writes%20and%20deletes%2C%20alias%20groups%20for%20one%20record%20under%20several%20keys%2C%20and%20in-memory%20and%20Redis%20stores.%20Read%20its%20README%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2FREADME.md%20and%20the%20pages%20it%20links%20under%20docs%2F%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2Fdocs%2F%20%28start%20with%20concepts.md%2C%20reading.md%2C%20writing.md%2C%20deleting.md%2C%20error-handling.md%2C%20stores.md%20and%20reference.md%29%2C%20follow%20the%20links%20they%20list%2C%20then%20answer%20in%20four%20short%20sections.%0A1.%20What%20it%20is%3A%20what%20SmartCache%20does%20and%20who%20it%20is%20for.%0A2.%20What%20I%20can%20do%20with%20it%3A%20concrete%20things%20I%20can%20build%2C%20for%20example%20read-through%20caching%20of%20source-of-truth%20rows%2C%20evicting%20after%20writes%20and%20deletes%2C%20caching%20one%20record%20under%20several%20lookup%20keys%2C%20and%20removing%20every%20entry%20that%20shares%20a%20key%20prefix.%0A3.%20How%20it%20compares%3A%20how%20it%20differs%20from%20hand-written%20cache-aside%20code%20in%20Go%2C%20and%20what%20it%20does%20not%20do%20yet%20%28see%20roadmap.md%20at%20https%3A%2F%2Fraw.githubusercontent.com%2FBytonomics%2Fsmartcache%2Fmain%2Froadmap.md%29.%20Do%20not%20quote%20benchmark%20numbers%2C%20none%20are%20published.%0A4.%20Getting%20started%3A%20how%20I%20would%20add%20it%20to%20a%20Go%20project."><img src=".github/assets/ai/grok.svg" width="20" height="20" alt=""> Grok</a>

**Using an AI coding agent?** Install the SmartCache skill:

```bash
npx skills add Bytonomics/smartcache
```

It needs Node.js 22.20 or later and installs into the current project. Add `-g` for all projects. Pin a release with `npx skills add Bytonomics/smartcache@v0.1.0`. See [Using SmartCache with an AI agent](./docs/ai-agents.md).

| Section | What it covers |
|---------|----------------|
| [Install](#install) | Add the module to your project. |
| [Quick start](#quick-start) | Create a manager, register a cache, then set, get and delete. |
| [Errors and your source of truth](#errors-and-your-source-of-truth) | Your callback runs first. A cache failure comes back as `ErrCacheFailed`. |
| [Documentation](#documentation) | Guides and reference pages in `docs/`. |
| [AI agents](./docs/ai-agents.md) | Install the SmartCache skill and prompts to try. |
| [Examples](#examples) | Runnable programs in `examples/`. |
| [License](#license) | MIT |

1. One generic `Cache[T]` reads through the cache. It writes and deletes in the source of truth first, then in the cache.
2. Any store works. `redisstore` and `memstore` are included.
3. Concurrent misses on one key share a single load.
4. Every entry has a TTL, with jitter, so entries written together do not expire together.
5. Your callback always runs first, so a cache failure never loses a write.
6. Time and randomness are injectable. A `Clock` and a `RandomSource` make loader timing, jitter and in-memory expiry deterministic in tests.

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
   	return loadUser(ctx, "u_1") // your source of truth read
   })
   // user.Name is "Ada Lovelace" and outcome is smartcache.Hit
   ```

5. Delete it. Your delete runs first, then the cache entry is removed.

   ```go
   outcome, err = users.DeleteByKey(ctx, "u_1", func(ctx context.Context) error {
   	return deleteUser(ctx, "u_1") // your source of truth delete
   })
   // outcome is smartcache.Deleted
   ```

To use Redis instead of memory, see [Stores](./docs/stores.md).

## Errors and your source of truth

smartcache always runs your callback first. A cache failure never stops it.

If only the cache fails, the method returns your value together with an error that matches `smartcache.ErrCacheFailed`. The value is still valid. Log the error and carry on.

To tolerate cache failures, build the manager with `smartcache.WithTolerateCacheFailures(handler)`. The handler is required. It receives each cache failure once, with the cache name, the failed operation and the error, and the call returns nil. Callback errors and argument errors are still returned and never reach the handler. The handler runs on your goroutine, so keep it fast and never panic in it.

```go
mgr, err := smartcache.NewManager(memstore.New(),
	smartcache.WithTolerateCacheFailures(func(ctx context.Context, f smartcache.CacheFailure) {
		log.Printf("cache %s failed at %s: %v", f.CacheName, f.Operation, f.Err)
	}))
```

`smartcache.WithClock` and `smartcache.WithRandomSource` replace the default `SystemClock` and the `crypto/rand` source of jitter. `memstore.WithClock` makes the in-memory store expire entries by a clock you control.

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
- [Using SmartCache with an AI agent](./docs/ai-agents.md): install the skill and prompts to try.
- [Alias cache design](./docs/1-alias-cache-design.md) and [bloom-filter routing notes](./docs/2-future-bloom-filter-routing.md): design records.
- [Design](./docs/design.md): the scenarios, rules, seams and checks, with the test that proves each rule.
- [Glossary](./GLOSSARY.md): the vocabulary of the library.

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
