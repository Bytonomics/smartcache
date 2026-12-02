# Testing your caches

Table rows over `memstore.New()`: hit, miss then load, `ErrNotFound`, callback error, cache failure.

```go
type downStore struct{ smartcache.CacheStore }

func (downStore) Set(context.Context, string, []byte, time.Duration) error { return errors.New("down") }
// NewManager(downStore{memstore.New()}); GetByKey: ErrCacheFailed and a non-nil value
```

`WithClock`, `WithRandomSource`, `memstore.WithClock` fix time and jitter. Default: `SystemClock`.

Source: examples/quickstart/main.go, failure_contract_test.go
