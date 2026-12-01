# Using the cache

```go
ttl := time.Hour
users, err := smartcache.Register[User](mgr, "user", &smartcache.EntityOptions{TTL: &ttl}) // mgr: smartcache.NewManager(memstore.New())
u, _, err := users.GetByKey(ctx, id, func(ctx context.Context) (*User, error) { return repo.Find(ctx, id) })
```

| Intent | Method |
|---|---|
| Read one | `GetByKey(ctx, key, loader)` |
| Read many | `GetManyByKey(ctx, keys, loadMissing)` |
| Write database, then cache | `PutByKey(ctx, key, writer)` |
| Cache a value you hold | `SetByKey(ctx, key, val)` |
| Delete database, then evict | `DeleteByKey(ctx, key, deleter)` |
| Evict only | `EvictByKey(ctx, key)` |

- Missing row: return `smartcache.ErrNotFound`, never `(nil, nil)`.
- `Put`, `Set`, `Evict`, `Delete` need `CacheUniqueKey() string`.
- `ErrCacheFailed`: log a warning, use the value.
- Caller bugs (bare): `ErrNilValue`, `ErrNilCallback`, `ErrNotAliasGroup`, `ErrNotUniqueKeyed`, `ErrEmptyKeyPrefix`, `ErrWildcardKeyPrefix`.
- `Outcome` is for metrics. Branch on `err`.

Not provided: stale serving, cross-process load dedupe, bounded memory.

Source: cache.go, delete.go, errors.go. Docs: docs/reading.md, error-handling.md
