// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/lib.rs (re-exports from http 1.5.0 and
// cookie 0.18.3 types).
//
// HTTP types are aliased directly from internal/port/http (matching wry's
// `pub use http;`). net/http boundary helpers live here so internal/port/http
// never imports net/http or net/url.

package wry

import (
	"net/http"
	"strings"
	"time"

	porthttp "github.com/choism4/gouri/internal/port/http"
)

// Re-exported HTTP errors matching http 1.5.0.
var (
	ErrInvalidHeaderName  = porthttp.ErrInvalidHeaderName
	ErrInvalidHeaderValue = porthttp.ErrInvalidHeaderValue
	ErrHeaderValueToStr   = porthttp.ErrHeaderValueToStr
	ErrMaxSizeReached     = porthttp.ErrMaxSizeReached
)

// Re-exported HTTP types from internal/port/http.
type (
	HeaderName      = porthttp.HeaderName
	HeaderValue     = porthttp.HeaderValue
	HeaderEntry     = porthttp.HeaderEntry
	HeaderMap       = porthttp.HeaderMap
	Version         = porthttp.Version
	Extensions      = porthttp.Extensions
	Request[T any]  = porthttp.Request[T]
	Response[T any] = porthttp.Response[T]
)

// Re-exported HTTP version constants.
const (
	HTTPVersion09 = porthttp.HTTP09
	HTTPVersion10 = porthttp.HTTP10
	HTTPVersion11 = porthttp.HTTP11
	HTTPVersion2  = porthttp.HTTP2
	HTTPVersion3  = porthttp.HTTP3
)

// Re-exported HTTP constructors and parsers.
func ParseHeaderName(src string) (HeaderName, error)      { return porthttp.ParseHeaderName(src) }
func ParseHeaderNameBytes(src []byte) (HeaderName, error) { return porthttp.ParseHeaderNameBytes(src) }
func MustParseHeaderName(src string) HeaderName           { return porthttp.MustParseHeaderName(src) }
func ParseHeaderValue(s string) (HeaderValue, error)      { return porthttp.ParseHeaderValue(s) }
func ParseHeaderValueBytes(b []byte) (HeaderValue, error) { return porthttp.ParseHeaderValueBytes(b) }
func MustHeaderValue(s string) HeaderValue                { return porthttp.MustHeaderValue(s) }
func NewHeaderMap() *HeaderMap                            { return porthttp.NewHeaderMap() }
func DefaultHTTPVersion() Version                         { return porthttp.DefaultVersion() }
func NewExtensions() *Extensions                          { return porthttp.NewExtensions() }
func GetExtension[T any](e *Extensions) (T, bool)         { return porthttp.GetExtension[T](e) }
func DefaultResponse[T any](body T) Response[T]           { return porthttp.NewResponse(body) }

// HeaderMapFromHTTP converts a net/http.Header into a validated HeaderMap.
// Invalid header names or values return an error. Cross-key order when distinct
// Go map keys fold to the same HeaderName is unspecified (net/http.Header is a map).
func HeaderMapFromHTTP(h http.Header) (*HeaderMap, error) {
	if h == nil {
		return nil, nil
	}
	m := porthttp.NewHeaderMap()
	for k, vals := range h {
		name, err := porthttp.ParseHeaderName(k)
		if err != nil {
			return nil, err
		}
		for _, rawVal := range vals {
			val, err := porthttp.ParseHeaderValue(rawVal)
			if err != nil {
				return nil, err
			}
			if _, err := m.TryAppend(name, val); err != nil {
				return nil, err
			}
		}
	}
	return m, nil
}

// HeaderMapToHTTP converts m into a net/http.Header using Add (which applies
// MIME canonicalization). Values containing non-visible ASCII bytes return
// ErrHeaderValueToStr.
func HeaderMapToHTTP(m *HeaderMap) (http.Header, error) {
	if m == nil {
		return nil, nil
	}
	h := make(http.Header, m.KeysLen())
	for _, entry := range m.Iter() {
		s, err := entry.Value.ToStr()
		if err != nil {
			return nil, err
		}
		h.Add(entry.Name.String(), s)
	}
	return h, nil
}

// SameSite models cookie::SameSite (cookie 0.18.3 src/same_site.rs).
type SameSite int

// SameSite values in upstream declaration order.
const (
	SameSiteStrict SameSite = iota
	SameSiteLax
	SameSiteNone
)

// CookieDuration models cookie::time::Duration so MaxAge preserves full
// i64 whole seconds beyond Go time.Duration's ~292-year range.
type CookieDuration struct {
	Seconds int64
	Nanos   int32
}

// WholeSeconds returns the signed whole-second component (matching
// time::Duration::whole_seconds).
func (d CookieDuration) WholeSeconds() int64 { return d.Seconds }

// Cookie models cookie::Cookie<'static> (cookie 0.18.3 src/lib.rs:215-239).
//
// Secure, HTTPOnly, and Partitioned use *bool to preserve the distinction
// between omitted (nil), explicit false (&false), and explicit true (&true),
// which net/http.Cookie collapses. WebView2 and WKWebView backends inspect
// presence directly before invoking native cookie setters.
type Cookie struct {
	Name        string
	Value       string
	Expires     *time.Time
	MaxAge      *CookieDuration
	Domain      *string
	Path        *string
	Secure      *bool
	HTTPOnly    *bool
	SameSite    *SameSite
	Partitioned *bool
}

// DomainNormalized returns Domain with at most one leading '.' stripped,
// matching cookie 0.18.3 src/lib.rs:777-784 (e.g. "..crates.io" -> ".crates.io").
func (c *Cookie) DomainNormalized() *string {
	if c == nil || c.Domain == nil {
		return nil
	}
	d := strings.TrimPrefix(*c.Domain, ".")
	return &d
}
