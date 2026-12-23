// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/request.rs.

package http

import "errors"

var errBuilderConsumed = errors.New("http builder already consumed")

// RequestParts holds the component parts of an HTTP request (http::request::Parts).
type RequestParts struct {
	Method     Method
	URI        URI
	Version    Version
	Headers    *HeaderMap
	Extensions *Extensions
}

func newDefaultRequestParts() RequestParts {
	return RequestParts{
		Method:     DefaultMethod(),
		URI:        DefaultURI(),
		Version:    DefaultVersion(),
		Headers:    NewHeaderMap(),
		Extensions: NewExtensions(),
	}
}

// Request models http::Request<T>.
type Request[T any] struct {
	Method     Method
	URI        URI
	Version    Version
	Headers    *HeaderMap
	Extensions *Extensions
	Body       T
}

// NewRequest returns Request::new(body) with defaults GET, /, HTTP/1.1, empty
// HeaderMap, and empty Extensions (src/request.rs:199-210,709-716).
func NewRequest[T any](body T) Request[T] {
	p := newDefaultRequestParts()
	return Request[T]{
		Method:     p.Method,
		URI:        p.URI,
		Version:    p.Version,
		Headers:    p.Headers,
		Extensions: p.Extensions,
		Body:       body,
	}
}

// IntoParts decomposes r into its parts and body.
func (r Request[T]) IntoParts() (RequestParts, T) {
	return RequestParts{
		Method:     r.Method,
		URI:        r.URI,
		Version:    r.Version,
		Headers:    r.Headers,
		Extensions: r.Extensions,
	}, r.Body
}

// RequestFromParts constructs a Request from parts and body.
func RequestFromParts[T any](parts RequestParts, body T) Request[T] {
	return Request[T]{
		Method:     parts.Method,
		URI:        parts.URI,
		Version:    parts.Version,
		Headers:    parts.Headers,
		Extensions: parts.Extensions,
		Body:       body,
	}
}

// MapRequest replaces r's body by applying fn while preserving all parts.
func MapRequest[T any, U any](r Request[T], fn func(T) U) Request[U] {
	parts, body := r.IntoParts()
	return RequestFromParts(parts, fn(body))
}

// RequestBuilder constructs a Request with first-error-wins and
// consume-on-build semantics (http::request::Builder).
type RequestBuilder struct {
	head     RequestParts
	err      error
	consumed bool
}

// NewRequestBuilder creates a RequestBuilder initialized to GET, /, HTTP/1.1.
func NewRequestBuilder() *RequestBuilder {
	return &RequestBuilder{head: newDefaultRequestParts()}
}

func (b *RequestBuilder) recordError(err error) {
	if b.err == nil && err != nil {
		b.err = wrapError(err)
	}
}

// Method parses and sets the HTTP method.
func (b *RequestBuilder) Method(s string) *RequestBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	m, err := ParseMethod(s)
	if err != nil {
		b.recordError(err)
		return b
	}
	b.head.Method = m
	return b
}

// MethodValue sets an already-parsed Method.
func (b *RequestBuilder) MethodValue(m Method) *RequestBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	b.head.Method = m
	return b
}

// URI parses and sets the request URI.
func (b *RequestBuilder) URI(s string) *RequestBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	u, err := ParseURI(s)
	if err != nil {
		b.recordError(err)
		return b
	}
	b.head.URI = u
	return b
}

// URIValue sets an already-parsed URI.
func (b *RequestBuilder) URIValue(u URI) *RequestBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	b.head.URI = u
	return b
}

// Version sets the HTTP version.
func (b *RequestBuilder) Version(v Version) *RequestBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	b.head.Version = v
	return b
}

// Header parses and appends a header key/value pair using TryAppend.
func (b *RequestBuilder) Header(name, value string) *RequestBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	hn, err := ParseHeaderName(name)
	if err != nil {
		b.recordError(err)
		return b
	}
	hv, err := ParseHeaderValue(value)
	if err != nil {
		b.recordError(err)
		return b
	}
	if _, err := b.head.Headers.TryAppend(hn, hv); err != nil {
		b.recordError(err)
		return b
	}
	return b
}

// HeaderValue appends an already-parsed HeaderName/HeaderValue pair.
func (b *RequestBuilder) HeaderValue(name HeaderName, value HeaderValue) *RequestBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	if _, err := b.head.Headers.TryAppend(name, value); err != nil {
		b.recordError(err)
		return b
	}
	return b
}

// HeadersMut returns the builder's mutable HeaderMap while the builder has no
// recorded error and has not been consumed, or nil otherwise
// (matching Request::builder().headers_mut(), src/request.rs:950).
func (b *RequestBuilder) HeadersMut() *HeaderMap {
	if b == nil || b.err != nil || b.consumed {
		return nil
	}
	return b.head.Headers
}

// Extension inserts an extension value.
func (b *RequestBuilder) Extension(val any) *RequestBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	if b.head.Extensions == nil {
		b.head.Extensions = NewExtensions()
	}
	b.head.Extensions.Insert(val)
	return b
}

// BuildRequest consumes b, detaches and clones its Headers and Extensions so
// neither the builder nor any earlier HeadersMut() reference can mutate the
// finished message, and returns the constructed Request[T] (or the first error).
func BuildRequest[T any](b *RequestBuilder, body T) (Request[T], error) {
	if b.consumed {
		return Request[T]{}, errBuilderConsumed
	}
	b.consumed = true
	err := b.err
	head := RequestParts{
		Method:     b.head.Method,
		URI:        b.head.URI,
		Version:    b.head.Version,
		Headers:    b.head.Headers.Clone(),
		Extensions: b.head.Extensions.Clone(),
	}
	b.head = RequestParts{}
	b.err = nil
	if err != nil {
		return Request[T]{}, err
	}
	return RequestFromParts(head, body), nil
}
