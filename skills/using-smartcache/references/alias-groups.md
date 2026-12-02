# Alias groups

One record, several lookup keys (id, email). `T` implements `CacheUniqueKey() string`.

```go
users, _ := smartcache.RegisterAliasGroup[User](mgr, "user", &smartcache.EntityOptions{TTL: &ttl})
email := smartcache.AliasRef{Field: "email", Value: "a@x.io"}
u, _, err := users.GetByAlias(ctx, email, loadByEmail)
users.PutAliased(ctx, u.ID, email, writer)
users.DeleteByAlias(ctx, email, deleter)
```

- Also `SetAliased`, `EvictByAlias`. A `Register` cache returns `ErrNotAliasGroup`.
- An empty `Field` or `Value` returns `ErrEmptyAlias`.
- `AliasColocated` (default): one Redis slot per cache, atomic, hot-slot risk.
- `AliasSharded`: one slot per record, no hot slot, weaker atomicity.

Source: alias.go, alias_cache.go. Docs: docs/alias-groups.md
