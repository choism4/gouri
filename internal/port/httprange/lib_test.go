// Copyright (c) 2016 Luka Zakrajšek
// SPDX-License-Identifier: MIT
//
// Tests ported from http-range 0.1.5, src/lib.rs plus edge-case and
// unmodified-crate fixture replay tests.

package httprange_test

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/httprange"
)

func TestParseUpstream(t *testing.T) {
	type tc struct {
		header string
		size   uint64
		want   []httprange.HttpRange
	}
	tests := []tc{
		{"", 0, nil},
		{"", 1000, nil},
		{"foo", 0, nil},
		{"bytes=", 0, nil},
		{"bytes=", 200, nil},
		{"bytes=7", 10, nil},
		{"bytes= 7 ", 10, nil},
		{"bytes=1-", 0, nil},
		{"bytes=5-4", 10, nil},
		{"bytes=--6", 200, nil},
		{"bytes=--0", 200, nil},
		{"bytes=---0", 200, nil},
		{"bytes=-6", 200, []httprange.HttpRange{{Start: 194, Length: 6}}},
		{"bytes=6-", 200, []httprange.HttpRange{{Start: 6, Length: 194}}},
		{"bytes=-6-", 0, nil},
		{"bytes=-0", 200, nil},
		{"bytes=0-2,5-4", 10, nil},
		{"bytes=2-5,4-3", 10, nil},
		{"bytes=--5,4--3", 10, nil},
		{"bytes=A-", 10, nil},
		{"bytes=A- ", 10, nil},
		{"bytes=A-Z", 10, nil},
		{"bytes= -Z", 10, nil},
		{"bytes=5-Z", 10, nil},
		{"bytes=Ran-dom, garbage", 10, nil},
		{"bytes=0x01-0x02", 10, nil},
		{"bytes=         ", 10, nil},
		{"bytes= , , ,   ", 10, nil},
		{"bytes=0-9", 10, []httprange.HttpRange{{Start: 0, Length: 10}}},
		{"bytes=0-", 10, []httprange.HttpRange{{Start: 0, Length: 10}}},
		{"bytes=5-", 10, []httprange.HttpRange{{Start: 5, Length: 5}}},
		{"bytes=0-20", 10, []httprange.HttpRange{{Start: 0, Length: 10}}},
		{"bytes=15-,0-5", 10, []httprange.HttpRange{{Start: 0, Length: 6}}},
		{"bytes=1-2,5-", 10, []httprange.HttpRange{{Start: 1, Length: 2}, {Start: 5, Length: 5}}},
		{"bytes=-2 , 7-", 11, []httprange.HttpRange{{Start: 9, Length: 2}, {Start: 7, Length: 4}}},
		{"bytes=0-0 ,2-2, 7-", 11, []httprange.HttpRange{{Start: 0, Length: 1}, {Start: 2, Length: 1}, {Start: 7, Length: 4}}},
		{"bytes=-5", 10, []httprange.HttpRange{{Start: 5, Length: 5}}},
		{"bytes=-15", 10, []httprange.HttpRange{{Start: 0, Length: 10}}},
		{"bytes=0-499", 10000, []httprange.HttpRange{{Start: 0, Length: 500}}},
		{"bytes=500-999", 10000, []httprange.HttpRange{{Start: 500, Length: 500}}},
		{"bytes=-500", 10000, []httprange.HttpRange{{Start: 9500, Length: 500}}},
		{"bytes=9500-", 10000, []httprange.HttpRange{{Start: 9500, Length: 500}}},
		{"bytes=0-0,-1", 10000, []httprange.HttpRange{{Start: 0, Length: 1}, {Start: 9999, Length: 1}}},
		{"bytes=500-600,601-999", 10000, []httprange.HttpRange{{Start: 500, Length: 101}, {Start: 601, Length: 399}}},
		{"bytes=500-700,601-999", 10000, []httprange.HttpRange{{Start: 500, Length: 201}, {Start: 601, Length: 399}}},
		{"bytes=   1 -2   ,  4- 5, 7 - 8 , ,,", 11, []httprange.HttpRange{{Start: 1, Length: 2}, {Start: 4, Length: 2}, {Start: 7, Length: 2}}},
		{"bytes=50-60,2-3", 10, []httprange.HttpRange{{Start: 2, Length: 2}}},
		{"bytes=50-60,-5", 10, []httprange.HttpRange{{Start: 5, Length: 5}}},
		{"bytes=50-60,7-", 10, []httprange.HttpRange{{Start: 7, Length: 3}}},
		{"bytes=50-60,20-", 10, nil},
		{"bytes=50-60,20-,3-4", 10, []httprange.HttpRange{{Start: 3, Length: 2}}},
		{"bytes=9-20,-5", 10, []httprange.HttpRange{{Start: 9, Length: 1}, {Start: 5, Length: 5}}},
		{"bytes=15-20,-0", 10, nil},
		{"bytes=15-20,-0", 20, []httprange.HttpRange{{Start: 15, Length: 5}}},
		{"bytes=1-2,bytes=3-4", 10, nil},
		{"bytes=1-2,blergh=3-4", 10, nil},
		{"blergh=1-2,bytes=3-4", 10, nil},
		{"bytes=-0", 0, nil},
		{"bytes=-0", 5, nil},
		{"bytes=-1", 0, []httprange.HttpRange{{Start: 0, Length: 0}}},
		{"bytes=0-99999999999999999999999999999999999999999999", 10, nil},
	}
	for _, tc := range tests {
		got, err := httprange.Parse(tc.header, tc.size)
		if err != nil {
			if len(tc.want) == 0 {
				continue
			}
			t.Fatalf("Parse(%q, %d) unexpected err=%v want=%v", tc.header, tc.size, err, tc.want)
		}
		if len(tc.want) == 0 {
			if len(got) != 0 {
				t.Fatalf("Parse(%q, %d) = %v, want empty", tc.header, tc.size, got)
			}
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("Parse(%q, %d) = %v, want %v", tc.header, tc.size, got, tc.want)
		}
	}
}

func TestParseErrorKindsAndOverflow(t *testing.T) {
	cases := []struct {
		header string
		size   uint64
		want   error
	}{
		{"", 0, nil},
		{"bytes=", 10, nil},
		{"bytes= , , ", 10, nil},
		{"foo", 10, httprange.ErrInvalidRange},
		{"bytes=5-4", 10, httprange.ErrInvalidRange},
		{"bytes=10-", 10, httprange.ErrNoOverlap},
		{"bytes=-0", 10, httprange.ErrNoOverlap},
		{"bytes=18446744073709551616-", 10, httprange.ErrInvalidRange},
		{"bytes=0-18446744073709551616", 10, httprange.ErrInvalidRange},
		{"bytes=18446744073709551615-18446744073709551615", math.MaxUint64 - 1, httprange.ErrNoOverlap},
		{"bytes=\r0-5", 10, httprange.ErrInvalidRange},
		{"bytes=0-5\n", 10, httprange.ErrInvalidRange},
	}
	for _, c := range cases {
		_, err := httprange.Parse(c.header, c.size)
		if !errors.Is(err, c.want) {
			t.Fatalf("Parse(%q, %d) err=%v, want %v", c.header, c.size, err, c.want)
		}
	}
}

// expectedHTTPRangeRows is fixed by the unmodified http-range 0.1.5 fixture generator.
// Updated after first fixture generation if row count changes.
const expectedHTTPRangeRows = 4694

func TestParseMatchesUpstreamFixture(t *testing.T) {
	f, err := os.Open("testdata/http_range.jsonl.gz")
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gz.Close()

	type row struct {
		H  string      `json:"h"`
		S  uint64      `json:"s"`
		OK bool        `json:"ok"`
		R  [][2]uint64 `json:"r"`
		E  string      `json:"e"`
	}

	sc := bufio.NewScanner(gz)
	legacy := httprange.ForVersion("0.1.5")
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	n := 0
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d decode: %v", n, err)
		}
		got, err := httprange.Parse(r.H, r.S)
		// http-range 0.1.6 made the "bytes=" unit prefix case-insensitive;
		// re-check mixed-case fixture rows from 0.1.5 against their lowercase form.
		if len(r.H) >= 6 && r.H[:6] != "bytes=" &&
			(r.H[0]|0x20) == 'b' && (r.H[1]|0x20) == 'y' && (r.H[2]|0x20) == 't' &&
			(r.H[3]|0x20) == 'e' && (r.H[4]|0x20) == 's' && r.H[5] == '=' {
			wantGot, wantErr := httprange.Parse("bytes="+r.H[6:], r.S)
			if !errors.Is(err, wantErr) || !reflect.DeepEqual(got, wantGot) {
				t.Fatalf("row %d mixed-case Parse(%q, %d): got (%v, %v), want (%v, %v)", n, r.H, r.S, got, err, wantGot, wantErr)
			}
			// Check the original spelling against the fixture too.
			got, err = legacy.Parse(r.H, r.S)
		}
		if r.OK {
			if err != nil {
				t.Fatalf("row %d Parse(%q, %d): unexpected err %v", n, r.H, r.S, err)
			}
			if len(got) != len(r.R) {
				t.Fatalf("row %d Parse(%q, %d): len=%d want=%d (%v vs %v)", n, r.H, r.S, len(got), len(r.R), got, r.R)
			}
			for i := range got {
				if got[i].Start != r.R[i][0] || got[i].Length != r.R[i][1] {
					t.Fatalf("row %d[%d] Parse(%q, %d): got=%v want=%v", n, i, r.H, r.S, got[i], r.R[i])
				}
			}
		} else {
			wantErr := httprange.ErrInvalidRange
			if r.E == "no_overlap" {
				wantErr = httprange.ErrNoOverlap
			}
			if !errors.Is(err, wantErr) {
				t.Fatalf("row %d Parse(%q, %d): err=%v want=%v", n, r.H, r.S, err, wantErr)
			}
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if n != expectedHTTPRangeRows {
		t.Fatalf("row count mismatch: got %d, want %d", n, expectedHTTPRangeRows)
	}
}
