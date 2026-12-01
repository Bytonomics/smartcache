package redisstore_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Bytonomics/smartcache"
	"github.com/Bytonomics/smartcache/redisstore"
)

// assertScanFailure checks the error identity of a prefix eviction that a generic failure interrupted. A
// generic failure must match its own cause and must never match ErrPrefixEvictNotSupported.
func assertScanFailure(t *testing.T, err, boom error, wantErr bool) {
	t.Helper()
	if (err != nil) != wantErr {
		t.Errorf("err = %v, wantErr %t", err, wantErr)
	}
	if wantErr && !errors.Is(err, boom) {
		t.Errorf("err = %v, want boom joined in", err)
	}
	if errors.Is(err, smartcache.ErrPrefixEvictNotSupported) {
		t.Errorf("err = %v must not match ErrPrefixEvictNotSupported", err)
	}
}

// TestDeleteByPrefix_ScanFailurePositions pins the plain sweep when SCAN or DEL fails at each position. The
// sweep deletes as it scans, so keys from pages already read stay deleted, and a failure on the first page
// deletes nothing.
func TestDeleteByPrefix_ScanFailurePositions(t *testing.T) {
	const pattern = "bc::user::*"
	boom := errors.New("boom")
	page1 := []string{"bc::user::a", "bc::user::b"}
	page2 := []string{"bc::user::c"}
	cases := []struct {
		name     string
		batches  [][]string
		scanErr  bool
		delErrs  map[string]error
		wantN    int64
		wantDels []string
		wantErr  bool
	}{
		{
			name:    "first page scan failure deletes nothing",
			scanErr: true,
			wantErr: true,
		},
		{
			name:     "scan failure after one page keeps the keys already deleted",
			batches:  [][]string{page1},
			scanErr:  true,
			wantN:    2,
			wantDels: page1,
			wantErr:  true,
		},
		{
			name:     "DEL failure joins the error and the sweep continues",
			batches:  [][]string{page1, page2},
			delErrs:  map[string]error{"bc::user::b": boom},
			wantN:    2,
			wantDels: []string{"bc::user::a", "bc::user::b", "bc::user::c"},
			wantErr:  true,
		},
		{
			name:     "clean sweep deletes every key",
			batches:  [][]string{page1, page2},
			wantN:    3,
			wantDels: []string{"bc::user::a", "bc::user::b", "bc::user::c"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fc := &scanFake{
				fakeConn: &fakeConn{},
				batches:  map[string][][]string{pattern: tc.batches},
				scanErrs: map[string]error{},
				delErrs:  tc.delErrs,
			}
			if tc.scanErr {
				fc.scanErrs[pattern] = boom
			}
			st := redisstore.New(fc).(smartcache.PrefixCacheStore)
			n, err := st.DeleteByPrefix(context.Background(), "bc::user::")
			assertScanFailure(t, err, boom, tc.wantErr)
			if n != tc.wantN {
				t.Errorf("count = %d, want %d", n, tc.wantN)
			}
			if !slices.Equal(fc.dels, tc.wantDels) {
				t.Errorf("dels = %v, want %v", fc.dels, tc.wantDels)
			}
		})
	}
}

// aliasScanCase is one failure position of EvictByPrimaryPrefix. The value and members scans replay
// batches; each flag makes that scan fail after its batches. failPK makes the eviction of one record fail.
type aliasScanCase struct {
	name         string
	valueBatches [][]string
	membBatches  [][]string
	valueScanErr bool
	membScanErr  bool
	failPK       string
	wantN        int64
	wantPKs      []string
	wantErr      bool
}

// aliasScanCases lists the failure positions. A scan failure aborts before any record is evicted, because
// the primaries are collected from both scans first. An eviction failure leaves the other records evicted.
func aliasScanCases(f *aliasFixture) []aliasScanCase {
	valuePage := []string{f.valueKey("app-1::b"), f.valueKey("app-1::a")}
	membPage := []string{f.membKey("app-1::a"), f.membKey("app-1::c")}
	return []aliasScanCase{
		{
			name:         "value scan fails on the first page and evicts nothing",
			valueScanErr: true,
			wantErr:      true,
		},
		{
			name:         "members scan fails after one page and evicts nothing",
			valueBatches: [][]string{valuePage},
			membBatches:  [][]string{{membPage[0]}},
			membScanErr:  true,
			wantErr:      true,
		},
		{
			name:         "eviction failure for one record keeps the others",
			valueBatches: [][]string{valuePage},
			membBatches:  [][]string{membPage},
			failPK:       "app-1::b",
			wantN:        2,
			wantPKs:      []string{"app-1::a", "app-1::b", "app-1::c"},
			wantErr:      true,
		},
		{
			name:         "clean eviction removes every primary",
			valueBatches: [][]string{valuePage},
			membBatches:  [][]string{membPage},
			wantN:        3,
			wantPKs:      []string{"app-1::a", "app-1::b", "app-1::c"},
		},
	}
}

// TestEvictByPrimaryPrefix_ScanFailurePositions pins the alias-group eviction, for colocated and sharded
// records, when a scan or an eviction fails at each position.
func TestEvictByPrimaryPrefix_ScanFailurePositions(t *testing.T) {
	boom := errors.New("boom")
	for _, f := range aliasFixtures() {
		for _, tc := range aliasScanCases(&f) {
			t.Run(f.name+"/"+tc.name, func(t *testing.T) {
				fc := newAliasScanFake(&f, &tc, boom)

				n, err := prefixOps(t, fc, f.mode).EvictByPrimaryPrefix(context.Background(), "app-1::")

				assertScanFailure(t, err, boom, tc.wantErr)
				if n != tc.wantN {
					t.Errorf("count = %d, want %d", n, tc.wantN)
				}
				assertAliasEvicted(t, &f, &tc, fc)
			})
		}
	}
}

// newAliasScanFake builds the scanFake for one failure position: each scan replays its batches and fails
// when its flag is set, and the eviction of failPK fails.
func newAliasScanFake(f *aliasFixture, tc *aliasScanCase, boom error) *scanFake {
	fc := &scanFake{
		fakeConn: &fakeConn{},
		batches: map[string][][]string{
			f.valuePat: tc.valueBatches,
			f.membPat:  tc.membBatches,
		},
		scanErrs: map[string]error{},
		evalErrs: map[string]error{},
	}
	if tc.valueScanErr {
		fc.scanErrs[f.valuePat] = boom
	}
	if tc.membScanErr {
		fc.scanErrs[f.membPat] = boom
	}
	if tc.failPK != "" {
		fc.evalErrs[f.valueKey(tc.failPK)] = boom
	}
	return fc
}

// assertAliasEvicted checks the value key of every eviction attempt, in order. A failed attempt is still
// recorded, so the list must match wantPKs exactly.
func assertAliasEvicted(t *testing.T, f *aliasFixture, tc *aliasScanCase, fc *scanFake) {
	t.Helper()
	gotKeys := make([]string, 0, len(fc.evalCalls))
	for _, e := range fc.evalCalls {
		gotKeys = append(gotKeys, e.keys[0])
	}
	wantKeys := make([]string, 0, len(tc.wantPKs))
	for _, pk := range tc.wantPKs {
		wantKeys = append(wantKeys, f.valueKey(pk))
	}
	if !slices.Equal(gotKeys, wantKeys) {
		t.Errorf("evicted value keys = %v, want %v", gotKeys, wantKeys)
	}
}
