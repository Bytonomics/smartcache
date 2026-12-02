package smartcache_test

import (
	"errors"
	"fmt"
	"testing"
)

// uncomparableErr is an error whose dynamic type cannot be compared with ==.
type uncomparableErr []string

// Error returns a fixed text.
func (uncomparableErr) Error() string { return "uncomparable" }

// TestSameError verifies that sameError accepts only the identical error: an error that wraps the target with the
// same text, a copy with the same text, and an uncomparable error are all rejected without a panic.
func TestSameError(t *testing.T) {
	base := errors.New("boom")
	bad := uncomparableErr{"a"}
	tests := []struct {
		name string
		got  error
		want error
		same bool
	}{
		{name: "same pointer", got: base, want: base, same: true},
		{name: "both nil", got: nil, want: nil, same: true},
		{name: "got nil", got: nil, want: base, same: false},
		{name: "want nil", got: base, want: nil, same: false},
		{name: "another error with the same text", got: errors.New("boom"), want: base, same: false},
		{name: "error that wraps the target and keeps the text", got: fmt.Errorf("%w", base), want: base, same: false},
		{name: "error that wraps the target with context", got: fmt.Errorf("ctx: %w", base), want: base, same: false},
		{name: "uncomparable on both sides", got: bad, want: bad, same: false},
		{name: "uncomparable on one side", got: bad, want: base, same: false},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			if got := sameError(tc.got, tc.want); got != tc.same {
				t.Errorf("sameError(%v, %v) = %v, want %v", tc.got, tc.want, got, tc.same)
			}
		})
	}
}
