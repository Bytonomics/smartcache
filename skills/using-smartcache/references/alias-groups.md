# Alias groups

One record, several lookup keys (id, email). `T` implements `CacheUniqueKey() string`.

```go
users, _ := smartcache.RegisterAliasGroup[User](mgr, "user", &smartcache.EntityOptions{TTL: &ttl})
email := smartcache.AliasRef{Field: "email", Value: "a@x.io"}
u, _, err := users.GetByAlias(ctx, email, loadByEmail) // read through
users.PutAliased(ctx, u.ID, email, writer)             // database, then cache
users.DeleteByAlias(ctx, email, deleter)               // database, then evict
```

- Also `SetAliased`, `EvictByAlias`. A `Register` cache returns `ErrNotAliasGroup`.
- `AliasColocated` (default): one Redis slot per record, atomic, hot-slot risk.
- `AliasSharded`: no hot slot, weaker cross-key atomicity.

Source: alias.go, alias_cache.go. Docs: docs/alias-groups.md
