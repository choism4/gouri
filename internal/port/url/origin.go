// Copyright 2013-2016 The rust-url developers.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.
//
// Translated from url 2.5.9, src/origin.rs.

package url

import (
	"strconv"
	"strings"
	"sync/atomic"
)

var opaqueOriginCounter atomic.Uint64

// Origin represents the origin of a URL per https://url.spec.whatwg.org/#origin.
type Origin struct {
	isTuple bool
	opaque  uint64
	scheme  string
	host    Host
	port    uint16
}

// NewOpaqueOrigin returns a globally unique opaque origin.
func NewOpaqueOrigin() Origin {
	return Origin{opaque: opaqueOriginCounter.Add(1)}
}

// IsTuple reports whether o is a (scheme, host, port) tuple origin.
func (o Origin) IsTuple() bool {
	return o.isTuple
}

// ASCIISerialization implements https://html.spec.whatwg.org/multipage/#ascii-serialisation-of-an-origin.
func (o Origin) ASCIISerialization() string {
	if !o.isTuple {
		return "null"
	}
	var b strings.Builder
	b.WriteString(o.scheme)
	b.WriteString("://")
	b.WriteString(o.host.String())
	if dp, ok := DefaultPort(o.scheme); !ok || dp != o.port {
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(int(o.port)))
	}
	return b.String()
}

// UnicodeSerialization implements https://html.spec.whatwg.org/multipage/#unicode-serialisation-of-an-origin.
func (o Origin) UnicodeSerialization() string {
	if !o.isTuple {
		return "null"
	}
	host := o.host
	if host.Kind == HostDomain {
		u, _ := DomainToUnicode(host.Domain)
		host = Host{Kind: HostDomain, Domain: u}
	}
	var b strings.Builder
	b.WriteString(o.scheme)
	b.WriteString("://")
	b.WriteString(host.String())
	if dp, ok := DefaultPort(o.scheme); !ok || dp != o.port {
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(int(o.port)))
	}
	return b.String()
}

func urlOrigin(u *URL) Origin {
	scheme := u.Scheme()
	switch scheme {
	case "blob":
		inner, err := Parse(u.Path())
		if err == nil {
			switch inner.Scheme() {
			case "http", "https", "file":
				return urlOrigin(inner)
			}
		}
		return NewOpaqueOrigin()
	case "ftp", "http", "https", "ws", "wss":
		h, _ := u.Host()
		p, _ := u.PortOrKnownDefault()
		return Origin{
			isTuple: true,
			scheme:  scheme,
			host:    h,
			port:    p,
		}
	case "file":
		return NewOpaqueOrigin()
	default:
		return NewOpaqueOrigin()
	}
}
