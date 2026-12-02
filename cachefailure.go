package smartcache

import (
	"context"
	"errors"
	"fmt"
)

// CacheOperation names the step of the Cache layer that failed. Every CacheFailure carries one.
type CacheOperation string

const (
	// OperationRead is a failed read of an Entry from the Store, including a failed batch read.
	OperationRead CacheOperation = "read"
	// OperationWrite is a failed write of an Entry to the Store.
	OperationWrite CacheOperation = "write"
	// OperationEvict is a failed removal of an Entry from the Store, by Key, Alias or Key prefix.
	OperationEvict CacheOperation = "evict"
	// OperationEncode is a failed encode of a Cached entity by the Codec.
	OperationEncode CacheOperation = "encode"
	// OperationDecode is a failed decode of an Entry by the Codec.
	OperationDecode CacheOperation = "decode"
	// OperationKey is a failed derivation of a Key from the CacheUniqueKey of a Cached entity.
	OperationKey CacheOperation = "key"
)

// CacheFailure describes one Cache failure that a Manager tolerates. It carries no Key.
type CacheFailure struct {
	// CacheName is the name the Cache was registered under.
	CacheName string
	// Operation is the step that failed. When one method reports several failures, it is the first of them.
	Operation CacheOperation
	// Err matches ErrCacheFailed and wraps the cause. The Callback succeeded, so the value is valid.
	Err error
}

// CacheFailureHandler is the function a Manager calls for each Cache failure it tolerates. The Cache calls it
// synchronously on the Caller's goroutine, once for every failed operation. The handler must be fast and must not
// panic, because the library does not recover from a panic.
type CacheFailureHandler func(ctx context.Context, failure CacheFailure)

// cacheFailureError is the error that cacheFailure returns. It keeps the operation, so resolve can report it.
type cacheFailureError struct {
	op    CacheOperation
	cause error
}

// Error returns the text of ErrCacheFailed, the operation and the cause.
func (e *cacheFailureError) Error() string {
	return fmt.Sprintf("%v: %s: %v", ErrCacheFailed, e.op, e.cause)
}

// Unwrap exposes ErrCacheFailed and the cause to errors.Is and errors.As.
func (e *cacheFailureError) Unwrap() []error {
	return []error{ErrCacheFailed, e.cause}
}

// cacheFailureOperation returns the operation of the first cache failure in err. It returns "" when err holds none,
// which cannot happen for an error that resolve receives.
func cacheFailureOperation(err error) CacheOperation {
	var failure *cacheFailureError
	if errors.As(err, &failure) {
		return failure.op
	}
	return ""
}
