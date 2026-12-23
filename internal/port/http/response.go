// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/response.rs.

package http

// ResponseParts holds the component parts of an HTTP response (http::response::Parts).
type ResponseParts struct {
	Status     StatusCode
	Version    Version
	Headers    *HeaderMap
	Extensions *Extensions
}

func newDefaultResponseParts() ResponseParts {
	return ResponseParts{
		Status:     DefaultStatusCode(),
		Version:    DefaultVersion(),
		Headers:    NewHeaderMap(),
		Extensions: NewExtensions(),
	}
}

// Response models http::Response<T>.
type Response[T any] struct {
	Status     StatusCode
	Version    Version
	Headers    *HeaderMap
	Extensions *Extensions
	Body       T
}

// NewResponse returns Response::new(body) with defaults 200 OK, HTTP/1.1, empty
// HeaderMap, and empty Extensions (src/response.rs:498-506).
func NewResponse[T any](body T) Response[T] {
	p := newDefaultResponseParts()
	return Response[T]{
		Status:     p.Status,
		Version:    p.Version,
		Headers:    p.Headers,
		Extensions: p.Extensions,
		Body:       body,
	}
}

// IntoParts decomposes r into its parts and body.
func (r Response[T]) IntoParts() (ResponseParts, T) {
	return ResponseParts{
		Status:     r.Status,
		Version:    r.Version,
		Headers:    r.Headers,
		Extensions: r.Extensions,
	}, r.Body
}

// ResponseFromParts constructs a Response from parts and body.
func ResponseFromParts[T any](parts ResponseParts, body T) Response[T] {
	return Response[T]{
		Status:     parts.Status,
		Version:    parts.Version,
		Headers:    parts.Headers,
		Extensions: parts.Extensions,
		Body:       body,
	}
}

// MapResponse replaces r's body by applying fn while preserving all parts.
func MapResponse[T any, U any](r Response[T], fn func(T) U) Response[U] {
	parts, body := r.IntoParts()
	return ResponseFromParts(parts, fn(body))
}

// ResponseBuilder constructs a Response with first-error-wins and
// consume-on-build semantics (http::response::Builder).
type ResponseBuilder struct {
	head     ResponseParts
	err      error
	consumed bool
}

// NewResponseBuilder creates a ResponseBuilder initialized to 200 OK, HTTP/1.1.
func NewResponseBuilder() *ResponseBuilder {
	return &ResponseBuilder{head: newDefaultResponseParts()}
}

func (b *ResponseBuilder) recordError(err error) {
	if b.err == nil && err != nil {
		b.err = wrapError(err)
	}
}

// Status validates and sets the numeric status code (100..=999).
func (b *ResponseBuilder) Status(code uint16) *ResponseBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	sc, err := StatusCodeFromUint16(code)
	if err != nil {
		b.recordError(err)
		return b
	}
	b.head.Status = sc
	return b
}

// StatusValue sets an already-validated StatusCode.
func (b *ResponseBuilder) StatusValue(sc StatusCode) *ResponseBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	b.head.Status = sc
	return b
}

// Version sets the HTTP version.
func (b *ResponseBuilder) Version(v Version) *ResponseBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	b.head.Version = v
	return b
}

// Header parses and appends a header key/value pair using TryAppend.
func (b *ResponseBuilder) Header(name, value string) *ResponseBuilder {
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
func (b *ResponseBuilder) HeaderValue(name HeaderName, value HeaderValue) *ResponseBuilder {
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
// (matching Response::builder().headers_mut(), src/response.rs:659).
func (b *ResponseBuilder) HeadersMut() *HeaderMap {
	if b == nil || b.err != nil || b.consumed {
		return nil
	}
	return b.head.Headers
}

// Extension inserts an extension value.
func (b *ResponseBuilder) Extension(val any) *ResponseBuilder {
	if b.err != nil || b.consumed {
		return b
	}
	if b.head.Extensions == nil {
		b.head.Extensions = NewExtensions()
	}
	b.head.Extensions.Insert(val)
	return b
}

// BuildResponse consumes b, detaches and clones its Headers and Extensions so
// neither the builder nor any earlier HeadersMut() reference can mutate the
// finished message, and returns the constructed Response[T] (or the first error).
func BuildResponse[T any](b *ResponseBuilder, body T) (Response[T], error) {
	if b.consumed {
		return Response[T]{}, errBuilderConsumed
	}
	b.consumed = true
	err := b.err
	head := ResponseParts{
		Status:     b.head.Status,
		Version:    b.head.Version,
		Headers:    b.head.Headers.Clone(),
		Extensions: b.head.Extensions.Clone(),
	}
	b.head = ResponseParts{}
	b.err = nil
	if err != nil {
		return Response[T]{}, err
	}
	return ResponseFromParts(head, body), nil
}
