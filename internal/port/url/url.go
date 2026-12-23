// Copyright 2013-2016 The rust-url developers.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.
//
// Translated from url 2.5.9 (src/lib.rs, src/quirks.rs).

package url

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// URL is a parsed WHATWG URL mirroring url 2.5.9.
type URL struct {
	serialization string
	schemeEnd     uint32
	usernameEnd   uint32
	hostStart     uint32
	hostEnd       uint32
	host          Host
	port          uint16
	hasPort       bool
	pathStart     uint32
	queryStart    uint32
	hasQuery      bool
	fragmentStart uint32
	hasFragment   bool
}

// Parse parses an absolute URL string.
func Parse(raw string) (*URL, error) {
	var p parser
	return p.parseURL(raw)
}

// ParseWithBase parses raw relative to baseURL.
func ParseWithBase(raw string, baseURL *URL) (*URL, error) {
	p := parser{baseURL: baseURL}
	return p.parseURL(raw)
}

// Join parses input with u as the base URL.
func (u *URL) Join(input string) (*URL, error) {
	return ParseWithBase(input, u)
}

// String returns the serialized URL string.
func (u *URL) String() string { return u.serialization }

// AsStr returns the serialized URL string.
func (u *URL) AsStr() string { return u.serialization }

// Scheme returns the lowercased URL scheme without ':'.
func (u *URL) Scheme() string {
	return u.serialization[:u.schemeEnd]
}

// CannotBeABase reports whether this URL has an opaque path (cannot be a base URL).
func (u *URL) CannotBeABase() bool {
	return !strings.HasPrefix(u.serialization[u.schemeEnd+1:], "/")
}

// Origin returns the URL's origin per https://url.spec.whatwg.org/#origin.
func (u *URL) Origin() Origin {
	return urlOrigin(u)
}

// HasAuthority reports whether the URL has "//" authority syntax.
func (u *URL) HasAuthority() bool {
	return strings.HasPrefix(u.serialization[u.schemeEnd:], "://")
}

// Username returns the percent-encoded username.
func (u *URL) Username() string {
	afterAuth := u.schemeEnd + 3
	if u.HasAuthority() && u.usernameEnd > afterAuth {
		return u.serialization[afterAuth:u.usernameEnd]
	}
	return ""
}

// Password returns the percent-encoded password and whether one is present.
func (u *URL) Password() (string, bool) {
	if u.HasAuthority() && u.usernameEnd != u.hostStart && u.serialization[u.usernameEnd] == ':' {
		return u.serialization[u.usernameEnd+1 : u.hostStart-1], true
	}
	return "", false
}

// HasHost reports whether the URL has a host.
func (u *URL) HasHost() bool {
	return u.host.Kind != HostNone
}

// Host returns the parsed Host if present.
func (u *URL) Host() (Host, bool) {
	if u.host.Kind == HostNone {
		return Host{}, false
	}
	return u.host, true
}

// HostStr returns the serialized host string, or "" if none.
func (u *URL) HostStr() string {
	if u.host.Kind == HostNone {
		return ""
	}
	return u.serialization[u.hostStart:u.hostEnd]
}

// Port returns the explicit port if present.
func (u *URL) Port() (uint16, bool) {
	return u.port, u.hasPort
}

// PortOrKnownDefault returns the explicit port or the scheme's default port.
func (u *URL) PortOrKnownDefault() (uint16, bool) {
	if u.hasPort {
		return u.port, true
	}
	return DefaultPort(u.Scheme())
}

// Path returns the serialized path.
func (u *URL) Path() string {
	end := len(u.serialization)
	if u.hasQuery {
		end = int(u.queryStart)
	} else if u.hasFragment {
		end = int(u.fragmentStart)
	}
	return u.serialization[u.pathStart:end]
}

// Query returns the serialized query string without '?' and whether it is present.
func (u *URL) Query() (string, bool) {
	if !u.hasQuery {
		return "", false
	}
	end := len(u.serialization)
	if u.hasFragment {
		end = int(u.fragmentStart)
	}
	return u.serialization[u.queryStart+1 : end], true
}

// Fragment returns the serialized fragment without '#' and whether it is present.
func (u *URL) Fragment() (string, bool) {
	if !u.hasFragment {
		return "", false
	}
	return u.serialization[u.fragmentStart+1:], true
}

// QuirksPort returns the port string without ':' (matching url::quirks::port).
func (u *URL) QuirksPort() string {
	if !u.hasPort {
		return ""
	}
	return u.serialization[u.hostEnd+1 : u.pathStart]
}

// QuirksPathname returns the pathname (matching url::quirks::pathname).
func (u *URL) QuirksPathname() string {
	return u.Path()
}

// QuirksProtocol returns the scheme with trailing ':' (matching url::quirks::protocol).
func (u *URL) QuirksProtocol() string {
	return u.serialization[:u.schemeEnd+1]
}

// QuirksSearch returns the query with leading '?' if non-empty (matching url::quirks::search).
func (u *URL) QuirksSearch() string {
	q, ok := u.Query()
	if !ok || q == "" {
		return ""
	}
	return "?" + q
}

// QuirksHash returns the fragment with leading '#' if non-empty (matching url::quirks::hash).
func (u *URL) QuirksHash() string {
	f, ok := u.Fragment()
	if !ok || f == "" {
		return ""
	}
	return "#" + f
}

// QuirksHost returns host[:port] (matching url::quirks::host).
func (u *URL) QuirksHost() string {
	return u.serialization[u.hostStart:u.pathStart]
}

// QuirksPassword returns password or "" (matching url::quirks::password).
func (u *URL) QuirksPassword() string {
	p, _ := u.Password()
	return p
}

// QuirksHostname returns host_str or "" (matching url::quirks::hostname).
func (u *URL) QuirksHostname() string {
	return u.HostStr()
}

func (u *URL) beforeQuery() string {
	if u.hasQuery {
		return u.serialization[:u.queryStart]
	}
	if u.hasFragment {
		return u.serialization[:u.fragmentStart]
	}
	return u.serialization
}

func (u *URL) firstPathSegment() string {
	p := u.Path()
	if strings.HasPrefix(p, "/") {
		p = p[1:]
	}
	if idx := strings.IndexByte(p, '/'); idx >= 0 {
		return p[:idx]
	}
	return p
}

func (u *URL) setHostInternal(host Host, hasNewPort bool, newPort uint16, newHasPort bool) {
	var b strings.Builder
	b.WriteString(u.serialization[:u.hostStart])
	hs := host.String()
	b.WriteString(hs)
	newHostEnd := u.hostStart + uint32(len(hs))
	oldAfterHost := u.hostEnd
	if u.hasPort {
		oldAfterHost = u.pathStart
	}
	port := u.port
	hasPort := u.hasPort
	if hasNewPort {
		port = newPort
		hasPort = newHasPort
	}
	if hasPort {
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(int(port)))
	}
	newPathStart := uint32(b.Len())
	b.WriteString(u.serialization[oldAfterHost:])
	delta := int64(newPathStart) - int64(u.pathStart)
	u.serialization = b.String()
	u.hostEnd = newHostEnd
	if host.isEmptyDomain() {
		u.host = Host{Kind: HostNone}
	} else {
		u.host = host
	}
	u.port = port
	u.hasPort = hasPort
	u.pathStart = newPathStart
	if u.hasQuery {
		u.queryStart = uint32(int64(u.queryStart) + delta)
	}
	if u.hasFragment {
		u.fragmentStart = uint32(int64(u.fragmentStart) + delta)
	}
}

// SetUsername mirrors url::Url::set_username.
func (u *URL) SetUsername(username string) error {
	if !utf8.ValidString(username) {
		return ErrInvalidUTF8
	}
	if u.host.Kind == HostNone || u.host.isEmptyDomain() || u.Scheme() == "file" {
		return ErrEmptyHost
	}
	// Delegate cleanly to re-serializing userinfo.
	encoded := UTF8PercentEncode(username, UserinfoSet)
	afterAuth := int(u.schemeEnd + 3)
	oldPass, hasPass := u.Password()
	var b strings.Builder
	b.WriteString(u.serialization[:afterAuth])
	b.WriteString(encoded)
	newUserEnd := uint32(b.Len())
	if hasPass {
		b.WriteByte(':')
		b.WriteString(oldPass)
	}
	if encoded != "" || hasPass {
		b.WriteByte('@')
	}
	newHostStart := uint32(b.Len())
	b.WriteString(u.serialization[u.hostStart:])
	delta := int64(newHostStart) - int64(u.hostStart)
	u.serialization = b.String()
	u.usernameEnd = newUserEnd
	u.hostStart = newHostStart
	u.hostEnd = uint32(int64(u.hostEnd) + delta)
	u.pathStart = uint32(int64(u.pathStart) + delta)
	if u.hasQuery {
		u.queryStart = uint32(int64(u.queryStart) + delta)
	}
	if u.hasFragment {
		u.fragmentStart = uint32(int64(u.fragmentStart) + delta)
	}
	return nil
}

// SetPassword mirrors url::Url::set_password.
func (u *URL) SetPassword(password string, present bool) error {
	if present && !utf8.ValidString(password) {
		return ErrInvalidUTF8
	}
	if u.host.Kind == HostNone || u.host.isEmptyDomain() || u.Scheme() == "file" {
		return ErrEmptyHost
	}
	oldUser := u.Username()
	afterAuth := int(u.schemeEnd + 3)
	var b strings.Builder
	b.WriteString(u.serialization[:afterAuth])
	b.WriteString(oldUser)
	newUserEnd := uint32(b.Len())
	encoded := ""
	if present && password != "" {
		encoded = UTF8PercentEncode(password, UserinfoSet)
		b.WriteByte(':')
		b.WriteString(encoded)
	}
	if oldUser != "" || encoded != "" {
		b.WriteByte('@')
	}
	newHostStart := uint32(b.Len())
	b.WriteString(u.serialization[u.hostStart:])
	delta := int64(newHostStart) - int64(u.hostStart)
	u.serialization = b.String()
	u.usernameEnd = newUserEnd
	u.hostStart = newHostStart
	u.hostEnd = uint32(int64(u.hostEnd) + delta)
	u.pathStart = uint32(int64(u.pathStart) + delta)
	if u.hasQuery {
		u.queryStart = uint32(int64(u.queryStart) + delta)
	}
	if u.hasFragment {
		u.fragmentStart = uint32(int64(u.fragmentStart) + delta)
	}
	return nil
}

// SetHost mirrors url::Url::set_host.
func (u *URL) SetHost(host string, present bool) error {
	if present && !utf8.ValidString(host) {
		return ErrInvalidUTF8
	}
	if u.CannotBeABase() {
		return ErrSetHostOnCannotBeABaseURL
	}
	if !present {
		if u.Scheme() == "file" || (!schemeTypeFrom(u.Scheme()).isSpecial() && u.Username() == "" && u.QuirksPassword() == "" && !u.hasPort) {
			u.setHostInternal(Host{Kind: HostNone}, true, 0, false)
			return nil
		}
		return ErrEmptyHost
	}
	st := schemeTypeFrom(u.Scheme())
	h, rem, err := parseHostFromInput(newInputNoTrim(host), st)
	if err != nil {
		return err
	}
	if !rem.isEmpty() {
		return ErrInvalidDomainCharacter
	}
	u.setHostInternal(h, false, 0, false)
	return nil
}

// SetPort mirrors url::Url::set_port.
func (u *URL) SetPort(port uint16, present bool) error {
	if !u.HasHost() || u.host.isEmptyDomain() || u.Scheme() == "file" {
		return ErrEmptyHost
	}
	var newPort uint16
	newHasPort := false
	if present {
		if dp, ok := DefaultPort(u.Scheme()); !ok || dp != port {
			newPort = port
			newHasPort = true
		}
	}
	u.setHostInternal(u.host, true, newPort, newHasPort)
	return nil
}

// SetPath mirrors url::Url::set_path.
func (u *URL) SetPath(path string) {
	if !utf8.ValidString(path) {
		return
	}
	cannotBeABase := u.CannotBeABase()
	st := schemeTypeFrom(u.Scheme())
	var p parser
	p.context = ctxSetter
	p.serialization.WriteString(u.serialization[:u.pathStart])
	if cannotBeABase {
		if strings.HasPrefix(path, "/") {
			p.serialization.WriteString("%2F")
			path = path[1:]
		}
		p.parseCannotBeABasePath(newInputNoTrim(path))
	} else {
		hasHost := true
		p.parsePathStart(st, &hasHost, newInputNoTrim(path))
	}
	tailStart := len(u.serialization)
	if u.hasQuery {
		tailStart = int(u.queryStart)
	} else if u.hasFragment {
		tailStart = int(u.fragmentStart)
	}
	newTailStart := p.serialization.Len()
	delta := int64(newTailStart) - int64(tailStart)
	p.serialization.WriteString(u.serialization[tailStart:])
	u.serialization = p.serialization.String()
	if u.hasQuery {
		u.queryStart = uint32(int64(u.queryStart) + delta)
	}
	if u.hasFragment {
		u.fragmentStart = uint32(int64(u.fragmentStart) + delta)
	}
}

// QuirksSetHostname mirrors url::quirks::set_hostname.
func (u *URL) QuirksSetHostname(newHostname string) error {
	if !utf8.ValidString(newHostname) {
		return ErrInvalidUTF8
	}
	if u.CannotBeABase() {
		return ErrSetHostOnCannotBeABaseURL
	}
	st := schemeTypeFrom(u.Scheme())
	if st == schemeFile && newHostname == "" {
		u.setHostInternal(Host{Kind: HostDomain, Domain: ""}, false, 0, false)
		return nil
	}
	host, rem, err := parseHostFromInput(newInputNoTrim(newHostname), st)
	if err != nil {
		return err
	}
	if rem.startsWithByte(':') {
		return ErrInvalidDomainCharacter
	}
	if host.isEmptyDomain() {
		if st == schemeSpecialNotFile || u.QuirksPort() != "" || u.Username() != "" || u.QuirksPassword() != "" {
			return ErrEmptyHost
		}
	}
	u.setHostInternal(host, false, 0, false)
	return nil
}

// QuirksSetPort mirrors url::quirks::set_port.
func (u *URL) QuirksSetPort(newPort string) error {
	if !utf8.ValidString(newPort) {
		return ErrInvalidUTF8
	}
	scheme := u.Scheme()
	if !u.HasHost() || u.host.isEmptyDomain() || scheme == "file" {
		return ErrEmptyHost
	}
	port, hasPort, _, err := parsePortFromInput(newInputNoTrim(newPort), func() (uint16, bool) { return DefaultPort(scheme) }, ctxSetter)
	if err != nil {
		return err
	}
	u.setHostInternal(u.host, true, port, hasPort)
	return nil
}

// SetQuery mirrors url::Url::set_query.
func (u *URL) SetQuery(query string, present bool) {
	if present && !utf8.ValidString(query) {
		return
	}
	var p parser
	p.context = ctxSetter
	beforeQ := u.beforeQuery()
	p.serialization.WriteString(beforeQ)
	var newQS uint32
	newHasQ := false
	if present {
		newQS = uint32(p.serialization.Len())
		newHasQ = true
		p.serialization.WriteByte('?')
		p.parseQuery(schemeTypeFrom(u.Scheme()), u.schemeEnd, newInputNoTrim(query))
	}
	var newFS uint32
	newHasF := u.hasFragment
	if u.hasFragment {
		newFS = uint32(p.serialization.Len())
		p.serialization.WriteString(u.serialization[u.fragmentStart:])
	}
	u.serialization = p.serialization.String()
	u.queryStart = newQS
	u.hasQuery = newHasQ
	u.fragmentStart = newFS
	u.hasFragment = newHasF
}

// SetFragment mirrors url::Url::set_fragment.
func (u *URL) SetFragment(fragment string, present bool) {
	if present && !utf8.ValidString(fragment) {
		return
	}
	var p parser
	p.context = ctxSetter
	beforeF := u.serialization
	if u.hasFragment {
		beforeF = u.serialization[:u.fragmentStart]
	}
	p.serialization.WriteString(beforeF)
	var newFS uint32
	newHasF := false
	if present {
		newFS = uint32(p.serialization.Len())
		newHasF = true
		p.serialization.WriteByte('#')
		p.parseFragment(newInputNoTrim(fragment))
	}
	u.serialization = p.serialization.String()
	u.fragmentStart = newFS
	u.hasFragment = newHasF
}
