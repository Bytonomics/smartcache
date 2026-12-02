package smartcache

import "errors"

var (
	// ErrStoreMiss is returned by CacheStore.Get when the key is absent. It is an
	// internal miss signal that Cache[T] handles; it is never surfaced to callers.
	ErrStoreMiss = errors.New("smartcache: store miss")

	// ErrNotFound is the sentinel a Loader returns (or wraps) to signal a cacheable
	// "does not exist". When negative caching is enabled Cache[T] remembers it
	// briefly and returns it from Get.
	ErrNotFound = errors.New("smartcache: not found")

	// ErrInvalidTTL is returned by Register when the resolved TTL <= 0 and
	// AllowInfinite is false.
	ErrInvalidTTL = errors.New("smartcache: TTL must be > 0 (set AllowInfinite for no expiry)")

	// ErrPointerType is the value Register panics with when T is itself a pointer
	// type. Cache[T] already returns *T from every method; T being a pointer
	// too makes that a double pointer (e.g. **User), which opens a hole where
	// a non-nil outer pointer can wrap a nil inner one — silently violating
	// the "a successful Get/Put never returns nil" guarantee the rest of this
	// package relies on. This is a programming error at the call site
	// (Register[*User] instead of Register[User]), not a runtime condition, so
	// Register panics with it instead of returning it.
	ErrPointerType = errors.New("smartcache: T must not itself be a pointer type")

	// ErrNilValue is returned whenever a nil value would enter or leave the cache. Put, PutByKey, and PutAliased
	// return it when the writer returns (nil, nil). Set, SetByKey, SetAliased, and Delete return it when they are
	// passed a nil value. GetByKey and GetByAlias return it when the loader returns (nil, nil), and GetManyByKey
	// returns it when loadMissing returns a nil entry for a key. A missing value is signalled with ErrNotFound (or
	// by leaving a key out of the GetManyByKey map), never with nil. The cache never stores nil, so this is a
	// contract violation by the caller's callback, not a cacheable state, and nothing is cached when it is returned.
	ErrNilValue = errors.New("smartcache: nil value (a callback returned no value, or a nil value was passed)")

	// ErrNilStore is returned by NewManager when the CacheStore is nil.
	ErrNilStore = errors.New("smartcache: store must not be nil")

	// ErrNilClock is returned by WithClock when the Clock is nil.
	ErrNilClock = errors.New("smartcache: clock must not be nil")

	// ErrNilRandomSource is returned by WithRandomSource when the RandomSource is nil.
	ErrNilRandomSource = errors.New("smartcache: random source must not be nil")

	// ErrNilCacheFailureHandler is returned by WithTolerateCacheFailures when the CacheFailureHandler is nil.
	ErrNilCacheFailureHandler = errors.New("smartcache: cache failure handler must not be nil")

	// ErrEmptyName is returned by Register when the cache name is empty. The name
	// is required: it is both the metric name and the default Namespace.
	ErrEmptyName = errors.New("smartcache: cache name must not be empty")

	// ErrDuplicateName is returned by Register when a cache name is already
	// registered on the manager. Each registered cache must have a unique name.
	ErrDuplicateName = errors.New("smartcache: cache name already registered")

	// ErrEmptyNamespace is returned by Register when EntityOptions.Namespace is explicitly
	// set to an empty string. Namespace namespaces every key this cache stores; an empty
	// namespace would collide with any other cache that also opts out of namespacing.
	ErrEmptyNamespace = errors.New("smartcache: namespace must not be empty")

	// ErrInvalidJitterFraction is returned by Register when the resolved jitter
	// fraction is outside [0, 1). Zero disables jitter.
	ErrInvalidJitterFraction = errors.New("smartcache: jitter fraction must be in [0, 1)")

	// ErrNotAliasGroup is returned when an alias-only method (GetByAlias, PutAliased,
	// SetAliased, EvictByAlias) is called on a cache that was not created with
	// RegisterAliasGroup.
	ErrNotAliasGroup = errors.New("smartcache: cache is not an alias group")

	// ErrEmptyAlias is returned by GetByAlias, PutAliased, SetAliased, EvictByAlias and DeleteByAlias when
	// AliasRef.Field or AliasRef.Value is empty. It is an argument error: it is returned bare before any
	// Callback or Store work, it never matches ErrCacheFailed, and tolerating cache failures does not hide it.
	ErrEmptyAlias = errors.New("smartcache: alias field and value must not be empty")

	// ErrAliasingNotSupported is used in the RegisterAliasGroup panic when the manager's
	// store does not implement AliasCacheStore.
	ErrAliasingNotSupported = errors.New("smartcache: store does not implement AliasCacheStore")

	// ErrNotUniqueKeyed is returned by the value-derived methods (Put/Set/Evict/Delete that take a
	// value instead of a key) when the cached type T does not implement UniqueKeyed. The *ByKey
	// variants (GetByKey/PutByKey/SetByKey/EvictByKey/EvictManyByKey/GetManyByKey) work for any T.
	ErrNotUniqueKeyed = errors.New("smartcache: value type does not implement UniqueKeyed (CacheUniqueKey() string)")

	// ErrEmptyKeyPrefix is returned by EvictByKeyPrefix when keyPrefix is empty. An empty prefix
	// would match every entry of the cache, so it is rejected instead of silently flushing it.
	ErrEmptyKeyPrefix = errors.New("smartcache: key prefix must not be empty")

	// ErrPrefixEvictNotSupported is returned by EvictByKeyPrefix when the manager's store (or, for an
	// alias-group cache, its AliasOps) does not implement prefix eviction. EvictByKeyPrefix returns it
	// bare. DeleteByKeyPrefix runs its deleter first and then returns it together with ErrCacheFailed.
	ErrPrefixEvictNotSupported = errors.New("smartcache: store does not support prefix eviction")

	// ErrWildcardKeyPrefix is returned by EvictByKeyPrefix when keyPrefix contains the wildcard '*'. A key prefix is always literal; rejecting '*' means a caller can never ask for a pattern.
	ErrWildcardKeyPrefix = errors.New("smartcache: key prefix must not contain the wildcard '*'")

	// ErrCacheFailed marks a failure in the cache layer only. Guarantee: if errors.Is(err, ErrCacheFailed) then the
	// callback succeeded and the returned value is valid. A source-of-truth error (or ErrNotFound) is returned alone and
	// never matches ErrCacheFailed. A callback must not return an error wrapping ErrCacheFailed, because it would be
	// returned unchanged. With the Manager tolerating cache failures, the call returns nil for a cache failure after
	// the handler runs.
	ErrCacheFailed = errors.New("smartcache: cache layer failed")

	// ErrNilCallback is returned when a caller-supplied callback argument is nil. It covers loader (GetByKey,
	// GetByAlias), loadMissing (GetManyByKey), writer (PutByKey, Put, PutAliased), deleter (DeleteByKey,
	// Delete, DeleteByAlias, DeleteByKeyPrefix), and keysDeleter (DeleteManyByKey). The returned error wraps
	// this sentinel as fmt.Errorf("%w: %s passed to %s", ErrNilCallback, argument, method), for example
	// "smartcache: nil callback: loader passed to GetByKey". It is an argument error: it is returned before any
	// source-of-truth or cache work, it never matches ErrCacheFailed, and it is returned the same way whether or not
	// the Manager tolerates cache failures.
	ErrNilCallback = errors.New("smartcache: nil callback")
)
