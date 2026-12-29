// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package http

import (
	"bytes"
	"slices"
	"testing"
)

func TestClonedHeaderValueOwnership(t *testing.T) {
	src := []byte{'v', '\t', 0x80, 0xff}
	want := string(src)
	v, err := ParseHeaderValueBytes(src)
	if err != nil {
		t.Fatal(err)
	}
	src[0] = 'x'
	v.SetSensitive(true)
	key := MustParseHeaderName("x-observed")
	m := NewHeaderMap()
	m.Insert(key, v)
	v.SetSensitive(false)
	backup := m.Clone()
	m.Insert(key, MustHeaderValue("updated"))
	entry := backup.Iter()[0].Value
	out := entry.Bytes()
	out[1] = 'y'
	entry.SetSensitive(false)
	got, ok := backup.Get(key)
	if !ok || !got.IsSensitive() || string(got.Bytes()) != want || !got.Equal(v) || !entry.Equal(v) {
		t.Fatalf("mutating input, result, or map changed an independent value: %x", got.Bytes())
	}
	if _, err = got.ToStr(); err != ErrHeaderValueToStr {
		t.Fatalf("non-ASCII value reported as text: %v", err)
	}
	empty, err := ParseHeaderValueBytes(nil)
	var zero HeaderValue
	if err != nil || zero.Bytes() != nil || empty.Clone().Bytes() == nil || !empty.Equal(zero) {
		t.Fatal("zero and parsed empty values must retain their byte representations")
	}
}

func TestClonedHeaderListsStayIndependent(t *testing.T) {
	key := MustParseHeaderName("x-list")
	source := NewHeaderMap()
	for _, value := range []string{"one", "two", "three"} {
		source.Append(key, MustHeaderValue(value))
	}
	left, right := source.Clone(), source.Clone()
	untouched := right.Clone()
	source.Append(key, MustHeaderValue("a"))
	left.Append(key, MustHeaderValue("b"))
	right.Append(key, MustHeaderValue("c"))
	left.SetFirst(key, MustHeaderValue("left"))
	right.SetFirst(key, MustHeaderValue("right"))
	check := func(m *HeaderMap, want ...string) {
		t.Helper()
		all := m.GetAll(key)
		if len(all) != len(want) {
			t.Fatalf("got %d values, want %q", len(all), want)
		}
		for i, v := range all {
			if !v.Equal(MustHeaderValue(want[i])) {
				t.Errorf("got value %d = %q, want %q", i, v.Bytes(), want[i])
			}
		}
	}
	check(source, "one", "two", "three", "a")
	check(left, "left", "two", "three", "b")
	check(right, "right", "two", "three", "c")
	source.SetFirst(key, MustHeaderValue("changed"))
	left.Remove(key)
	right.Insert(key, MustHeaderValue("single"))
	check(untouched, "one", "two", "three")
}

func TestHeaderValueStringAndByteInputs(t *testing.T) {
	for i := 0; i < 256; i++ {
		data := []byte{'a', byte(i), 'z'}
		str, e1 := ParseHeaderValue(string(data))
		bin, e2 := ParseHeaderValueBytes(data)
		if e1 != e2 || (e1 == nil) != (i == 9 || i >= 32 && i != 127) {
			t.Fatalf("byte %d: %v / %v", i, e1, e2)
		}
		if e1 != nil {
			continue
		}
		if !bytes.Equal(str.Bytes(), data) || bin.RawString() != string(data) || !bin.Equal(str) {
			t.Fatalf("byte %d changed while copying", i)
		}
		s, err := bin.ToStr()
		if (i < 127) != (err == nil) || err == nil && s != string(data) {
			t.Fatalf("byte %d returned %q %v", i, s, err)
		}
	}
}

func BenchmarkInvokeHeaders(b *testing.B) {
	fields := [][2]string{
		{"content-type", "application/json"},
		{"origin", "tauri://localhost"},
		{"accept", "*/*"},
		{"accept-language", "en"},
		{"user-agent", "WebKit"},
		{"tauri-callback", "1234567"},
		{"tauri-error", "7654321"},
		{"x-example", "a value with spaces"},
		{"x-list", "one"},
		{"x-list", "two"},
	}
	b.ReportAllocs()
	for b.Loop() {
		m := NewHeaderMap()
		for _, pair := range fields {
			name, err := ParseHeaderName(pair[0])
			if err != nil {
				b.Fatal(err)
			}
			value, err := ParseHeaderValue(pair[1])
			if err != nil {
				b.Fatal(err)
			}
			m.Append(name, value)
		}
		other := m.Clone()
		for _, h := range other.Iter() {
			if _, err := h.Value.ToStr(); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func TestNormalizedHeaderNamesOwnTheInput(t *testing.T) {
	for i := 0; i < 256; i++ {
		for _, prefix := range []string{"x-", "X-"} {
			input := append([]byte(prefix), byte(i))
			want, err := ParseHeaderNameBytes(input)
			if got, err2 := ParseHeaderName(string(input)); got != want || err2 != err {
				t.Fatalf("different parsing of %q: %q %v vs %q %v", input, got, err2, want, err)
			}
		}
	}
	for _, s := range []string{"tauri-callback", "Tauri-Callback", "TAURI-CALLBACK", "tauri-callbacK"} {
		buf := []byte(s)
		a, err := ParseHeaderNameBytes(buf)
		if err != nil {
			t.Fatal(err)
		}
		buf[0] = 'z'
		b, err := ParseHeaderName(s)
		if err != nil || a != b || a.String() != "tauri-callback" {
			t.Fatalf("name %q: %q %q %v", s, a, b, err)
		}
	}
	for _, s := range []string{"", "\x00a", "bad header", "UpperCASE\x7f", "ok-\x80", "a:bad"} {
		if _, err := ParseHeaderName(s); err != ErrInvalidHeaderName {
			t.Errorf("accepted name %q", s)
		}
	}
}

func TestHeaderMapAll(t *testing.T) {
	m := NewHeaderMap()
	for _, x := range [][2]string{{"x-one", "a"}, {"x-two", "b"}, {"X-ONE", "c"}, {"x-three", "d"}} {
		m.Append(MustParseHeaderName(x[0]), MustHeaderValue(x[1]))
	}
	m.RemoveStr("x-two")
	var got []string
	for name, value := range m.All() {
		got = append(got, name.String()+" "+value.RawString())
		value.SetSensitive(true)
	}
	if !slices.Equal(got, []string{"x-one a", "x-one c", "x-three d"}) {
		t.Errorf("header order %q", got)
	}
	visited := 0
	for _, v := range m.All() {
		if v.IsSensitive() {
			t.Fatal("changing an iterator value modified the map")
		}
		visited++
		break
	}
	if visited != 1 {
		t.Fatalf("visited %d", visited)
	}
	var empty *HeaderMap
	for range empty.All() {
		t.Fatal("nil map yielded a header")
	}
}

func TestLockedHeaderText(t *testing.T) {
	for _, v := range []string{"1.0.0", "1.4.1", "1.5.0", "1.6.0", "1.7.1", "", "other", "0.2.9"} {
		parser := TextHeadersForVersion(v)
		prior := v == "1.0.0" || v == "1.4.1" || v == "1.5.0"
		for _, s := range []string{"x\ty", "café", "가", "a☃b", "\x7f", "\n", "a\rb", "a\x00b"} {
			want := s == "x\ty" || prior && (s == "café" || s == "가" || s == "a☃b")
			got, err := parser.Parse(s)
			if (err == nil) != want || want && got.RawString() != s || !want && err != ErrInvalidHeaderValue {
				t.Errorf("http %s %q got %q %v", v, s, got.RawString(), err)
			}
		}
	}
}
