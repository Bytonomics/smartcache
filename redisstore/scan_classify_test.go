package redisstore_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/redisstore"
)

// TestClassifyScanError pins which SCAN failures become ErrPrefixEvictNotSupported. A permission refusal
// (NOPERM) and an unknown-command reply for SCAN mean the connection cannot scan, so the store cannot
// prefix-evict. Every other failure stays generic. The original error stays reachable in every case.
// Wire rows are real go-redis errors; synthetic rows are plain Go errors.
func TestClassifyScanError(t *testing.T) {
	cases := []struct {
		name string
		// wire is the RESP error reply sent for SCAN. When it is set, the input is a real go-redis error.
		wire string
		// err is a synthetic input, used when wire is empty.
		err error
		// wantMatch says whether the classified error must match ErrPrefixEvictNotSupported.
		wantMatch bool
	}{
		{name: "nil is not classified"},
		{
			name:      "NOPERM refusal of SCAN is unsupported",
			wire:      errReply("NOPERM this user has no permissions to run the 'scan' command"),
			wantMatch: true,
		},
		{
			name:      "unknown command for scan is unsupported",
			wire:      errReply("ERR unknown command 'scan', with args beginning with: '0' '*' '100'"),
			wantMatch: true,
		},
		{
			name:      "proxy style unknown command for SCAN in upper case with backticks is unsupported",
			wire:      errReply("ERR unknown command `SCAN`, with args beginning with: "),
			wantMatch: true,
		},
		{
			name: "unknown command for get that mentions scan in its args is not unsupported",
			wire: errReply("ERR unknown command 'get', with args beginning with: 'scan'"),
		},
		{
			name: "unknown command for hscan is not unsupported",
			wire: errReply("ERR unknown command 'hscan', with args beginning with: 'k' '0'"),
		},
		{
			name: "other redis error from SCAN is not unsupported",
			wire: errReply("ERR syntax error"),
		},
		{name: "deadline exceeded is not unsupported", err: context.DeadlineExceeded},
		{name: "generic network error is not unsupported", err: errors.New("read tcp 10.0.0.1:6379: i/o timeout")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.err
			if tc.wire != "" {
				in = wireScanError(t, tc.wire)
			}
			got := redisstore.ClassifyScanErrorForTest(in)
			if in == nil {
				if got != nil {
					t.Fatalf("classify(nil) = %v, want nil", got)
				}
				return
			}
			if errors.Is(got, smartcache.ErrPrefixEvictNotSupported) != tc.wantMatch {
				t.Errorf("errors.Is(%v, ErrPrefixEvictNotSupported) = %t, want %t", got, !tc.wantMatch, tc.wantMatch)
			}
			if !errors.Is(got, in) {
				t.Errorf("original cause %v is not reachable from %v", in, got)
			}
		})
	}
}

// TestClassifyScanError_DoesNotWrapTwice verifies that an error the classifier already tagged is returned
// as it is, so a consumer that classifies again (or a KeyScanner that already did) does not stack a second
// wrap.
func TestClassifyScanError_DoesNotWrapTwice(t *testing.T) {
	cases := []struct {
		name string
		wire string
	}{
		{name: "NOPERM", wire: errReply("NOPERM this user has no permissions to run the 'scan' command")},
		{name: "unknown command for scan", wire: errReply("ERR unknown command 'scan', with args beginning with: ")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			once := redisstore.ClassifyScanErrorForTest(wireScanError(t, tc.wire))
			twice := redisstore.ClassifyScanErrorForTest(once)
			// Compare the text: a second wrap would repeat the sentinel's text, which an identity check misses.
			if twice.Error() != once.Error() {
				t.Errorf("second classify = %q, want the first result %q unchanged", twice, once)
			}
		})
	}
}

// TestScanFailure pins the SCAN error text. A single node keeps today's "redisstore: scan:" text. A
// cluster node names its address so a failing node can be found. The cause stays reachable with errors.Is.
func TestScanFailure(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		name string
		addr string
		want string
	}{
		{name: "single node keeps the existing text", addr: "", want: "redisstore: scan: boom"},
		{name: "cluster node names its address", addr: "10.0.0.5:6379", want: "redisstore: scan node 10.0.0.5:6379: boom"},
		{name: "cluster node with a hostname", addr: "redis-3.internal:7001", want: "redisstore: scan node redis-3.internal:7001: boom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redisstore.ScanFailureForTest(tc.addr, boom)
			if got.Error() != tc.want {
				t.Errorf("text = %q, want %q", got.Error(), tc.want)
			}
			if !errors.Is(got, boom) {
				t.Errorf("errors.Is(got, boom) = false, want true")
			}
		})
	}
}

// TestScanNode_SingleNodeTextUnchanged runs the real single-node cursor loop against a failing SCAN and
// pins the text a caller sees today.
func TestScanNode_SingleNodeTextUnchanged(t *testing.T) {
	boom := errors.New("boom")
	node := &scanNodeFake{pages: map[uint64]scanPage{0: {err: boom}}}
	err := redisstore.ScanNodeForTest(context.Background(), node, "bc::*", func([]string) error { return nil })
	if err == nil || err.Error() != "redisstore: scan: boom" {
		t.Fatalf("err = %v, want %q", err, "redisstore: scan: boom")
	}
	if !errors.Is(err, boom) {
		t.Errorf("errors.Is(err, boom) = false, want true")
	}
}

// TestScanAll_SingleNodeWireErrorText runs ScanAll on a non-cluster client against a NOPERM reply and
// pins the single-node text, so the real wire error is still reachable after classification.
func TestScanAll_SingleNodeWireErrorText(t *testing.T) {
	reply := "NOPERM this user has no permissions to run the 'scan' command"
	err := wireScanError(t, errReply(reply))
	want := fmt.Sprintf("redisstore: scan: %s", reply)
	if err.Error() != want {
		t.Errorf("text = %q, want %q", err.Error(), want)
	}
	if strings.Count(err.Error(), "redisstore: scan") != 1 {
		t.Errorf("text %q must carry the scan prefix once", err.Error())
	}
}
