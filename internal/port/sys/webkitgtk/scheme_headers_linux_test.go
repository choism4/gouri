//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// Use native streams and headers without a display or application loop.
// The request itself is a stand-in for the stream or headers it supplies.
func schemeTestAPI(t testing.TB) *API {
	t.Helper()
	loaded, err := load()
	if err != nil {
		if os.Getenv("GOURI_NEED_WEBKITGTK") == "" && strings.Contains(err.Error(), "cannot open shared object") {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	a := *loaded
	a.schemeBody = func(request ID) ID { return request }
	a.schemeHeaders = func(request ID) ID { return request }
	return &a
}

func TestNativeSchemeRequestHeaders(t *testing.T) {
	a := schemeTestAPI(t)
	var got [][2]string
	visit := func(k, v string) { got = append(got, [2]string{k, v}) }
	a.SchemeRequestHeaders(0, visit)
	h := a.headersNew(0)
	a.SchemeRequestHeaders(h, visit)
	if len(got) != 0 {
		t.Errorf("absent or empty headers: %v", got)
	}
	want := [][2]string{{"X-First", "one"}, {"X-First", "two"}, {"X-Empty", ""}, {"X-Long", strings.Repeat("a", 1024)}}
	a.appendHeaders(h, want)
	a.SchemeRequestHeaders(h, visit)
	a.headersUnref(h)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request headers changed: %v", got)
	}
}

func BenchmarkNativeSchemeRequestHeaders(b *testing.B) {
	a := schemeTestAPI(b)
	for _, n := range []int{0, 4, 12, 32} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			h := a.headersNew(0)
			defer a.headersUnref(h)
			for i := 0; i < n; i++ {
				a.appendHeaders(h, [][2]string{{"X-Custom-" + strconv.Itoa(i), "a medium-sized header value"}})
			}
			count := 0
			visit := func(k, v string) { count++ }
			b.ReportAllocs()
			for b.Loop() {
				a.SchemeRequestHeaders(h, visit)
			}
			if count != n*b.N {
				b.Fatalf("visited %d headers", count)
			}
		})
	}
}

func TestNativeSchemeResponseHeaders(t *testing.T) {
	a := schemeTestAPI(t)
	h := a.headersNew(1)
	defer a.headersUnref(h)
	a.appendHeaders(h, nil)
	want := [][2]string{{"Content-Type", "application/json"}, {"Set-Cookie", "one=value"}, {"Set-Cookie", "two=value"}, {"X-Empty", ""}, {"X-Large", strings.Repeat("j", 8192)}, {"X-Name", "x"}}
	a.appendHeaders(h, want)
	var got [][2]string
	a.SchemeRequestHeaders(h, func(k, v string) { got = append(got, [2]string{k, v}) })
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("header contents or order changed: %d headers", len(got))
	}
}

func BenchmarkNativeSchemeResponseHeaders(b *testing.B) {
	a := schemeTestAPI(b)
	for _, n := range []int{0, 4, 12, 32} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			headers := make([][2]string, n)
			for i := range headers {
				headers[i] = [2]string{"X-Header-" + strconv.Itoa(i), "a medium-sized header value"}
			}
			b.ReportAllocs()
			for b.Loop() {
				h := a.headersNew(1)
				a.appendHeaders(h, headers)
				a.headersUnref(h)
			}
		})
	}
}
