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

// Use real SoupMessageHeaders, without a display or an application loop.
// Only the accessor that would need a WebKitURISchemeRequest is replaced.
func schemeHeaderAPI(t testing.TB) *API {
	t.Helper()
	loaded, err := load()
	if err != nil {
		if os.Getenv("GOURI_NEED_WEBKITGTK") == "" && strings.Contains(err.Error(), "cannot open shared object") {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	a := *loaded
	a.schemeHeaders = func(request ID) ID { return request }
	return &a
}

func TestNativeSchemeRequestHeaders(t *testing.T) {
	a := schemeHeaderAPI(t)
	var got [][2]string
	visit := func(k, v string) { got = append(got, [2]string{k, v}) }
	a.SchemeRequestHeaders(0, visit)
	h := a.headersNew(0)
	a.SchemeRequestHeaders(h, visit)
	if len(got) != 0 {
		t.Errorf("absent or empty headers: %v", got)
	}
	want := [][2]string{{"X-First", "one"}, {"X-First", "two"}, {"X-Empty", ""}, {"X-Long", strings.Repeat("a", 1024)}}
	for _, kv := range want {
		a.headersAppend(h, kv[0], kv[1])
	}
	a.SchemeRequestHeaders(h, visit)
	a.headersUnref(h)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request headers changed: %v", got)
	}
}

func BenchmarkNativeSchemeRequestHeaders(b *testing.B) {
	a := schemeHeaderAPI(b)
	for _, n := range []int{0, 4, 12, 32} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			h := a.headersNew(0)
			defer a.headersUnref(h)
			for i := 0; i < n; i++ {
				a.headersAppend(h, "X-Custom-"+strconv.Itoa(i), "a medium-sized header value")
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
