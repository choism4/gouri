// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package http

import (
	"strconv"
	"testing"
)

func TestHeaderMapAcrossIndexBoundary(t *testing.T) {
	var src HeaderMap
	key := func(i int) HeaderName { return MustParseHeaderName("x-input-" + strconv.Itoa(i)) }
	val := func(i int) HeaderValue { return MustHeaderValue(strconv.Itoa(i)) }
	for i := 0; i < smallHeaderMap; i++ {
		src.Insert(key(i), val(i))
	}
	src.Append(key(1), val(80))
	src.Append(key(1), val(81))
	small := src.Clone()
	// Adding one key promotes both lists to indexed lookup independently.
	src.Append(key(smallHeaderMap), val(smallHeaderMap))
	large := src.Clone()
	src.SetFirst(key(1), val(7))
	src.Append(key(1), val(82))
	small.Insert(key(smallHeaderMap), val(32))
	small.Append(key(1), val(90))
	large.Append(key(1), val(99))
	if got, ok := large.Remove(key(3)); !ok || !got.Equal(val(3)) {
		t.Fatal("failed to remove middle bucket")
	}
	if got, ok := large.Get(key(smallHeaderMap)); !ok || !got.Equal(val(smallHeaderMap)) {
		t.Fatal("missing swapped key")
	}
	if old, ok := large.Insert(key(1), val(98)); !ok || !old.Equal(val(1)) {
		t.Fatal("failed to replace duplicate list")
	}
	shortAgain := large.Clone()
	large.Remove(key(1))
	for _, tc := range []struct {
		m   *HeaderMap
		ids []int
	}{
		{&src, []int{7, 80, 81, 82}}, {small, []int{1, 80, 81, 90}},
		{shortAgain, []int{98}}, {large, nil},
	} {
		got := tc.m.GetAllStr("X-Input-1")
		if len(got) != len(tc.ids) || tc.m.ContainsKey(key(1)) != (len(got) > 0) {
			t.Fatalf("header list %v, want %v", got, tc.ids)
		}
		for i, n := range tc.ids {
			if !got[i].Equal(val(n)) {
				t.Fatalf("value at %d = %v, want %d", i, got[i], n)
			}
		}
		if tc.m.Len() != len(tc.m.Iter()) {
			t.Fatal("incorrect pair count")
		}
	}
	for i := 0; i < smallHeaderMap*3; i++ {
		shortAgain.Insert(key(i), val(i))
	}
	for i := 0; i < smallHeaderMap*3; i++ {
		if v, ok := shortAgain.Remove(key(i)); !ok || !v.Equal(val(i)) {
			t.Fatalf("lost key %d after swap", i)
		}
	}
	if !shortAgain.IsEmpty() || shortAgain.KeysLen() != 0 {
		t.Fatal("not empty after removing all keys")
	}
}

// Build and visit a response or request without taking an iterator snapshot,
// as the WebKit bridge does. Include the boundary of the small header set.
func BenchmarkSchemeHeaders(b *testing.B) {
	names := []string{"content-type", "tauri-response", "access-control-allow-origin", "access-control-expose-headers", "origin", "accept", "user-agent", "accept-language", "tauri-callback", "tauri-error", "content-length", "sec-fetch-mode", "x-a", "x-b", "x-c", "x-d"}
	for _, n := range []int{4, 8, 12, 16} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				m := NewHeaderMap()
				for _, name := range names[:n] {
					m.Insert(MustParseHeaderName(name), MustHeaderValue("value"))
				}
				if v, ok := m.GetStr("content-type"); !ok || v.RawString() != "value" {
					b.Fatal("missing header")
				}
				seen := 0
				for _, v := range m.All() {
					if _, err := v.ToStr(); err != nil {
						b.Fatal(err)
					}
					seen++
				}
				if seen != n {
					b.Fatal(seen)
				}
			}
		})
	}
}

func TestHeaderCapacityHint(t *testing.T) {
	var h HeaderMap
	h.ReserveKeys(4)
	if cap(h.buckets) < 4 || !h.IsEmpty() {
		t.Fatal("reserve changed the contents")
	}
	k := MustParseHeaderName("Content-Type")
	v := MustHeaderValue("one")
	v.SetSensitive(true)
	h.Insert(k, v)
	h.Append(k, MustHeaderValue("two"))
	h.ReserveKeys(smallHeaderMap + 1)
	h.ReserveKeys(0)
	if cap(h.buckets) < smallHeaderMap+1 || h.Len() != 2 {
		t.Fatal("lost capacity or repeated value")
	}
	for i := 0; i < smallHeaderMap; i++ {
		h.Insert(MustParseHeaderName("key-"+strconv.Itoa(i)), v)
	}
	h.ReserveKeys(smallHeaderMap * 3)
	values := h.GetAllStr("content-Type")
	if len(values) != 2 || !values[0].IsSensitive() || values[0].RawString() != "one" || values[1].RawString() != "two" {
		t.Fatalf("unexpected values: %v", values)
	}
	if _, ok := h.RemoveStr("CONTENT-Type"); !ok || !h.ContainsKeyStr("kEy-"+strconv.Itoa(smallHeaderMap-1)) {
		t.Fatal("lost index after growth and removal")
	}
}

func TestCommonWireNames(t *testing.T) {
	for raw, want := range wireNames {
		ref, err := ParseHeaderNameBytes([]byte(raw))
		if err != nil || ref != want {
			t.Fatalf("invalid cached name %q", raw)
		}
		for _, s := range []string{raw, want.String(), raw + "-More", raw + "\x00", raw + " ", raw + "\xff"} {
			n, err := ParseHeaderName(s)
			fromBytes, expectedErr := ParseHeaderNameBytes([]byte(s))
			if n != fromBytes || err != expectedErr {
				t.Fatalf("name and byte parsers disagree on %q", s)
			}
		}
	}
}
