// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package serdejson

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestInteger128RoundTrip(t *testing.T) {
	var zero Int128
	if err := json.Unmarshal([]byte("-0"), &zero); err != nil || zero != (Int128{}) || zero.String() != "0" {
		t.Fatal(zero, err)
	}
	for _, s := range []string{"", " ", "+1", "-", "00", "01", "1.0", "1e2", " 10", "--1", "-00", "１２", "1\n", maxU128 + "0", "340282366920938463463374607431768211456"} {
		if _, err := ParseUint128(s); err == nil {
			t.Errorf("accepted unsigned %q", s)
		}
		if _, err := ParseInt128(s); err == nil {
			t.Errorf("accepted signed %q", s)
		}
	}
	for _, s := range []string{"-0", "-1", "-" + minI128Magnitude} {
		if _, err := ParseUint128(s); err == nil {
			t.Errorf("accepted unsigned %q", s)
		}
	}
	for _, s := range []string{minI128Magnitude, "-170141183460469231731687303715884105729", maxU128} {
		if _, err := ParseInt128(s); err == nil {
			t.Errorf("accepted signed %q", s)
		}
	}
	for _, s := range []string{"-" + minI128Magnitude, "-9223372036854775809", "-1", "0", "1", "18446744073709551616", maxI128} {
		v, err := ParseInt128(s)
		if err != nil || v.String() != s {
			t.Fatal(s, v, err)
		}
		for _, x := range []any{v, &v} {
			if raw, err := json.Marshal(x); err != nil || string(raw) != s {
				t.Error(s, string(raw), err)
			}
			if raw, err := Marshal(x); err != nil || raw != s {
				t.Error(s, raw, err)
			}
		}
		copy := v
		if err := copy.UnmarshalText([]byte("1.25")); err == nil || copy != v {
			t.Fatal(copy, err)
		}
	}
}

func TestInteger128OrderingAndKeys(t *testing.T) {
	signed := []string{"-" + minI128Magnitude, "-100", "-9", "-1", "0", "1", "9", "11", maxI128}
	unsigned := []string{"0", "1", "2", "100", "18446744073709551616", maxU128}
	check128Order(t, signed, ParseInt128, Int128.Cmp)
	check128Order(t, unsigned, ParseUint128, Uint128.Cmp)
}

func check128Order[T comparable](t *testing.T, sorted []string, parse func(string) (T, error), compare func(T, T) int) {
	t.Helper()
	m := make(map[T]int, len(sorted))
	var keys []T
	want := "{"
	for i, s := range sorted {
		k, err := parse(s)
		if err != nil {
			t.Fatal(s, err)
		}
		m[k] = 1
		keys = append(keys, k)
		if i > 0 {
			want += ","
		}
		want += "\"" + s + "\":1"
	}
	want += "}"
	rev := slices.Clone(keys)
	slices.Reverse(rev)
	slices.SortFunc(rev, compare)
	if !slices.Equal(rev, keys) {
		t.Fatal(rev)
	}
	if raw, err := Marshal(m); err != nil || raw != want {
		t.Fatal(raw, err, want)
	}
	var back map[T]int
	if err := json.Unmarshal([]byte(want), &back); err != nil || len(back) != len(m) {
		t.Fatal(back, err)
	}
	for k := range m {
		if back[k] != 1 {
			t.Fatal(k, back)
		}
	}
}
