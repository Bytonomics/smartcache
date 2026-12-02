---
name: using-smartcache
description: Use SmartCache (github.com/Bytonomics/smartcache), a typed Go cache, when a project requires it, when adding Go caching, or when reviewing code that uses GetByKey, PutByKey, DeleteByKey or ErrCacheFailed.
---

Your callback (loader, writer, deleter) runs first, then the cache updates.
A cache failure returns a valid result and an error matching `ErrCacheFailed`. The callback's change stands.

```go
if err != nil && !errors.Is(err, smartcache.ErrCacheFailed) { return err }
```

Source: cache.go, delete.go, manager.go. Docs: https://github.com/Bytonomics/smartcache/tree/main/docs
