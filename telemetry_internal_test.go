package smartcache

import (
	"reflect"
	"testing"

	"google.golang.org/grpc"
)

// TestResolveOTLP_ResourceAttributes verifies resolveOTLP copies ResourceAttributes
// into a new map, leaves the field nil when none are set, and rejects an empty key
// and the reserved service.name key.
func TestResolveOTLP_ResourceAttributes(t *testing.T) {
	url := "localhost:4317"

	tests := []struct {
		name       string
		attributes map[string]string
		want       map[string]string
		wantErr    string
	}{
		{
			name:       "nil attributes resolve to nil",
			attributes: nil,
			want:       nil,
		},
		{
			name:       "empty map resolves to nil",
			attributes: map[string]string{},
			want:       nil,
		},
		{
			name:       "two attributes are copied",
			attributes: map[string]string{"cluster": "c1", "plane": "data-us"},
			want:       map[string]string{"cluster": "c1", "plane": "data-us"},
		},
		{
			name:       "empty key is rejected",
			attributes: map[string]string{"": "value"},
			wantErr:    "smartcache: WithOTLP resource attribute key must not be empty",
		},
		{
			name:       "service.name key is rejected",
			attributes: map[string]string{"service.name": "other"},
			wantErr:    "smartcache: WithOTLP resource attribute key service.name is reserved, use ServiceName",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			source := tc.attributes
			r, err := resolveOTLP(OTLPConfig{URL: &url, ResourceAttributes: source})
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
			if !reflect.DeepEqual(r.resourceAttributes, tc.want) {
				t.Errorf("resolved resource attributes: got %v, want %v", r.resourceAttributes, tc.want)
			}
		})
	}
}

// TestResolveOTLP_DialOptions verifies that without WithDialOptions the exporter defaults apply (no
// dial options are set), and that WithDialOptions stores a copy of the caller's options.
func TestResolveOTLP_DialOptions(t *testing.T) {
	url := "localhost:4317"

	tests := []struct {
		name    string
		options func(source []grpc.DialOption) []OTLPOption
		source  []grpc.DialOption
		wantLen int
	}{
		{
			name:    "no option keeps the exporter defaults",
			options: func([]grpc.DialOption) []OTLPOption { return nil },
			wantLen: 0,
		},
		{
			name:    "WithDialOptions without arguments adds none",
			options: func([]grpc.DialOption) []OTLPOption { return []OTLPOption{WithDialOptions()} },
			wantLen: 0,
		},
		{
			name:    "two options are copied",
			options: func(s []grpc.DialOption) []OTLPOption { return []OTLPOption{WithDialOptions(s...)} },
			source:  []grpc.DialOption{grpc.WithAuthority("a"), grpc.WithUserAgent("b")},
			wantLen: 2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := resolveOTLP(OTLPConfig{URL: &url}, tc.options(tc.source)...)
			if err != nil {
				t.Fatalf("resolveOTLP failed: %v", err)
			}

			// Overwrite the caller's slice after resolving. The resolved copy must not change.
			for i := range tc.source {
				tc.source[i] = nil
			}
			if len(r.dialOptions) != tc.wantLen {
				t.Fatalf("resolved dial options: got %d, want %d", len(r.dialOptions), tc.wantLen)
			}
			for i, opt := range r.dialOptions {
				if opt == nil {
					t.Errorf("resolved dial option %d is nil: the copy shares the caller's slice", i)
				}
			}
		})
	}
}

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
