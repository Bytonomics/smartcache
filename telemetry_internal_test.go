package smartcache

import (
	"reflect"
	"testing"
)

// TestResolveOTLP_Headers verifies resolveOTLP copies Headers into a new map,
// leaves the field nil when no headers are set, and rejects an empty key.
func TestResolveOTLP_Headers(t *testing.T) {
	url := "localhost:4317"

	tests := []struct {
		name    string
		headers map[string]string
		want    map[string]string
		wantErr string
	}{
		{
			name:    "nil headers resolve to nil",
			headers: nil,
			want:    nil,
		},
		{
			name:    "empty map resolves to nil",
			headers: map[string]string{},
			want:    nil,
		},
		{
			name:    "two headers are copied",
			headers: map[string]string{"x-api-key": "secret", "x-tenant": "acme"},
			want:    map[string]string{"x-api-key": "secret", "x-tenant": "acme"},
		},
		{
			name:    "empty key is rejected",
			headers: map[string]string{"": "value"},
			wantErr: "smartcache: WithOTLP header key must not be empty",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			source := tc.headers
			r, err := resolveOTLP(OTLPConfig{URL: &url, Headers: source})
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("resolveOTLP error: got %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveOTLP failed: %v", err)
			}

			// Mutate the caller's map after resolving. The resolved copy must not change.
			for k := range source {
				source[k] = "mutated"
			}
			if !reflect.DeepEqual(r.headers, tc.want) {
				t.Errorf("resolved headers: got %v, want %v", r.headers, tc.want)
			}
		})
	}
}
