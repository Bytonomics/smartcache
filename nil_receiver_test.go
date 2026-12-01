package smartcache_test

import (
	"context"
	"testing"

	"github.com/Bytonomics/smartcache"
)

// TestNilReceiver_PanicsOnUse checks that a nil Cache or Manager is not guarded, so a call on it panics.
func TestNilReceiver_PanicsOnUse(t *testing.T) {
	tests := []struct {
		name string
		call func() error
	}{
		{name: "GetByKey on nil Cache", call: func() error {
			var c *smartcache.Cache[sample]
			_, _, err := c.GetByKey(context.Background(), "k", func(context.Context) (*sample, error) { return nil, nil })
			return err
		}},
		{name: "Register on nil Manager", call: func() error {
			var m *smartcache.Manager
			_, err := smartcache.Register[sample](m, "name", nil)
			return err
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("call did not panic on a nil receiver")
				}
			}()
			if err := tc.call(); err != nil {
				t.Logf("call returned %v instead of panicking", err)
			}
		})
	}
}
