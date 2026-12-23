// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/lib.rs (HTTP and cookie types re-exported
// from http 1.5.0 and cookie 0.18.3).
//
// Split from lib.go for readability.
//
// Still not represented as distinct validated types (kept as raw Go types):
//   - http::Method (Request.Method is string)
//   - http::Uri (Request.URI is string)
//   - http::StatusCode (Response.Status is int)
// Parsing, defaults, and formatting helpers for those types follow in a
// dedicated slice before the custom protocol / IPC swaps.

package wry

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"
)

const (
	maxHeaderNameLen = (1 << 16) - 1                         // http 1.5.0 src/header/mod.rs:142
	maxHeaderMapSize = 1 << 15                               // http 1.5.0 src/header/map.rs:289
	maxHeaderMapKeys = maxHeaderMapSize - maxHeaderMapSize/4 // usable_capacity(MAX_SIZE), map.rs:3704-3706
)

var (
	// ErrInvalidHeaderName matches http::header::InvalidHeaderName (http 1.5.0 src/header/name.rs:1488).
	ErrInvalidHeaderName = errors.New("invalid HTTP header name")
	// ErrInvalidHeaderValue matches http::header::InvalidHeaderValue (http 1.5.0 src/header/value.rs:577).
	ErrInvalidHeaderValue = errors.New("failed to parse header value")
	// ErrHeaderValueToStr matches http::header::ToStrError (http 1.5.0 src/header/value.rs:585).
	ErrHeaderValueToStr = errors.New("failed to convert header to a str")
	// ErrMaxSizeReached matches http::header::MaxSizeReached (http 1.5.0 src/header/map.rs:3695).
	ErrMaxSizeReached = errors.New("max size reached")
)

// headerChars matches HEADER_CHARS in http 1.5.0 src/header/name.rs:1006-1041.
// Every byte >= 128 maps to 0; uppercase ASCII maps to lowercase ASCII.
var headerChars = [256]byte{
	// 0x00..0x1f
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	// 0x20..0x2f
	0, '!', 0, '#', '$', '%', '&', '\'', 0, 0, '*', '+', 0, '-', '.', 0,
	// 0x30..0x3f
	'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', 0, 0, 0, 0, 0, 0,
	// 0x40..0x4f
	0, 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o',
	// 0x50..0x5f
	'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z', 0, 0, 0, '^', '_',
	// 0x60..0x6f
	'`', 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o',
	// 0x70..0x7f
	'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z', 0, '|', 0, '~', 0,
}

func isVisibleASCII(b byte) bool {
	// http 1.5.0 src/header/value.rs:558-560
	return (b >= 32 && b < 127) || b == '\t'
}

func isValidHeaderValueByte(b byte) bool {
	// http 1.5.0 src/header/value.rs:563-565
	return (b >= 32 && b != 127) || b == '\t'
}

// HeaderName models http::header::HeaderName (always validated RFC 9110 token,
// lowercased ASCII, length 1..=65535). The inner field is unexported so
// mixed-case or invalid names cannot bypass validation.
type HeaderName struct {
	raw string
}

// ParseHeaderName validates and lowercases src using HEADER_CHARS from http 1.5.0.
func ParseHeaderName(src string) (HeaderName, error) {
	return ParseHeaderNameBytes([]byte(src))
}

// ParseHeaderNameBytes validates and lowercases src using HEADER_CHARS from http 1.5.0.
func ParseHeaderNameBytes(src []byte) (HeaderName, error) {
	if len(src) == 0 || len(src) > maxHeaderNameLen {
		return HeaderName{}, ErrInvalidHeaderName
	}
	out := make([]byte, len(src))
	for i, b := range src {
		mapped := headerChars[b]
		if mapped == 0 {
			return HeaderName{}, ErrInvalidHeaderName
		}
		out[i] = mapped
	}
	return HeaderName{raw: string(out)}, nil
}

// MustParseHeaderName is a Go-only convenience helper that validates and
// lowercases src via ParseHeaderName, panicking on error.
// Unlike http::header::HeaderName::from_static (http 1.5.0 src/header/name.rs:1230-1255),
// it accepts and lowercases uppercase ASCII.
func MustParseHeaderName(src string) HeaderName {
	n, err := ParseHeaderName(src)
	if err != nil {
		panic(fmt.Sprintf("MustParseHeaderName(%q): %v", src, err))
	}
	return n
}

// String returns the lowercased header name.
func (n HeaderName) String() string { return n.raw }

// IsValid reports whether n was constructed from a valid header name.
func (n HeaderName) IsValid() bool { return n.raw != "" }

// HeaderValue models http::header::HeaderValue (opaque bytes validated against
// is_valid, with a sensitivity flag).
type HeaderValue struct {
	raw       []byte
	sensitive bool
}

// ParseHeaderValue validates s using is_valid (visible ASCII, HTAB, or obs-text
// bytes >= 128), matching http::HeaderValue::from_str.
func ParseHeaderValue(s string) (HeaderValue, error) {
	return ParseHeaderValueBytes([]byte(s))
}

// ParseHeaderValueBytes validates and copies b using is_valid, matching
// http::HeaderValue::from_bytes.
func ParseHeaderValueBytes(b []byte) (HeaderValue, error) {
	var bad bool
	for _, c := range b {
		if !isValidHeaderValueByte(c) {
			bad = true
		}
	}
	if bad {
		return HeaderValue{}, ErrInvalidHeaderValue
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	return HeaderValue{raw: cp}, nil
}

// MustHeaderValue validates s using is_visible_ascii (matching
// HeaderValue::from_static) and panics on invalid bytes.
func MustHeaderValue(s string) HeaderValue {
	for i := 0; i < len(s); i++ {
		if !isVisibleASCII(s[i]) {
			panic(fmt.Sprintf("MustHeaderValue(%q): %v", s, ErrInvalidHeaderValue))
		}
	}
	return HeaderValue{raw: []byte(s)}
}

// ToStr returns the value as a string if it contains only visible ASCII bytes
// (32..=126) or HTAB, matching HeaderValue::to_str.
func (v HeaderValue) ToStr() (string, error) {
	var bad bool
	for _, b := range v.raw {
		if !isVisibleASCII(b) {
			bad = true
		}
	}
	if bad {
		return "", ErrHeaderValueToStr
	}
	return string(v.raw), nil
}

// Bytes returns a copy of the underlying raw bytes.
func (v HeaderValue) Bytes() []byte {
	if v.raw == nil {
		return nil
	}
	cp := make([]byte, len(v.raw))
	copy(cp, v.raw)
	return cp
}

// Clone returns a deep copy of v preserving the sensitive flag.
func (v HeaderValue) Clone() HeaderValue {
	return HeaderValue{
		raw:       v.Bytes(),
		sensitive: v.sensitive,
	}
}

// Len returns the byte length of v.
func (v HeaderValue) Len() int { return len(v.raw) }

// IsEmpty reports whether v has length 0.
func (v HeaderValue) IsEmpty() bool { return len(v.raw) == 0 }

// IsSensitive reports whether v is marked sensitive.
func (v HeaderValue) IsSensitive() bool { return v.sensitive }

// SetSensitive marks whether v contains sensitive data.
func (v *HeaderValue) SetSensitive(sensitive bool) { v.sensitive = sensitive }

// Equal reports whether v and other have identical raw bytes.
func (v HeaderValue) Equal(other HeaderValue) bool { return bytes.Equal(v.raw, other.raw) }

// HeaderEntry is a single (name, value) pair yielded by HeaderMap.Iter.
type HeaderEntry struct {
	Name  HeaderName
	Value HeaderValue
}

// HeaderMap models http::HeaderMap from Rust's http crate (re-exported by wry).
//
// The underlying map is unexported so callers cannot insert unvalidated or
// mixed-case literal keys that bypass case-insensitive lookup.
// Values for a single key preserve insertion order; cross-key iteration order
// is unspecified (matching http::HeaderMap, which does not sort keys).
type HeaderMap struct {
	entries map[HeaderName][]HeaderValue
}

// NewHeaderMap creates an empty HeaderMap.
func NewHeaderMap() *HeaderMap {
	return &HeaderMap{entries: make(map[HeaderName][]HeaderValue)}
}

func (m *HeaderMap) ensure() {
	if m.entries == nil {
		m.entries = make(map[HeaderName][]HeaderValue)
	}
}

// TryInsert replaces all values for name with value, returning the first
// previous value, whether name was present, and ErrMaxSizeReached when the map
// is already at http::HeaderMap's MAX_SIZE usable key limit (24576).
// Matches HeaderMap::try_insert (http 1.5.0 src/header/map.rs:1331-1338,1777-1796):
// capacity is reserved before key lookup, so replacing an existing key at
// capacity also returns ErrMaxSizeReached without modifying the map.
func (m *HeaderMap) TryInsert(name HeaderName, value HeaderValue) (HeaderValue, bool, error) {
	if !name.IsValid() {
		panic("HeaderMap.TryInsert with zero HeaderName")
	}
	m.ensure()
	if len(m.entries) >= maxHeaderMapKeys {
		return HeaderValue{}, false, ErrMaxSizeReached
	}
	prev := m.entries[name]
	m.entries[name] = []HeaderValue{value.Clone()}
	if len(prev) == 0 {
		return HeaderValue{}, false, nil
	}
	return prev[0].Clone(), true, nil
}

// Insert replaces all values for name with value, returning the first previous
// value and true if name was already present (matching HeaderMap::insert).
// Panics if capacity exceeds maxHeaderMapKeys; use TryInsert to handle errors.
func (m *HeaderMap) Insert(name HeaderName, value HeaderValue) (HeaderValue, bool) {
	prev, existed, err := m.TryInsert(name, value)
	if err != nil {
		panic("size overflows MAX_SIZE")
	}
	return prev, existed
}

// TryAppend pushes value to the end of the values associated with name and
// returns whether name was previously present, or ErrMaxSizeReached when the
// map is already at http::HeaderMap's MAX_SIZE usable key limit (24576).
// Matches HeaderMap::try_append (http 1.5.0 src/header/map.rs:1474-1481,1777-1796):
// capacity is reserved before key lookup, so appending to an existing key at
// capacity also returns ErrMaxSizeReached without modifying the map.
func (m *HeaderMap) TryAppend(name HeaderName, value HeaderValue) (bool, error) {
	if !name.IsValid() {
		panic("HeaderMap.TryAppend with zero HeaderName")
	}
	m.ensure()
	if len(m.entries) >= maxHeaderMapKeys {
		return false, ErrMaxSizeReached
	}
	prev := m.entries[name]
	existed := len(prev) > 0
	m.entries[name] = append(prev, value.Clone())
	return existed, nil
}

// Append pushes value to the end of the values associated with name and returns
// true if name was previously present, false otherwise (matching HeaderMap::append).
// Panics if capacity exceeds maxHeaderMapKeys; use TryAppend to handle errors.
func (m *HeaderMap) Append(name HeaderName, value HeaderValue) bool {
	existed, err := m.TryAppend(name, value)
	if err != nil {
		panic("size overflows MAX_SIZE")
	}
	return existed
}

// Get returns a copy of the first value for name, matching HeaderMap::get.
func (m *HeaderMap) Get(name HeaderName) (HeaderValue, bool) {
	if m == nil || m.entries == nil || !name.IsValid() {
		return HeaderValue{}, false
	}
	vals := m.entries[name]
	if len(vals) == 0 {
		return HeaderValue{}, false
	}
	return vals[0].Clone(), true
}

// GetStr parses name case-insensitively and returns the first value, or
// (HeaderValue{}, false) if name is invalid or absent (matching HeaderMap::get(&str)).
func (m *HeaderMap) GetStr(name string) (HeaderValue, bool) {
	n, err := ParseHeaderName(name)
	if err != nil {
		return HeaderValue{}, false
	}
	return m.Get(n)
}

// GetAll returns copies of all values for name in insertion order.
func (m *HeaderMap) GetAll(name HeaderName) []HeaderValue {
	if m == nil || m.entries == nil || !name.IsValid() {
		return nil
	}
	vals := m.entries[name]
	if len(vals) == 0 {
		return nil
	}
	out := make([]HeaderValue, len(vals))
	for i, v := range vals {
		out[i] = v.Clone()
	}
	return out
}

// GetAllStr parses name case-insensitively and returns all values in insertion order.
func (m *HeaderMap) GetAllStr(name string) []HeaderValue {
	n, err := ParseHeaderName(name)
	if err != nil {
		return nil
	}
	return m.GetAll(n)
}

// ContainsKey reports whether name is present with at least one value.
func (m *HeaderMap) ContainsKey(name HeaderName) bool {
	if m == nil || m.entries == nil || !name.IsValid() {
		return false
	}
	return len(m.entries[name]) > 0
}

// ContainsKeyStr parses name case-insensitively and checks presence.
func (m *HeaderMap) ContainsKeyStr(name string) bool {
	n, err := ParseHeaderName(name)
	if err != nil {
		return false
	}
	return m.ContainsKey(n)
}

// Remove deletes all values for name and returns the first value if present
// (matching HeaderMap::remove).
func (m *HeaderMap) Remove(name HeaderName) (HeaderValue, bool) {
	if m == nil || m.entries == nil || !name.IsValid() {
		return HeaderValue{}, false
	}
	vals := m.entries[name]
	delete(m.entries, name)
	if len(vals) == 0 {
		return HeaderValue{}, false
	}
	return vals[0].Clone(), true
}

// RemoveStr parses name case-insensitively and removes all values for it.
func (m *HeaderMap) RemoveStr(name string) (HeaderValue, bool) {
	n, err := ParseHeaderName(name)
	if err != nil {
		return HeaderValue{}, false
	}
	return m.Remove(n)
}

// Len returns the total number of (name, value) pairs stored in m.
func (m *HeaderMap) Len() int {
	if m == nil {
		return 0
	}
	n := 0
	for _, vals := range m.entries {
		n += len(vals)
	}
	return n
}

// KeysLen returns the number of distinct header names with at least one value.
func (m *HeaderMap) KeysLen() int {
	if m == nil {
		return 0
	}
	n := 0
	for _, vals := range m.entries {
		if len(vals) > 0 {
			n++
		}
	}
	return n
}

// IsEmpty reports whether m has no header values.
func (m *HeaderMap) IsEmpty() bool { return m.Len() == 0 }

// Clone returns a deep copy of m (nil stays nil).
func (m *HeaderMap) Clone() *HeaderMap {
	if m == nil {
		return nil
	}
	cp := &HeaderMap{entries: make(map[HeaderName][]HeaderValue, len(m.entries))}
	for k, vals := range m.entries {
		if len(vals) == 0 {
			continue
		}
		vc := make([]HeaderValue, len(vals))
		for i, v := range vals {
			vc[i] = v.Clone()
		}
		cp.entries[k] = vc
	}
	return cp
}

// Iter returns all (name, value) pairs. Cross-key order is unspecified (matching
// http::HeaderMap); values for a given key remain in insertion order.
func (m *HeaderMap) Iter() []HeaderEntry {
	if m == nil || len(m.entries) == 0 {
		return nil
	}
	out := make([]HeaderEntry, 0, m.Len())
	for k, vals := range m.entries {
		for _, v := range vals {
			out = append(out, HeaderEntry{Name: k, Value: v.Clone()})
		}
	}
	return out
}

// HeaderMapFromHTTP converts a net/http.Header into a validated HeaderMap.
// Invalid header names or values return an error. Cross-key order when distinct
// Go map keys fold to the same HeaderName is unspecified (net/http.Header is a map).
func HeaderMapFromHTTP(h http.Header) (*HeaderMap, error) {
	if h == nil {
		return nil, nil
	}
	m := NewHeaderMap()
	for k, vals := range h {
		name, err := ParseHeaderName(k)
		if err != nil {
			return nil, err
		}
		for _, rawVal := range vals {
			val, err := ParseHeaderValue(rawVal)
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

// ToHTTPHeader converts m into a net/http.Header using Add (which applies MIME
// canonicalization). Values containing non-visible ASCII bytes return ErrHeaderValueToStr.
func (m *HeaderMap) ToHTTPHeader() (http.Header, error) {
	if m == nil {
		return nil, nil
	}
	h := make(http.Header, len(m.entries))
	for k, vals := range m.entries {
		for _, v := range vals {
			s, err := v.ToStr()
			if err != nil {
				return nil, err
			}
			h.Add(k.String(), s)
		}
	}
	return h, nil
}

// Version models http::Version (http 1.5.0 src/version.rs).
type Version int

// HTTP versions in upstream order.
const (
	HTTPVersion09 Version = iota
	HTTPVersion10
	HTTPVersion11
	HTTPVersion2
	HTTPVersion3
)

// DefaultHTTPVersion returns Version::default() (HTTP/1.1).
func DefaultHTTPVersion() Version { return HTTPVersion11 }

// String formats v matching http::Version's Debug implementation.
func (v Version) String() string {
	switch v {
	case HTTPVersion09:
		return "HTTP/0.9"
	case HTTPVersion10:
		return "HTTP/1.0"
	case HTTPVersion11:
		return "HTTP/1.1"
	case HTTPVersion2:
		return "HTTP/2.0"
	case HTTPVersion3:
		return "HTTP/3.0"
	default:
		return fmt.Sprintf("Version(%d)", int(v))
	}
}

// Extensions models http::Extensions (a type-keyed map attached to Request/Response parts).
type Extensions struct {
	items map[reflect.Type]any
}

// NewExtensions creates an empty Extensions map.
func NewExtensions() *Extensions {
	return &Extensions{items: make(map[reflect.Type]any)}
}

// Insert stores val under its dynamic type and returns any previous value.
func (e *Extensions) Insert(val any) (any, bool) {
	if e.items == nil {
		e.items = make(map[reflect.Type]any)
	}
	t := reflect.TypeOf(val)
	prev, ok := e.items[t]
	e.items[t] = val
	return prev, ok
}

// Get retrieves the value stored under the type T.
func GetExtension[T any](e *Extensions) (T, bool) {
	var zero T
	if e == nil || e.items == nil {
		return zero, false
	}
	t := reflect.TypeOf((*T)(nil)).Elem()
	v, ok := e.items[t]
	if !ok {
		return zero, false
	}
	out, ok := v.(T)
	return out, ok
}

// Clone returns a shallow copy of the type map (nil stays nil).
func (e *Extensions) Clone() *Extensions {
	if e == nil {
		return nil
	}
	cp := &Extensions{items: make(map[reflect.Type]any, len(e.items))}
	for k, v := range e.items {
		cp.items[k] = v
	}
	return cp
}

// Request models http::Request<T> for custom protocols and IPC handlers.
//
// Still not represented as upstream validated types: Method (raw string instead
// of http::Method) and URI (raw string instead of http::Uri).
type Request[T any] struct {
	Method     string
	URI        string
	Version    Version
	Headers    *HeaderMap
	Extensions *Extensions
	Body       T
}

// Response models http::Response<T> for custom protocols.
//
// Still not represented as upstream validated type: Status (raw int instead of
// http::StatusCode).
type Response[T any] struct {
	Status     int
	Version    Version
	Headers    *HeaderMap
	Extensions *Extensions
	Body       T
}

// DefaultResponse returns http::Response::builder().body(body):
// Status 200 OK, Version HTTP/1.1, empty HeaderMap.
func DefaultResponse[T any](body T) Response[T] {
	return Response[T]{
		Status:  http.StatusOK,
		Version: DefaultHTTPVersion(),
		Headers: NewHeaderMap(),
		Body:    body,
	}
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
