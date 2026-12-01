package memstore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
)

// TestStore_ExpiredEntryKeptUntilRead checks which calls remove an expired entry that no call reads.
func TestStore_ExpiredEntryKeptUntilRead(t *testing.T) {
	tests := []struct {
		name         string
		read         func(ctx context.Context, s *store) error
		wantRetained bool
	}{
		{name: "no call", read: func(context.Context, *store) error { return nil }, wantRetained: true},
		{name: "Exists", read: func(ctx context.Context, s *store) error { _, err := s.Exists(ctx, "k"); return err }, wantRetained: true},
		{name: "Get", read: func(ctx context.Context, s *store) error { _, err := s.Get(ctx, "k"); return err }},
		{name: "DeleteByPrefix", read: func(ctx context.Context, s *store) error { _, err := s.DeleteByPrefix(ctx, "k"); return err }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := New().(*store)
			if err := s.Set(ctx, "k", []byte("v"), time.Hour); err != nil {
				t.Fatalf("Set: %v", err)
			}
			s.mu.Lock()
			e := s.data["k"]
			e.expiresAt = time.Now().Add(-time.Second)
			s.data["k"] = e
			s.mu.Unlock()
			if err := tc.read(ctx, s); err != nil && !errors.Is(err, smartcache.ErrStoreMiss) {
				t.Fatalf("read: %v", err)
			}
			s.mu.RLock()
			retained := len(s.data) == 1
			s.mu.RUnlock()
			if retained != tc.wantRetained {
				t.Errorf("entry retained = %v, want %v", retained, tc.wantRetained)
			}
		})
	}
}
