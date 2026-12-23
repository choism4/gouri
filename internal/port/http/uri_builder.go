// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/uri/builder.rs.

package http

// URIBuilder constructs a URI from its parts (http::uri::Builder).
type URIBuilder struct {
	parts URIParts
	err   error
}

// NewURIBuilder creates a new empty URIBuilder.
func NewURIBuilder() *URIBuilder {
	return &URIBuilder{}
}

// NewURIBuilderFromURI creates a URIBuilder initialized from uri's parts.
func NewURIBuilderFromURI(uri URI) *URIBuilder {
	return &URIBuilder{parts: uri.IntoParts()}
}

func (b *URIBuilder) recordError(err error) {
	if b.err == nil && err != nil {
		b.err = wrapError(err)
	}
}

// Scheme parses and sets the scheme component.
func (b *URIBuilder) Scheme(s string) *URIBuilder {
	if b.err != nil {
		return b
	}
	scheme, err := ParseScheme(s)
	if err != nil {
		b.recordError(err)
		return b
	}
	b.parts.Scheme = &scheme
	return b
}

// SchemeValue sets an already-parsed Scheme.
func (b *URIBuilder) SchemeValue(scheme Scheme) *URIBuilder {
	if b.err != nil {
		return b
	}
	sc := scheme
	b.parts.Scheme = &sc
	return b
}

// Authority parses and sets the authority component.
func (b *URIBuilder) Authority(s string) *URIBuilder {
	if b.err != nil {
		return b
	}
	auth, err := ParseAuthority(s)
	if err != nil {
		b.recordError(err)
		return b
	}
	b.parts.Authority = &auth
	return b
}

// AuthorityValue sets an already-parsed Authority.
func (b *URIBuilder) AuthorityValue(auth Authority) *URIBuilder {
	if b.err != nil {
		return b
	}
	a := auth
	b.parts.Authority = &a
	return b
}

// PathAndQuery parses and sets the path-and-query component.
// Matches src/uri/builder.rs:95-110: an empty string produces an empty
// PathAndQuery (coerced to "/" when formatted).
func (b *URIBuilder) PathAndQuery(s string) *URIBuilder {
	if b.err != nil {
		return b
	}
	pq, err := ParsePathAndQuery(s)
	if err != nil {
		wrapped := wrapError(err).(*Error)
		if wrapped.isEmptyURI() {
			pq = emptyPathAndQuery()
		} else {
			b.recordError(wrapped)
			return b
		}
	}
	b.parts.PathAndQuery = &pq
	return b
}

// PathAndQueryValue sets an already-parsed PathAndQuery.
func (b *URIBuilder) PathAndQueryValue(pq PathAndQuery) *URIBuilder {
	if b.err != nil {
		return b
	}
	p := pq
	b.parts.PathAndQuery = &p
	return b
}

// Build validates and constructs the URI (first error wins).
func (b *URIBuilder) Build() (URI, error) {
	if b.err != nil {
		return URI{}, b.err
	}
	u, err := URIFromParts(b.parts)
	if err != nil {
		return URI{}, wrapError(err)
	}
	return u, nil
}
