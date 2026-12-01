package redisstore_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache/redisstore"
)

// TestStore_SetTTLWireArgs checks the SET arguments that reach the server for each TTL value.
func TestStore_SetTTLWireArgs(t *testing.T) {
	tests := []struct {
		name     string
		ttl      time.Duration
		wantArgs []string
	}{
		{name: "minus one sends KEEPTTL", ttl: -1, wantArgs: []string{"set", "k", "v", "keepttl"}},
		{name: "zero sends no expiry option", ttl: 0, wantArgs: []string{"set", "k", "v"}},
		{name: "minus two sends no expiry option", ttl: -2, wantArgs: []string{"set", "k", "v"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sent := make(chan []string, 1)
			srv := newRespServer(t, func(args []string) string {
				if args[0] == "set" {
					sent <- args
				}
				return "+OK\r\n"
			})
			store := redisstore.New(scanningClient{srv.client(t)})
			if err := store.Set(context.Background(), "k", []byte("v"), tc.ttl); err != nil {
				t.Fatalf("Set: %v", err)
			}
			select {
			case got := <-sent:
				if !slices.Equal(got, tc.wantArgs) {
					t.Errorf("SET args = %q, want %q", got, tc.wantArgs)
				}
			default:
				t.Fatal("no SET reached the server")
			}
		})
	}
}
