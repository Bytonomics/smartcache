package smartcache_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/memstore"
)

// privateNote has an unexported field, which encoding/json neither writes nor reads.
type privateNote struct {
	Public string
	secret string
}

// fixedCodec encodes every value as encoded and decodes any bytes to sample{N: 7}.
type fixedCodec struct{ encoded []byte }

func (c fixedCodec) Marshal(any) ([]byte, error) { return c.encoded, nil }

func (fixedCodec) Unmarshal(_ []byte, v any) error { v.(*sample).N = 7; return nil }

// TestJSONCodec_UnexportedFieldsAreDropped checks that a hit returns only the exported fields.
func TestJSONCodec_UnexportedFieldsAreDropped(t *testing.T) {
	tests := []struct {
		name string
		in   privateNote
		want privateNote
	}{
		{name: "unexported string is zeroed", in: privateNote{Public: "p", secret: "s"}, want: privateNote{Public: "p"}},
		{name: "exported field survives", in: privateNote{Public: "only"}, want: privateNote{Public: "only"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newMemCache[privateNote](t, &smartcache.EntityOptions{TTL: ptr(time.Minute)})
			if err := c.SetByKey(ctx, "k", &tc.in); err != nil {
				t.Fatalf("SetByKey: %v", err)
			}
			got, outcome, err := c.GetByKey(ctx, "k", func(context.Context) (*privateNote, error) { return nil, smartcache.ErrNotFound })
			if err != nil || outcome != smartcache.Hit || *got != tc.want {
				t.Errorf("GetByKey = (%+v, %v, %v), want Hit with %+v", got, outcome, err, tc.want)
			}
		})
	}
}

// valueRecordingStore wraps a CacheStore and records the bytes of every Set. It embeds the CacheStore interface, so it
// is not a BatchCacheStore.
type valueRecordingStore struct {
	smartcache.CacheStore
	mu     sync.Mutex
	values [][]byte
}

// Set records a copy of the bytes the Cache hands to the Store, then delegates the write.
func (s *valueRecordingStore) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	s.mu.Lock()
	s.values = append(s.values, bytes.Clone(val))
	s.mu.Unlock()
	return s.CacheStore.Set(ctx, key, val, ttl)
}

// TestR12_Store_HoldsOnlyCodecBytes verifies that the Store receives only the bytes the Codec produced, never the
// Cached entity: the Codec encodes the value before the Store sees it.
func TestR12_Store_HoldsOnlyCodecBytes(t *testing.T) {
	tests := []struct {
		name  string
		codec smartcache.Codec
		want  string
	}{
		{name: "default JSON codec encodes the entity", codec: nil, want: `{"N":42}`},
		{name: "custom codec output is what the Store holds", codec: fixedCodec{encoded: []byte("codec-owned")}, want: "codec-owned"},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			store := &valueRecordingStore{CacheStore: memstore.New()}
			c := newCacheOver[sample](t, store, &smartcache.EntityOptions{TTL: ptr(time.Minute), Codec: tc.codec})
			if err := c.SetByKey(context.Background(), "k", &sample{N: 42}); err != nil {
				t.Fatalf("SetByKey: %v", err)
			}
			if len(store.values) != 1 {
				t.Fatalf("Store Set calls = %d, want 1", len(store.values))
			}
			if got := string(store.values[0]); got != tc.want {
				t.Errorf("Store received %q, want the Codec output %q", got, tc.want)
			}
		})
	}
}

// TestCodec_NegativeMarkerBytesReadAsNotFound checks that a codec output equal to the marker is a cached not-found.
func TestCodec_NegativeMarkerBytesReadAsNotFound(t *testing.T) {
	marker := smartcache.NegativeMarkerForTest()
	tests := []struct {
		name        string
		encoded     []byte
		wantOutcome smartcache.Outcome
		wantErr     error
	}{
		{name: "equal to marker", encoded: marker, wantOutcome: smartcache.NegativeHit, wantErr: smartcache.ErrNotFound},
		{name: "one byte short", encoded: marker[:len(marker)-1], wantOutcome: smartcache.Hit},
		{name: "one byte longer", encoded: append(bytes.Clone(marker), 'x'), wantOutcome: smartcache.Hit},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := newMemCache[sample](t, &smartcache.EntityOptions{TTL: ptr(time.Minute), Codec: fixedCodec{encoded: tc.encoded}})
			if err := c.SetByKey(ctx, "k", &sample{N: 1}); err != nil {
				t.Fatalf("SetByKey: %v", err)
			}
			got, outcome, err := c.GetByKey(ctx, "k", func(context.Context) (*sample, error) { return nil, errors.New("loader ran") })
			if outcome != tc.wantOutcome || !errors.Is(err, tc.wantErr) || (tc.wantOutcome == smartcache.Hit && got.N != 7) {
				t.Errorf("GetByKey = (%+v, %v, %v), want outcome %v and error %v", got, outcome, err, tc.wantOutcome, tc.wantErr)
			}
		})
	}
}
