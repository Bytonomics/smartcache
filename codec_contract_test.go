package smartcache_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bytonomics/smartcache"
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
