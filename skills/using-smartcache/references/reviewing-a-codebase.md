# Reviewing a codebase

List each `Register` and call site. Check:

- `err` returned without the `ErrCacheFailed` check, or retried.
- Eviction before the database write, or missing on a write path.
- No TTL; a loader returning `(nil, nil)`.
- An alias type without `CacheUniqueKey`.
- `memstore` in production (unread expired entries stay); prefix eviction without SCAN rights.

Report `file:line` with a one-line fix. Edit only when asked.

Source: errors.go, report.go. Docs: docs/error-handling.md
