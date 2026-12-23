// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/protocol/mod.rs.

package protocol

import "strings"

// Header represents a single HTTP response header name/value pair in insertion order.
type Header struct {
	Name  string
	Value string
}

// Request represents the subset of http::Request<Vec<u8>> inspected by Tauri protocol handlers.
type Request struct {
	Method  string
	URI     string
	Scheme  string
	Path    string
	Headers []Header
	Body    []byte
}

// GetHeader performs a case-insensitive lookup returning the first matching header value.
func (r Request) GetHeader(name string) (string, bool) {
	for _, h := range r.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value, true
		}
	}
	return "", false
}

// Response represents the http::Response<Cow<'static, [u8]>> produced by protocol handlers.
type Response struct {
	Status  int
	Headers []Header
	Body    []byte
}

// AddHeader appends a header entry (matching http::response::Builder::header).
func (r *Response) AddHeader(name, value string) {
	r.Headers = append(r.Headers, Header{Name: name, Value: value})
}

// SetHeader replaces all existing header entries with the same name (case-insensitive),
// matching HeaderMap::insert.
func (r *Response) SetHeader(name, value string) {
	kept := r.Headers[:0]
	for _, h := range r.Headers {
		if !strings.EqualFold(h.Name, name) {
			kept = append(kept, h)
		}
	}
	r.Headers = append(kept, Header{Name: name, Value: value})
}

// GetHeader returns the first header value matching name (case-insensitive).
func (r Response) GetHeader(name string) (string, bool) {
	for _, h := range r.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value, true
		}
	}
	return "", false
}

// EncodeURIComponent mirrors percent_encoding::utf8_percent_encode(input, ENCODE_URI_COMPONENT),
// leaving A-Z a-z 0-9 - _ . ! ~ * ' ( ) unescaped.
func EncodeURIComponent(input string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(input))
	for i := 0; i < len(input); i++ {
		c := input[i]
		if isURIComponentUnescaped(c) {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0F])
		}
	}
	return b.String()
}

func isURIComponentUnescaped(c byte) bool {
	if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
		return true
	}
	switch c {
	case '-', '_', '.', '!', '~', '*', '\'', '(', ')':
		return true
	default:
		return false
	}
}

// Origin translates src/protocol/mod.rs::origin.
// When isWindowsOrAndroid is true, returns http(s)://{scheme}.localhost;
// otherwise returns {scheme}://localhost.
func Origin(scheme string, useHTTPS bool, isWindowsOrAndroid bool) string {
	if isWindowsOrAndroid {
		httpScheme := "http"
		if useHTTPS {
			httpScheme = "https"
		}
		return httpScheme + "://" + scheme + ".localhost"
	}
	return scheme + "://localhost"
}
