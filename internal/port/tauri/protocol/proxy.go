// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/protocol/tauri.rs:196-272 (proxy_dev_request).

package protocol

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
)

// CachedResponse stores a cached mobile dev-server response matching tauri's
// CachedResponse in src/protocol/tauri.rs.
type CachedResponse struct {
	Status  int
	Headers []Header
	Body    []byte
}

// DevResponseCache stores cached dev-server responses keyed by target URL.
// Safe for concurrent use.
type DevResponseCache struct {
	mu      sync.Mutex
	entries map[string]CachedResponse
}

// NewDevResponseCache returns an empty DevResponseCache.
func NewDevResponseCache() *DevResponseCache {
	return &DevResponseCache{entries: make(map[string]CachedResponse)}
}

func (c *DevResponseCache) get(targetURL string) (CachedResponse, bool) {
	if c == nil {
		return CachedResponse{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[targetURL]
	if !ok {
		return CachedResponse{}, false
	}
	return CachedResponse{
		Status:  v.Status,
		Headers: append([]Header(nil), v.Headers...),
		Body:    append([]byte(nil), v.Body...),
	}, true
}

func (c *DevResponseCache) put(targetURL string, resp CachedResponse) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]CachedResponse)
	}
	c.entries[targetURL] = CachedResponse{
		Status:  resp.Status,
		Headers: append([]Header(nil), resp.Headers...),
		Body:    append([]byte(nil), resp.Body...),
	}
}

// ProxyDevRequest translates tauri 2.12.7 src/protocol/tauri.rs::proxy_dev_request
// (#[cfg(all(dev, mobile))]) for shared iOS and Android callers.
//
// targetOS controls the iOS-specific error guidance when sending fails
// ("ios" enables localhost vs Local Network permission hints, matching
// cfg!(target_os = "ios")). A nil client uses http.DefaultClient; a nil cache
// disables 304 response caching.
//
// Departures from upstream:
//   - Response header keys are lowercased and sorted alphabetically for
//     determinism (matching http::HeaderMap lowercase names; map iteration
//     order is not reproduced).
//   - Request errors from client.Do never carry an HTTP status code in net/http,
//     so upstream's `e.status()` error branch (tauri.rs:220-221) has no Go
//     equivalent.
func ProxyDevRequest(
	client *http.Client,
	baseURL string,
	cache *DevResponseCache,
	path string,
	base Response,
	req Request,
	targetOS string,
) (Response, error) {
	targetURL := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	httpReq, err := http.NewRequest(method, targetURL, bytes.NewReader(req.Body))
	if err != nil {
		return Response{}, err
	}
	for _, h := range req.Headers {
		if strings.EqualFold(h.Name, "Host") {
			httpReq.Host = h.Value
			continue
		}
		httpReq.Header.Add(h.Name, h.Value)
	}
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("Failed to request %s: %w%s", targetURL, err, devProxyErrorHint(targetURL, targetOS))
	}
	defer resp.Body.Close()

	// Copy base.Headers so appending never mutates the caller's backing slice.
	base.Headers = append([]Header(nil), base.Headers...)

	if resp.StatusCode == http.StatusNotModified {
		if cached, ok := cache.get(targetURL); ok {
			for _, h := range cached.Headers {
				base.AddHeader(h.Name, h.Value)
			}
			base.Status = cached.Status
			base.Body = cached.Body
			return base, nil
		}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, err
	}
	hdrs := flattenHTTPHeaders(resp.Header)
	cache.put(targetURL, CachedResponse{
		Status:  resp.StatusCode,
		Headers: hdrs,
		Body:    body,
	})
	for _, h := range hdrs {
		base.AddHeader(h.Name, h.Value)
	}
	base.Status = resp.StatusCode
	base.Body = body
	return base, nil
}

func devProxyErrorHint(targetURL, targetOS string) string {
	if targetOS != "ios" {
		return ""
	}
	u, err := url.Parse(targetURL)
	if err == nil {
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return ", the development server URL points to localhost, which on a physical device resolves to the device itself rather than your machine. Run `tauri ios dev --host` to expose the development server on your network address (it must be configured to listen on the `TAURI_DEV_HOST` address). If you are running on a simulator, make sure the development server is running."
		}
	}
	return ", did you grant local network permissions? That is required to reach the development server. Please grant the permission via the prompt or in `Settings > Privacy & Security > Local Network` and restart the app. See https://support.apple.com/en-us/102229 for more information."
}

func flattenHTTPHeaders(h http.Header) []Header {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []Header
	for _, k := range keys {
		lower := strings.ToLower(k)
		for _, v := range h[k] {
			out = append(out, Header{Name: lower, Value: v})
		}
	}
	return out
}
