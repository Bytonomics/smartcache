package smartcache_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// propRun performs one method with a store that fails every operation, a callback that returns cb, and the given
// tolerance. It returns the error the method returned.
type propRun func(t *testing.T, tolerate bool, cb error) error

// propPlain registers a plain sample cache over store with the tolerance set.
func propPlain(t *testing.T, store smartcache.CacheStore, tolerate bool) *smartcache.Cache[sample] {
	t.Helper()
	mgr, err := smartcache.NewManager(store, tolOption(tolerate)...)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[sample](mgr, "prop", &smartcache.EntityOptions{TTL: ptr(time.Minute), NegativeTTL: ptr(time.Minute)})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return c
}

// propUser registers a plain aliasUser cache over store with the tolerance set.
func propUser(t *testing.T, store smartcache.CacheStore, tolerate bool) *smartcache.Cache[aliasUser] {
	t.Helper()
	mgr, err := smartcache.NewManager(store, tolOption(tolerate)...)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.Register[aliasUser](mgr, "prop-user", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return c
}

// propAlias registers an alias-group aliasUser cache over store with the tolerance set.
func propAlias(t *testing.T, store smartcache.AliasCacheStore, tolerate bool) *smartcache.Cache[aliasUser] {
	t.Helper()
	mgr, err := smartcache.NewManager(store, tolOption(tolerate)...)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	c, err := smartcache.RegisterAliasGroup[aliasUser](mgr, "prop-alias", &smartcache.EntityOptions{TTL: ptr(time.Minute)})
	if err != nil {
		t.Fatalf("RegisterAliasGroup: %v", err)
	}
	return c
}

// tolOption returns the manager options for the tolerance setting.
func tolOption(tolerate bool) []smartcache.ManagerOption {
	if tolerate {
		return []smartcache.ManagerOption{smartcache.WithTolerateCacheFailures(ignoreCacheFailure)}
	}
	return nil
}

// pick returns the callback error cb when it is set, and val otherwise. It lets each callback in the table be a
// single return statement.
func pick[T any](cb error, val T) (T, error) {
	if cb != nil {
		var zero T
		return zero, cb
	}
	return val, nil
}

// TestR1_CacheFailure_PropertyCallbackErrorIsNeverWrapped is a property test over every exported Cache method. For
// each method, each callback error, and each tolerance setting, it checks the invariant: whenever the returned
// error matches ErrCacheFailed, the callback succeeded, so the returned value is valid.
func TestR1_CacheFailure_PropertyCallbackErrorIsNeverWrapped(t *testing.T) {
	cause := errors.New("forced cache failure")
	callbackErr := errors.New("forced source of truth failure")
	email := smartcache.AliasRef{Field: "email", Value: "a1@x.com"}
	user := &aliasUser{ID: "app-1::u1", Name: "Ada", Email: "a1@x.com"}
	failAll := func() faultStore {
		return faultStore{CacheStore: memstore.New(), getErr: cause, setErr: cause, delErr: cause}
	}
	failAlias := func(t *testing.T) faultAliasStore {
		return faultAliasStore{AliasCacheStore: delMemAliasStore(t), getErr: cause, putErr: cause, evictErr: cause}
	}
	failPrefix := func() evictPrefixFailingStore {
		return evictPrefixFailingStore{CacheStore: memstore.New(), err: cause}
	}
	cbVariants := []error{nil, smartcache.ErrNotFound, callbackErr, fmt.Errorf("repo: %w", smartcache.ErrNotFound), fmt.Errorf("repo: %w", callbackErr)}

	methods := []struct {
		name string
		run  propRun
	}{
		{name: "GetByKey", run: func(t *testing.T, tol bool, cb error) error {
			c := propPlain(t, failAll(), tol)
			_, _, err := c.GetByKey(context.Background(), "k", func(context.Context) (*sample, error) {
				return pick(cb, &sample{N: 1})
			})
			return err
		}},
		{name: "GetByAlias", run: func(t *testing.T, tol bool, cb error) error {
			c := propAlias(t, failAlias(t), tol)
			_, _, err := c.GetByAlias(context.Background(), email, func(context.Context) (*aliasUser, error) {
				return pick(cb, user)
			})
			return err
		}},
		{name: "GetManyByKey", run: func(t *testing.T, tol bool, cb error) error {
			c := propPlain(t, failAll(), tol)
			_, err := c.GetManyByKey(context.Background(), []string{"k"}, func(context.Context, []string) (map[string]*sample, error) {
				return pick(cb, map[string]*sample{"k": {N: 1}})
			})
			return err
		}},
		{name: "PutByKey", run: func(t *testing.T, tol bool, cb error) error {
			c := propPlain(t, failAll(), tol)
			_, _, err := c.PutByKey(context.Background(), "k", func(context.Context) (*sample, error) {
				return pick(cb, &sample{N: 1})
			})
			return err
		}},
		{name: "Put", run: func(t *testing.T, tol bool, cb error) error {
			c := propUser(t, failAll(), tol)
			_, _, err := c.Put(context.Background(), func(context.Context) (*aliasUser, error) {
				return pick(cb, user)
			})
			return err
		}},
		{name: "PutAliased", run: func(t *testing.T, tol bool, cb error) error {
			c := propAlias(t, failAlias(t), tol)
			_, _, err := c.PutAliased(context.Background(), "app-1::u1", email, func(context.Context) (*aliasUser, error) {
				return pick(cb, user)
			})
			return err
		}},
		{name: "SetByKey", run: func(t *testing.T, tol bool, _ error) error {
			return propUser(t, failAll(), tol).SetByKey(context.Background(), "app-1::u1", user)
		}},
		{name: "Set", run: func(t *testing.T, tol bool, _ error) error {
			return propUser(t, failAll(), tol).Set(context.Background(), user)
		}},
		{name: "SetAliased", run: func(t *testing.T, tol bool, _ error) error {
			return propAlias(t, failAlias(t), tol).SetAliased(context.Background(), "app-1::u1", email, user)
		}},
		{name: "DeleteByKey", run: func(t *testing.T, tol bool, cb error) error {
			_, err := propPlain(t, failAll(), tol).DeleteByKey(context.Background(), "k", deleterOf(cb))
			return err
		}},
		{name: "Delete", run: func(t *testing.T, tol bool, cb error) error {
			_, err := propUser(t, failAll(), tol).Delete(context.Background(), user, deleterOf(cb))
			return err
		}},
		{name: "DeleteManyByKey", run: func(t *testing.T, tol bool, cb error) error {
			_, err := propPlain(t, failAll(), tol).DeleteManyByKey(context.Background(), func(context.Context) ([]string, error) {
				return pick(cb, []string{"k"})
			})
			return err
		}},
		{name: "DeleteByAlias", run: func(t *testing.T, tol bool, cb error) error {
			_, err := propAlias(t, failAlias(t), tol).DeleteByAlias(context.Background(), email, deleterOf(cb))
			return err
		}},
		{name: "DeleteByKeyPrefix", run: func(t *testing.T, tol bool, cb error) error {
			_, _, err := propPlain(t, failPrefix(), tol).DeleteByKeyPrefix(context.Background(), "app-1::", deleterOf(cb))
			return err
		}},
		{name: "EvictByKey", run: func(t *testing.T, tol bool, _ error) error {
			return propPlain(t, failAll(), tol).EvictByKey(context.Background(), "k")
		}},
		{name: "EvictManyByKey", run: func(t *testing.T, tol bool, _ error) error {
			return propPlain(t, failAll(), tol).EvictManyByKey(context.Background(), "k")
		}},
		{name: "Evict", run: func(t *testing.T, tol bool, _ error) error {
			return propUser(t, failAll(), tol).Evict(context.Background(), user)
		}},
		{name: "EvictByAlias", run: func(t *testing.T, tol bool, _ error) error {
			return propAlias(t, failAlias(t), tol).EvictByAlias(context.Background(), email)
		}},
		{name: "EvictByKeyPrefix", run: func(t *testing.T, tol bool, _ error) error {
			_, err := propPlain(t, failPrefix(), tol).EvictByKeyPrefix(context.Background(), "app-1::")
			return err
		}},
	}
	// Methods without a callback never see the callback variants: only the nil callback applies to them.
	withCallback := map[string]bool{
		"GetByKey": true, "GetByAlias": true, "GetManyByKey": true, "PutByKey": true, "Put": true, "PutAliased": true,
		"DeleteByKey": true, "Delete": true, "DeleteManyByKey": true, "DeleteByAlias": true, "DeleteByKeyPrefix": true,
	}
	for i := range methods {
		m := &methods[i]
		t.Run(m.name, func(t *testing.T) {
			variants := []error{nil}
			if withCallback[m.name] {
				variants = cbVariants
			}
			for _, cb := range variants {
				for _, tolerate := range []bool{false, true} {
					err := m.run(t, tolerate, cb)
					if errors.Is(err, smartcache.ErrCacheFailed) && cb != nil {
						t.Errorf("tolerate=%v callback error %q: returned %q, which matches ErrCacheFailed; a failed callback must never match it", tolerate, cb, err)
					}
				}
			}
		})
	}
}

// deleterOf returns a Deleter that returns cb. A nil cb is a successful deleter.
func deleterOf(cb error) smartcache.Deleter {
	return func(context.Context) error { return cb }
}
