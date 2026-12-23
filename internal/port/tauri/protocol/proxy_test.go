// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package protocol

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

var errTestRefused = errors.New("connection refused")

type failingRoundTripper struct{}

func (failingRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errTestRefused
}

func headerValues(hs []Header, name string) []string {
	var out []string
	for _, h := range hs {
		if h.Name == name {
			out = append(out, h.Value)
		}
	}
	return out
}

func TestProxyDevRequestForwardingAndCache(t *testing.T) {
	var seenMethod, seenPath, seenReqHdr, seenHost, seenBody string
	return304 := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenReqHdr = r.Header.Get("X-Client")
		seenHost = r.Host
		b, _ := io.ReadAll(r.Body)
		seenBody = string(b)
		if return304 {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Add("X-Multi", "one")
		w.Header().Add("X-Multi", "two")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("console.log('hi')"))
	}))
	defer srv.Close()

	cache := NewDevResponseCache()
	backing := make([]Header, 1, 8)
	backing[0] = Header{Name: "Access-Control-Allow-Origin", Value: "tauri://localhost"}
	base := Response{Headers: backing}

	resp, err := ProxyDevRequest(
		srv.Client(),
		srv.URL+"/",
		cache,
		"/assets/app.js",
		base,
		Request{
			Method: http.MethodPost,
			Headers: []Header{
				{Name: "X-Client", Value: "gouri"},
				{Name: "Host", Value: "custom.example:1234"},
			},
			Body: []byte("ping"),
		},
		"android",
	)
	if err != nil {
		t.Fatalf("ProxyDevRequest failed: %v", err)
	}
	if seenMethod != http.MethodPost || seenPath != "/assets/app.js" || seenReqHdr != "gouri" || seenHost != "custom.example:1234" || seenBody != "ping" {
		t.Fatalf("unexpected forwarded request: method=%q path=%q hdr=%q host=%q body=%q", seenMethod, seenPath, seenReqHdr, seenHost, seenBody)
	}
	if resp.Status != http.StatusCreated || string(resp.Body) != "console.log('hi')" {
		t.Fatalf("unexpected response: status=%d body=%q", resp.Status, resp.Body)
	}
	// Base headers preserved and backing slice not mutated.
	if v, ok := resp.GetHeader("Access-Control-Allow-Origin"); !ok || v != "tauri://localhost" {
		t.Fatalf("base header dropped: %+v", resp.Headers)
	}
	if got := backing[:cap(backing)][1]; got != (Header{}) {
		t.Fatalf("base.Headers backing slice mutated: %+v", got)
	}
	// Lowercase header names and multi-value headers preserved (kills M13).
	if vals := headerValues(resp.Headers, "content-type"); !slices.Equal(vals, []string{"text/javascript"}) {
		t.Fatalf("content-type headers = %v, want [text/javascript]", vals)
	}
	if vals := headerValues(resp.Headers, "x-multi"); !slices.Equal(vals, []string{"one", "two"}) {
		t.Fatalf("x-multi headers = %v, want [one two]", vals)
	}

	// 304 Not Modified serves cached status, headers (including multi-value), base headers, and body (kills M14).
	return304 = true
	cachedResp, err := ProxyDevRequest(srv.Client(), srv.URL, cache, "assets/app.js", base, Request{}, "ios")
	if err != nil {
		t.Fatalf("304 cached ProxyDevRequest failed: %v", err)
	}
	if cachedResp.Status != http.StatusCreated || string(cachedResp.Body) != "console.log('hi')" {
		t.Fatalf("304 did not return cached response: status=%d body=%q", cachedResp.Status, cachedResp.Body)
	}
	if v, ok := cachedResp.GetHeader("Access-Control-Allow-Origin"); !ok || v != "tauri://localhost" {
		t.Fatalf("304 dropped base header: %+v", cachedResp.Headers)
	}
	if vals := headerValues(cachedResp.Headers, "content-type"); !slices.Equal(vals, []string{"text/javascript"}) {
		t.Fatalf("304 content-type = %v, want [text/javascript]", vals)
	}
	if vals := headerValues(cachedResp.Headers, "x-multi"); !slices.Equal(vals, []string{"one", "two"}) {
		t.Fatalf("304 x-multi = %v, want [one two]", vals)
	}

	// 304 cache miss returns 304 directly.
	missResp, err := ProxyDevRequest(srv.Client(), srv.URL, NewDevResponseCache(), "assets/miss.js", Response{}, Request{}, "android")
	if err != nil {
		t.Fatalf("304 miss failed: %v", err)
	}
	if missResp.Status != http.StatusNotModified || len(missResp.Body) != 0 {
		t.Fatalf("304 miss unexpected: status=%d body=%q", missResp.Status, missResp.Body)
	}

	// Mutating returned body does not corrupt cache.
	cachedResp.Body[0] = 'X'
	again, err := ProxyDevRequest(srv.Client(), srv.URL, cache, "assets/app.js", Response{}, Request{}, "ios")
	if err != nil || string(again.Body) != "console.log('hi')" {
		t.Fatalf("cache mutated by caller: %q err=%v", again.Body, err)
	}
}

func TestProxyDevRequestErrorHints(t *testing.T) {
	failClient := &http.Client{Transport: failingRoundTripper{}}

	// iOS localhost hint (127.0.0.1 / localhost / LOCALHOST / [::1]).
	for _, u := range []string{"http://127.0.0.1:1", "http://localhost:1", "http://LOCALHOST:1", "http://[::1]:1"} {
		_, err := ProxyDevRequest(failClient, u, nil, "/x", Response{}, Request{}, "ios")
		wantPrefix := "Failed to request " + u + "/x: "
		if err == nil || !strings.HasPrefix(err.Error(), wantPrefix) || !errors.Is(err, errTestRefused) || !strings.Contains(err.Error(), "tauri ios dev --host") {
			t.Fatalf("unexpected iOS localhost error for %s: %v", u, err)
		}
	}
	// iOS non-localhost LAN permission hint.
	_, err := ProxyDevRequest(failClient, "http://192.0.2.1:1", nil, "/x", Response{}, Request{}, "ios")
	if err == nil || !strings.HasPrefix(err.Error(), "Failed to request http://192.0.2.1:1/x: ") || !errors.Is(err, errTestRefused) || !strings.Contains(err.Error(), "local network permissions") {
		t.Fatalf("expected iOS LAN hint, got %v", err)
	}
	// Android / non-iOS has prefix + wrapped error and no iOS hint.
	_, err = ProxyDevRequest(failClient, "http://127.0.0.1:1", nil, "/x", Response{}, Request{}, "android")
	if err == nil || !strings.HasPrefix(err.Error(), "Failed to request http://127.0.0.1:1/x: ") || !errors.Is(err, errTestRefused) || strings.Contains(err.Error(), "tauri ios dev") || strings.Contains(err.Error(), "local network") {
		t.Fatalf("unexpected android error: %v", err)
	}
}
