---
name: using-smartcache
description: Use SmartCache (github.com/Bytonomics/smartcache), a typed Go cache, when a project requires it, when adding Go caching, or when reviewing code that calls GetByKey, PutByKey, DeleteByKey or handles ErrCacheFailed.
---

# Using SmartCache

Your callback (loader, writer, deleter) runs first, then the cache updates.
A cache failure returns an error matching `ErrCacheFailed` with a valid result. The database change stands. The library never logs.

```go
if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) { return err }
```

references/: using-the-cache, features, alias-groups, reviewing-a-codebase, testing-your-caches.

Source: cache.go, delete.go, manager.go. Docs: https://github.com/Bytonomics/smartcache/tree/main/docs
