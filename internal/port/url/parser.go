// Copyright 2013-2016 The rust-url developers.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.
//
// Translated from url 2.5.9, src/parser.rs.

package url

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParseError values matching url 2.5.9 ParseError Display strings.
var (
	ErrEmptyHost                         = errors.New("empty host")
	ErrIdnaError                         = errors.New("invalid international domain name")
	ErrInvalidPort                       = errors.New("invalid port number")
	ErrInvalidIPv4Address                = errors.New("invalid IPv4 address")
	ErrInvalidIPv6Address                = errors.New("invalid IPv6 address")
	ErrInvalidDomainCharacter            = errors.New("invalid domain character")
	ErrRelativeURLWithoutBase            = errors.New("relative URL without a base")
	ErrRelativeURLWithCannotBeABaseBase  = errors.New("relative URL with a cannot-be-a-base base")
	ErrSetHostOnCannotBeABaseURL         = errors.New("a cannot-be-a-base URL doesn’t have a host to set")
	ErrOverflow                          = errors.New("URLs more than 4 GB are not supported")
	ErrInvalidUTF8                       = errors.New("invalid UTF-8")
)

type schemeType uint8

const (
	schemeFile schemeType = iota
	schemeSpecialNotFile
	schemeNotSpecial
)

func (s schemeType) isSpecial() bool { return s != schemeNotSpecial }
func (s schemeType) isFile() bool    { return s == schemeFile }

func schemeTypeFrom(s string) schemeType {
	switch s {
	case "http", "https", "ws", "wss", "ftp":
		return schemeSpecialNotFile
	case "file":
		return schemeFile
	default:
		return schemeNotSpecial
	}
}

// DefaultPort returns the default port for special schemes (excluding file).
func DefaultPort(scheme string) (uint16, bool) {
	switch scheme {
	case "http", "ws":
		return 80, true
	case "https", "wss":
		return 443, true
	case "ftp":
		return 21, true
	default:
		return 0, false
	}
}

type parseContext uint8

const (
	ctxURLParser parseContext = iota
	ctxSetter
	ctxPathSegmentSetter
)

type input struct {
	s string
}

func newInputNoTrim(s string) input {
	return input{s: s}
}

func newInputTrimC0ControlAndSpace(s string) input {
	start := 0
	for start < len(s) && s[start] <= ' ' {
		start++
	}
	end := len(s)
	for end > start && s[end-1] <= ' ' {
		end--
	}
	return input{s: s[start:end]}
}

func isASCIITabOrNewline(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r'
}

func isASCIIAlpha(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isASCIIAlphaByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func (in *input) next() (rune, bool) {
	for len(in.s) > 0 {
		r, sz := utf8.DecodeRuneInString(in.s)
		in.s = in.s[sz:]
		if !isASCIITabOrNewline(r) {
			return r, true
		}
	}
	return 0, false
}

func (in *input) nextUTF8() (rune, string, bool) {
	for len(in.s) > 0 {
		r, sz := utf8.DecodeRuneInString(in.s)
		chunk := in.s[:sz]
		in.s = in.s[sz:]
		if !isASCIITabOrNewline(r) {
			return r, chunk, true
		}
	}
	return 0, "", false
}

func (in input) isEmpty() bool {
	_, ok := in.next()
	return !ok
}

func (in input) splitFirst() (rune, bool, input) {
	r, ok := in.next()
	return r, ok, in
}

func (in input) startsWithByte(b byte) bool {
	r, ok := in.next()
	return ok && r == rune(b)
}

func (in input) startsWithAlpha() bool {
	r, ok := in.next()
	return ok && isASCIIAlpha(r)
}

func (in input) splitPrefixByte(b byte) (input, bool) {
	rem := in
	r, ok := rem.next()
	if ok && r == rune(b) {
		return rem, true
	}
	return input{}, false
}

func (in input) splitPrefixStr(prefix string) (input, bool) {
	rem := in
	for _, want := range prefix {
		got, ok := rem.next()
		if !ok || got != want {
			return input{}, false
		}
	}
	return rem, true
}

func (in input) countSlashes() (int, input) {
	count := 0
	rem := in
	for {
		tmp := rem
		r, ok := tmp.next()
		if ok && (r == '/' || r == '\\') {
			rem = tmp
			count++
		} else {
			return count, rem
		}
	}
}

type parser struct {
	serialization strings.Builder
	baseURL       *URL
	context       parseContext
}

func toU32(n int) (uint32, error) {
	if n < 0 || uint64(n) > math.MaxUint32 {
		return 0, ErrOverflow
	}
	return uint32(n), nil
}

func (p *parser) parseURL(raw string) (*URL, error) {
	if !utf8.ValidString(raw) {
		return nil, ErrInvalidUTF8
	}
	in := newInputTrimC0ControlAndSpace(raw)
	if rem, ok := p.parseScheme(in); ok {
		return p.parseWithScheme(rem)
	}
	if p.baseURL != nil {
		if in.startsWithByte('#') {
			return p.fragmentOnly(p.baseURL, in)
		}
		if p.baseURL.CannotBeABase() {
			return nil, ErrRelativeURLWithCannotBeABaseBase
		}
		st := schemeTypeFrom(p.baseURL.Scheme())
		if st.isFile() {
			return p.parseFile(in, st, p.baseURL)
		}
		return p.parseRelative(in, st, p.baseURL)
	}
	return nil, ErrRelativeURLWithoutBase
}

func (p *parser) parseScheme(in input) (input, bool) {
	if !in.startsWithAlpha() {
		return input{}, false
	}
	for {
		c, ok := in.next()
		if !ok {
			break
		}
		switch {
		case (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.':
			p.serialization.WriteByte(byte(c))
		case c >= 'A' && c <= 'Z':
			p.serialization.WriteByte(byte(c + 0x20))
		case c == ':':
			return in, true
		default:
			p.serialization.Reset()
			return input{}, false
		}
	}
	if p.context == ctxSetter {
		return in, true
	}
	p.serialization.Reset()
	return input{}, false
}

func (p *parser) parseWithScheme(in input) (*URL, error) {
	schemeEnd, err := toU32(p.serialization.Len())
	if err != nil {
		return nil, err
	}
	scheme := p.serialization.String()
	st := schemeTypeFrom(scheme)
	p.serialization.WriteByte(':')
	switch st {
	case schemeFile:
		var baseFile *URL
		if p.baseURL != nil && p.baseURL.Scheme() == "file" {
			baseFile = p.baseURL
		}
		p.serialization.Reset()
		return p.parseFile(in, st, baseFile)
	case schemeSpecialNotFile:
		slashesCount, rem := in.countSlashes()
		if p.baseURL != nil && slashesCount < 2 && p.baseURL.Scheme() == scheme {
			p.serialization.Reset()
			return p.parseRelative(in, st, p.baseURL)
		}
		return p.afterDoubleSlash(rem, st, schemeEnd)
	default:
		return p.parseNonSpecial(in, st, schemeEnd)
	}
}

func (p *parser) parseNonSpecial(in input, st schemeType, schemeEnd uint32) (*URL, error) {
	if rem, ok := in.splitPrefixStr("//"); ok {
		return p.afterDoubleSlash(rem, st, schemeEnd)
	}
	pathStart, err := toU32(p.serialization.Len())
	if err != nil {
		return nil, err
	}
	var rem input
	if after, ok := in.splitPrefixByte('/'); ok {
		p.serialization.WriteByte('/')
		hasHost := false
		rem = p.parsePath(st, &hasHost, int(pathStart), after)
	} else {
		rem = p.parseCannotBeABasePath(in)
	}
	return p.withQueryAndFragment(st, schemeEnd, pathStart, pathStart, pathStart, Host{Kind: HostNone}, 0, false, pathStart, rem)
}

func (p *parser) parseFile(in input, st schemeType, baseFile *URL) (*URL, error) {
	firstChar, hasFirst, afterFirst := in.splitFirst()
	if hasFirst && (firstChar == '/' || firstChar == '\\') {
		nextChar, hasNext, afterNext := afterFirst.splitFirst()
		if hasNext && (nextChar == '/' || nextChar == '\\') {
			p.serialization.WriteString("file://")
			schemeEnd := uint32(4)
			hostStart := uint32(7)
			hasPathStart, host, rem, err := p.parseFileHost(afterNext)
			if err != nil {
				return nil, err
			}
			hostEnd, err := toU32(p.serialization.Len())
			if err != nil {
				return nil, err
			}
			hasHost := host.Kind != HostNone
			if hasPathStart {
				rem = p.parsePathStart(schemeFile, &hasHost, rem)
			} else {
				ps := p.serialization.Len()
				p.serialization.WriteByte('/')
				rem = p.parsePath(schemeFile, &hasHost, ps, rem)
			}
			qs, hasQ, fs, hasF, err := p.parseQueryAndFragment(st, schemeEnd, rem)
			if err != nil {
				return nil, err
			}
			return &URL{
				serialization: p.serialization.String(),
				schemeEnd:     schemeEnd,
				usernameEnd:   hostStart,
				hostStart:     hostStart,
				hostEnd:       hostEnd,
				host:          host,
				pathStart:     hostEnd,
				queryStart:    qs,
				hasQuery:      hasQ,
				fragmentStart: fs,
				hasFragment:   hasF,
			}, nil
		}
		p.serialization.WriteString("file://")
		schemeEnd := uint32(4)
		hostStart := 7
		hostEnd := hostStart
		host := Host{Kind: HostNone}
		if !startsWithWindowsDriveLetterSegment(afterFirst) && baseFile != nil {
			firstSeg := baseFile.firstPathSegment()
			if isNormalizedWindowsDriveLetter(firstSeg) {
				p.serialization.WriteByte('/')
				p.serialization.WriteString(firstSeg)
			} else if hs := baseFile.HostStr(); hs != "" {
				p.serialization.WriteString(hs)
				hostEnd = p.serialization.Len()
				host = baseFile.host
			}
		}
		parsePathIn := afterFirst
		if firstChar == '/' || firstChar == '\\' || firstChar == '?' || firstChar == '#' {
			parsePathIn = in
		}
		hasHost := false
		rem := p.parsePath(schemeFile, &hasHost, hostEnd, parsePathIn)
		qs, hasQ, fs, hasF, err := p.parseQueryAndFragment(st, schemeEnd, rem)
		if err != nil {
			return nil, err
		}
		return &URL{
			serialization: p.serialization.String(),
			schemeEnd:     schemeEnd,
			usernameEnd:   uint32(hostStart),
			hostStart:     uint32(hostStart),
			hostEnd:       uint32(hostEnd),
			host:          host,
			pathStart:     uint32(hostEnd),
			queryStart:    qs,
			hasQuery:      hasQ,
			fragmentStart: fs,
			hasFragment:   hasF,
		}, nil
	}

	if baseFile != nil {
		if !hasFirst {
			beforeFrag := baseFile.serialization
			if baseFile.hasFragment {
				beforeFrag = baseFile.serialization[:baseFile.fragmentStart]
			}
			p.serialization.WriteString(beforeFrag)
			u := *baseFile
			u.serialization = p.serialization.String()
			u.hasFragment = false
			u.fragmentStart = 0
			return &u, nil
		}
		if firstChar == '?' {
			beforeQ := baseFile.beforeQuery()
			p.serialization.WriteString(beforeQ)
			qs, hasQ, fs, hasF, err := p.parseQueryAndFragment(st, baseFile.schemeEnd, in)
			if err != nil {
				return nil, err
			}
			u := *baseFile
			u.serialization = p.serialization.String()
			u.queryStart = qs
			u.hasQuery = hasQ
			u.fragmentStart = fs
			u.hasFragment = hasF
			return &u, nil
		}
		if firstChar == '#' {
			return p.fragmentOnly(baseFile, in)
		}
		if !startsWithWindowsDriveLetterSegment(in) {
			p.serialization.WriteString(baseFile.beforeQuery())
			p.shortenPath(schemeFile, int(baseFile.pathStart))
			hasHost := true
			rem := p.parsePath(schemeFile, &hasHost, int(baseFile.pathStart), in)
			return p.withQueryAndFragment(schemeFile, baseFile.schemeEnd, baseFile.usernameEnd, baseFile.hostStart, baseFile.hostEnd, baseFile.host, baseFile.port, baseFile.hasPort, baseFile.pathStart, rem)
		}
	}

	p.serialization.WriteString("file:///")
	schemeEnd := uint32(4)
	pathStart := 7
	hasHost := false
	rem := p.parsePath(schemeFile, &hasHost, pathStart, in)
	qs, hasQ, fs, hasF, err := p.parseQueryAndFragment(schemeFile, schemeEnd, rem)
	if err != nil {
		return nil, err
	}
	return &URL{
		serialization: p.serialization.String(),
		schemeEnd:     schemeEnd,
		usernameEnd:   uint32(pathStart),
		hostStart:     uint32(pathStart),
		hostEnd:       uint32(pathStart),
		host:          Host{Kind: HostNone},
		pathStart:     uint32(pathStart),
		queryStart:    qs,
		hasQuery:      hasQ,
		fragmentStart: fs,
		hasFragment:   hasF,
	}, nil
}

func (p *parser) parseRelative(in input, st schemeType, baseURL *URL) (*URL, error) {
	firstChar, hasFirst, afterFirst := in.splitFirst()
	if !hasFirst {
		beforeFrag := baseURL.serialization
		if baseURL.hasFragment {
			beforeFrag = baseURL.serialization[:baseURL.fragmentStart]
		}
		p.serialization.WriteString(beforeFrag)
		u := *baseURL
		u.serialization = p.serialization.String()
		u.hasFragment = false
		u.fragmentStart = 0
		return &u, nil
	}
	switch firstChar {
	case '?':
		p.serialization.WriteString(baseURL.beforeQuery())
		qs, hasQ, fs, hasF, err := p.parseQueryAndFragment(st, baseURL.schemeEnd, in)
		if err != nil {
			return nil, err
		}
		u := *baseURL
		u.serialization = p.serialization.String()
		u.queryStart = qs
		u.hasQuery = hasQ
		u.fragmentStart = fs
		u.hasFragment = hasF
		return &u, nil
	case '#':
		return p.fragmentOnly(baseURL, in)
	case '/', '\\':
		slashesCount, rem := in.countSlashes()
		if slashesCount >= 2 {
			schemeEnd := baseURL.schemeEnd
			p.serialization.WriteString(baseURL.serialization[:schemeEnd+1])
			if afterPrefix, ok := in.splitPrefixStr("//"); ok {
				return p.afterDoubleSlash(afterPrefix, st, schemeEnd)
			}
			return p.afterDoubleSlash(rem, st, schemeEnd)
		}
		pathStart := baseURL.pathStart
		p.serialization.WriteString(baseURL.serialization[:pathStart])
		p.serialization.WriteByte('/')
		hasHost := true
		rem = p.parsePath(st, &hasHost, int(pathStart), afterFirst)
		return p.withQueryAndFragment(st, baseURL.schemeEnd, baseURL.usernameEnd, baseURL.hostStart, baseURL.hostEnd, baseURL.host, baseURL.port, baseURL.hasPort, baseURL.pathStart, rem)
	default:
		p.serialization.WriteString(baseURL.beforeQuery())
		p.popPath(st, int(baseURL.pathStart))
		if p.serialization.Len() == int(baseURL.pathStart) && (schemeTypeFrom(baseURL.Scheme()).isSpecial() || !in.isEmpty()) {
			p.serialization.WriteByte('/')
		}
		parseIn := in
		if c, ok, rest := in.splitFirst(); ok && c == '/' {
			parseIn = rest
		}
		hasHost := true
		rem := p.parsePath(st, &hasHost, int(baseURL.pathStart), parseIn)
		return p.withQueryAndFragment(st, baseURL.schemeEnd, baseURL.usernameEnd, baseURL.hostStart, baseURL.hostEnd, baseURL.host, baseURL.port, baseURL.hasPort, baseURL.pathStart, rem)
	}
}

func (p *parser) afterDoubleSlash(in input, st schemeType, schemeEnd uint32) (*URL, error) {
	p.serialization.WriteString("//")
	beforeAuth := p.serialization.Len()
	usernameEnd, rem, err := p.parseUserinfo(in, st)
	if err != nil {
		return nil, err
	}
	hasAuth := beforeAuth != p.serialization.Len()
	hostStart, err := toU32(p.serialization.Len())
	if err != nil {
		return nil, err
	}
	hostEnd, host, port, hasPort, rem, err := p.parseHostAndPort(rem, schemeEnd, st)
	if err != nil {
		return nil, err
	}
	if host.Kind == HostNone && hasAuth {
		return nil, ErrEmptyHost
	}
	pathStart, err := toU32(p.serialization.Len())
	if err != nil {
		return nil, err
	}
	hasHost := true
	rem = p.parsePathStart(st, &hasHost, rem)
	return p.withQueryAndFragment(st, schemeEnd, usernameEnd, hostStart, hostEnd, host, port, hasPort, pathStart, rem)
}

func (p *parser) parseUserinfo(in input, st schemeType) (uint32, input, error) {
	hasLastAt := false
	lastAtCount := 0
	var lastAtRem input
	scan := in
	charCount := 0
	for {
		c, ok := scan.next()
		if !ok {
			break
		}
		if c == '@' {
			hasLastAt = true
			lastAtCount = charCount
			lastAtRem = scan
		} else if c == '/' || c == '?' || c == '#' || (c == '\\' && st.isSpecial()) {
			break
		}
		charCount++
	}
	if !hasLastAt {
		uend, err := toU32(p.serialization.Len())
		return uend, in, err
	}
	if lastAtCount == 0 {
		if c, ok, _ := lastAtRem.splitFirst(); ok && (c == '/' || c == '?' || c == '#' || (st.isSpecial() && c == '\\')) {
			return 0, input{}, ErrEmptyHost
		}
		uend, err := toU32(p.serialization.Len())
		return uend, lastAtRem, err
	}

	userinfoCharCount := lastAtCount
	hasUsernameEnd := false
	var usernameEnd uint32
	hasPassword := false
	hasUsername := false
	for userinfoCharCount > 0 {
		c, utf8C, ok := in.nextUTF8()
		if !ok {
			break
		}
		userinfoCharCount--
		if c == ':' && !hasUsernameEnd {
			uend, err := toU32(p.serialization.Len())
			if err != nil {
				return 0, input{}, err
			}
			usernameEnd = uend
			hasUsernameEnd = true
			if userinfoCharCount > 0 {
				p.serialization.WriteByte(':')
				hasPassword = true
			}
		} else {
			if !hasPassword {
				hasUsername = true
			}
			p.serialization.WriteString(UTF8PercentEncode(utf8C, UserinfoSet))
		}
	}
	if !hasUsernameEnd {
		uend, err := toU32(p.serialization.Len())
		if err != nil {
			return 0, input{}, err
		}
		usernameEnd = uend
	}
	if hasUsername || hasPassword {
		p.serialization.WriteByte('@')
	}
	return usernameEnd, lastAtRem, nil
}

func (p *parser) parseHostAndPort(in input, schemeEnd uint32, st schemeType) (uint32, Host, uint16, bool, input, error) {
	host, rem, err := parseHostFromInput(in, st)
	if err != nil {
		return 0, Host{}, 0, false, input{}, err
	}
	p.serialization.WriteString(host.String())
	hostEnd, err := toU32(p.serialization.Len())
	if err != nil {
		return 0, Host{}, 0, false, input{}, err
	}
	if host.isEmptyDomain() {
		if rem.startsWithByte(':') || st.isSpecial() {
			return 0, Host{}, 0, false, input{}, ErrEmptyHost
		}
	}
	var port uint16
	var hasPort bool
	if afterColon, ok := rem.splitPrefixByte(':'); ok {
		schemeStr := p.serialization.String()[:schemeEnd]
		port, hasPort, rem, err = parsePortFromInput(afterColon, func() (uint16, bool) { return DefaultPort(schemeStr) }, p.context)
		if err != nil {
			return 0, Host{}, 0, false, input{}, err
		}
		if hasPort {
			p.serialization.WriteByte(':')
			p.serialization.WriteString(strconv.Itoa(int(port)))
		}
	}
	hostInternal := host
	if host.isEmptyDomain() {
		hostInternal = Host{Kind: HostNone}
	}
	return hostEnd, hostInternal, port, hasPort, rem, nil
}

func parseHostFromInput(in input, st schemeType) (Host, input, error) {
	if st.isFile() {
		return getFileHost(in)
	}
	inputStr := in.s
	insideBrackets := false
	hasIgnored := false
	nonIgnoredChars := 0
	byteCount := 0
	for i := 0; i < len(inputStr); {
		r, sz := utf8.DecodeRuneInString(inputStr[i:])
		stop := false
		switch r {
		case ':':
			if !insideBrackets {
				stop = true
			} else {
				nonIgnoredChars++
			}
		case '\\':
			if st.isSpecial() {
				stop = true
			} else {
				nonIgnoredChars++
			}
		case '/', '?', '#':
			stop = true
		case '\t', '\n', '\r':
			hasIgnored = true
		case '[':
			insideBrackets = true
			nonIgnoredChars++
		case ']':
			insideBrackets = false
			nonIgnoredChars++
		default:
			nonIgnoredChars++
		}
		if stop {
			break
		}
		i += sz
		byteCount += sz
	}
	var hostStr string
	if hasIgnored {
		var b strings.Builder
		for k := 0; k < nonIgnoredChars; k++ {
			r, ok := in.next()
			if !ok {
				break
			}
			b.WriteRune(r)
		}
		hostStr = b.String()
	} else {
		for k := 0; k < nonIgnoredChars; k++ {
			in.next()
		}
		hostStr = inputStr[:byteCount]
	}
	if st == schemeSpecialNotFile && hostStr == "" {
		return Host{}, input{}, ErrEmptyHost
	}
	var host Host
	var err error
	if !st.isSpecial() {
		host, err = ParseOpaqueHost(hostStr)
	} else {
		host, err = ParseHost(hostStr)
	}
	if err != nil {
		return Host{}, input{}, err
	}
	return host, in, nil
}

func getFileHost(in input) (Host, input, error) {
	_, hostStr, rem := extractFileHost(in)
	h, err := ParseHost(hostStr)
	if err != nil {
		return Host{}, input{}, err
	}
	if h.Kind == HostDomain && h.Domain == "localhost" {
		h.Domain = ""
	}
	return h, rem, nil
}

func (p *parser) parseFileHost(in input) (bool, Host, input, error) {
	_, hostStr, rem := extractFileHost(in)
	if hostStr == "" {
		return false, Host{Kind: HostNone}, rem, nil
	}
	h, err := ParseHost(hostStr)
	if err != nil {
		return false, Host{}, input{}, err
	}
	if h.Kind == HostDomain && h.Domain == "localhost" {
		return false, Host{Kind: HostNone}, rem, nil
	}
	p.serialization.WriteString(h.String())
	if h.isEmptyDomain() {
		h = Host{Kind: HostNone}
	}
	return true, h, rem, nil
}

func extractFileHost(in input) (bool, string, input) {
	inputStr := in.s
	hasIgnored := false
	nonIgnoredChars := 0
	byteCount := 0
	for i := 0; i < len(inputStr); {
		r, sz := utf8.DecodeRuneInString(inputStr[i:])
		if r == '/' || r == '\\' || r == '?' || r == '#' {
			break
		}
		if isASCIITabOrNewline(r) {
			hasIgnored = true
		} else {
			nonIgnoredChars++
		}
		i += sz
		byteCount += sz
	}
	rem := in
	var hostStr string
	if hasIgnored {
		var b strings.Builder
		for k := 0; k < nonIgnoredChars; k++ {
			r, ok := rem.next()
			if !ok {
				break
			}
			b.WriteRune(r)
		}
		hostStr = b.String()
	} else {
		for k := 0; k < nonIgnoredChars; k++ {
			rem.next()
		}
		hostStr = inputStr[:byteCount]
	}
	if isWindowsDriveLetter(hostStr) {
		return false, "", in
	}
	return true, hostStr, rem
}

func parsePortFromInput(in input, defaultPort func() (uint16, bool), ctx parseContext) (uint16, bool, input, error) {
	var port uint32
	hasAnyDigit := false
	for {
		c, ok, rem := in.splitFirst()
		if !ok {
			break
		}
		if c >= '0' && c <= '9' {
			port = port*10 + uint32(c-'0')
			if port > math.MaxUint16 {
				return 0, false, input{}, ErrInvalidPort
			}
			hasAnyDigit = true
		} else if ctx == ctxURLParser && c != '/' && c != '?' && c != '#' {
			_, hasDef := defaultPort()
			if !(c == '\\' && hasDef) {
				return 0, false, input{}, ErrInvalidPort
			}
			break
		} else {
			break
		}
		in = rem
	}
	if !hasAnyDigit && ctx == ctxSetter && !in.isEmpty() {
		return 0, false, input{}, ErrInvalidPort
	}
	if !hasAnyDigit {
		return 0, false, in, nil
	}
	if dp, ok := defaultPort(); ok && uint16(port) == dp {
		return 0, false, in, nil
	}
	return uint16(port), true, in, nil
}

func (p *parser) parsePathStart(st schemeType, hasHost *bool, in input) input {
	pathStart := p.serialization.Len()
	c, hasC, rem := in.splitFirst()
	if st.isSpecial() {
		s := p.serialization.String()
		if !strings.HasSuffix(s, "/") {
			p.serialization.WriteByte('/')
			if hasC && (c == '/' || c == '\\') {
				return p.parsePath(st, hasHost, pathStart, rem)
			}
		}
		return p.parsePath(st, hasHost, pathStart, in)
	}
	if hasC && (c == '?' || c == '#') {
		return in
	}
	if hasC && c != '/' {
		p.serialization.WriteByte('/')
	}
	return p.parsePath(st, hasHost, pathStart, in)
}

func (p *parser) pushPendingPath(startStr string, remainingLen int, st schemeType) {
	text := startStr[:len(startStr)-remainingLen]
	if text == "" {
		return
	}
	if p.context == ctxPathSegmentSetter {
		if st.isSpecial() {
			p.serialization.WriteString(UTF8PercentEncode(text, SpecialPathSegmentSet))
		} else {
			p.serialization.WriteString(UTF8PercentEncode(text, PathSegmentSet))
		}
		return
	}
	p.serialization.WriteString(UTF8PercentEncode(text, PathSet))
}

func (p *parser) parsePath(st schemeType, hasHost *bool, pathStart int, in input) input {
	for {
		segmentStart := p.serialization.Len()
		endsWithSlash := false
		startStr := in.s
		for {
			inputBeforeC := in
			if len(in.s) == 0 {
				p.pushPendingPath(startStr, 0, st)
				break
			}
			c, sz := utf8.DecodeRuneInString(in.s)
			in.s = in.s[sz:]
			if isASCIITabOrNewline(c) {
				p.pushPendingPath(startStr, len(inputBeforeC.s), st)
				startStr = in.s
			} else if c == '/' && p.context != ctxPathSegmentSetter {
				p.pushPendingPath(startStr, len(inputBeforeC.s), st)
				p.serialization.WriteByte('/')
				endsWithSlash = true
				break
			} else if c == '\\' && p.context != ctxPathSegmentSetter && st.isSpecial() {
				p.pushPendingPath(startStr, len(inputBeforeC.s), st)
				p.serialization.WriteByte('/')
				endsWithSlash = true
				break
			} else if (c == '?' || c == '#') && p.context == ctxURLParser {
				p.pushPendingPath(startStr, len(inputBeforeC.s), st)
				in = inputBeforeC
				break
			} else if st.isFile() && p.serialization.Len() > pathStart {
				cur := p.serialization.String()
				if isNormalizedWindowsDriveLetter(cur[pathStart+1:]) {
					p.pushPendingPath(startStr, len(inputBeforeC.s), st)
					startStr = inputBeforeC.s
					p.serialization.WriteByte('/')
					segmentStart++
				}
			}
		}

		cur := p.serialization.String()
		seg := cur[segmentStart:]
		if endsWithSlash {
			seg = cur[segmentStart : len(cur)-1]
		}
		switch seg {
		case "..", "%2e%2e", "%2e%2E", "%2E%2e", "%2E%2E", "%2e.", "%2E.", ".%2e", ".%2E":
			trimmed := cur[:segmentStart]
			if strings.HasSuffix(trimmed, "/") && lastSlashCanBeRemoved(trimmed, pathStart) {
				trimmed = trimmed[:len(trimmed)-1]
			}
			p.serialization.Reset()
			p.serialization.WriteString(trimmed)
			p.shortenPath(st, pathStart)
			if endsWithSlash && !strings.HasSuffix(p.serialization.String(), "/") {
				p.serialization.WriteByte('/')
			}
		case ".", "%2e", "%2E":
			trimmed := cur[:segmentStart]
			p.serialization.Reset()
			p.serialization.WriteString(trimmed)
			if !strings.HasSuffix(trimmed, "/") {
				p.serialization.WriteByte('/')
			}
		default:
			if st.isFile() && segmentStart == pathStart+1 && isWindowsDriveLetter(seg) {
				p.serialization.Reset()
				p.serialization.WriteString(cur[:segmentStart])
				p.serialization.WriteByte(seg[0])
				p.serialization.WriteByte(':')
				if endsWithSlash {
					p.serialization.WriteByte('/')
				}
				if *hasHost {
					*hasHost = false
				}
			}
		}
		if !endsWithSlash {
			break
		}
	}
	if st.isFile() {
		cur := p.serialization.String()
		prefix := cur[:pathStart]
		path := strings.TrimLeft(cur[pathStart:], "/")
		p.serialization.Reset()
		p.serialization.WriteString(prefix)
		p.serialization.WriteByte('/')
		p.serialization.WriteString(path)
	}
	return in
}

func lastSlashCanBeRemoved(s string, pathStart int) bool {
	lastSlash := len(s) - 1
	if lastSlash <= pathStart {
		return false
	}
	slash := strings.LastIndexByte(s[pathStart:lastSlash], '/')
	if slash < 0 {
		return false
	}
	return !pathStartsWithWindowsDriveLetter(s[pathStart+slash:])
}

func (p *parser) shortenPath(st schemeType, pathStart int) {
	if p.serialization.Len() == pathStart {
		return
	}
	cur := p.serialization.String()
	if st.isFile() && isNormalizedWindowsDriveLetter(cur[pathStart:]) {
		return
	}
	p.popPath(st, pathStart)
}

func (p *parser) popPath(st schemeType, pathStart int) {
	cur := p.serialization.String()
	if len(cur) > pathStart {
		slashPos := strings.LastIndexByte(cur[pathStart:], '/')
		if slashPos < 0 {
			return
		}
		segmentStart := pathStart + slashPos + 1
		if !(st.isFile() && isNormalizedWindowsDriveLetter(cur[segmentStart:])) {
			p.serialization.Reset()
			p.serialization.WriteString(cur[:segmentStart])
		}
	}
}

func (p *parser) parseCannotBeABasePath(in input) input {
	for {
		before := in
		c, utf8C, ok := in.nextUTF8()
		if !ok {
			return in
		}
		if (c == '?' || c == '#') && p.context == ctxURLParser {
			return before
		}
		p.serialization.WriteString(UTF8PercentEncode(utf8C, Controls))
	}
}

func (p *parser) withQueryAndFragment(st schemeType, schemeEnd, usernameEnd, hostStart, hostEnd uint32, host Host, port uint16, hasPort bool, pathStart uint32, rem input) (*URL, error) {
	cur := p.serialization.String()
	se := int(schemeEnd)
	ps := int(pathStart)
	if ps == se+1 {
		if strings.HasPrefix(cur[ps:], "//") {
			p.serialization.Reset()
			p.serialization.WriteString(cur[:ps])
			p.serialization.WriteString("/.")
			p.serialization.WriteString(cur[ps:])
			pathStart += 2
		}
	} else if ps == se+3 && cur[se:ps] == ":/." {
		if ps+1 >= len(cur) || cur[ps+1] != '/' {
			p.serialization.Reset()
			p.serialization.WriteString(cur[:se])
			p.serialization.WriteByte(':')
			p.serialization.WriteString(cur[ps:])
			pathStart -= 2
		}
	}
	qs, hasQ, fs, hasF, err := p.parseQueryAndFragment(st, schemeEnd, rem)
	if err != nil {
		return nil, err
	}
	return &URL{
		serialization: p.serialization.String(),
		schemeEnd:     schemeEnd,
		usernameEnd:   usernameEnd,
		hostStart:     hostStart,
		hostEnd:       hostEnd,
		host:          host,
		port:          port,
		hasPort:       hasPort,
		pathStart:     pathStart,
		queryStart:    qs,
		hasQuery:      hasQ,
		fragmentStart: fs,
		hasFragment:   hasF,
	}, nil
}

func (p *parser) parseQueryAndFragment(st schemeType, schemeEnd uint32, in input) (uint32, bool, uint32, bool, error) {
	var qs uint32
	var hasQ bool
	c, hasC := in.next()
	if !hasC {
		return 0, false, 0, false, nil
	}
	if c == '?' {
		var err error
		qs, err = toU32(p.serialization.Len())
		if err != nil {
			return 0, false, 0, false, err
		}
		hasQ = true
		p.serialization.WriteByte('?')
		rem, hasFrag := p.parseQuery(st, schemeEnd, in)
		if !hasFrag {
			return qs, hasQ, 0, false, nil
		}
		in = rem
	} else if c != '#' {
		return 0, false, 0, false, nil
	}
	fs, err := toU32(p.serialization.Len())
	if err != nil {
		return 0, false, 0, false, err
	}
	p.serialization.WriteByte('#')
	p.parseFragment(in)
	return qs, hasQ, fs, true, nil
}

func (p *parser) parseQuery(st schemeType, schemeEnd uint32, in input) (input, bool) {
	_ = schemeEnd
	set := QuerySet
	if st.isSpecial() {
		set = SpecialQuerySet
	}
	isURLParser := p.context == ctxURLParser
	for len(in.s) > 0 {
		start := in.s
		isFinished := false
		for len(in.s) > 0 {
			c, sz := utf8.DecodeRuneInString(in.s)
			in.s = in.s[sz:]
			if isASCIITabOrNewline(c) {
				part := start[:len(start)-len(in.s)-sz]
				p.serialization.WriteString(PercentEncodeBytes([]byte(part), set))
				goto nextChunk
			}
			if c == '#' && isURLParser {
				part := start[:len(start)-len(in.s)-sz]
				p.serialization.WriteString(PercentEncodeBytes([]byte(part), set))
				isFinished = true
				goto nextChunk
			}
		}
		p.serialization.WriteString(PercentEncodeBytes([]byte(start), set))
	nextChunk:
		if isFinished {
			return in, true
		}
	}
	return in, false
}

func (p *parser) fragmentOnly(baseURL *URL, in input) (*URL, error) {
	beforeFrag := baseURL.serialization
	if baseURL.hasFragment {
		beforeFrag = baseURL.serialization[:baseURL.fragmentStart]
	}
	p.serialization.WriteString(beforeFrag)
	p.serialization.WriteByte('#')
	in.next() // skip '#'
	p.parseFragment(in)
	fs, err := toU32(len(beforeFrag))
	if err != nil {
		return nil, err
	}
	u := *baseURL
	u.serialization = p.serialization.String()
	u.fragmentStart = fs
	u.hasFragment = true
	return &u, nil
}

func (p *parser) parseFragment(in input) {
	for len(in.s) > 0 {
		start := in.s
		for len(in.s) > 0 {
			c, sz := utf8.DecodeRuneInString(in.s)
			in.s = in.s[sz:]
			if isASCIITabOrNewline(c) {
				part := start[:len(start)-len(in.s)-sz]
				p.serialization.WriteString(UTF8PercentEncode(part, FragmentSet))
				goto nextChunk
			}
		}
		p.serialization.WriteString(UTF8PercentEncode(start, FragmentSet))
	nextChunk:
	}
}

func isNormalizedWindowsDriveLetter(seg string) bool {
	return isWindowsDriveLetter(seg) && seg[1] == ':'
}

func isWindowsDriveLetter(seg string) bool {
	return len(seg) == 2 && startsWithWindowsDriveLetter(seg)
}

func pathStartsWithWindowsDriveLetter(s string) bool {
	if len(s) == 0 {
		return false
	}
	c := s[0]
	return (c == '/' || c == '\\' || c == '?' || c == '#') && startsWithWindowsDriveLetter(s[1:])
}

func startsWithWindowsDriveLetter(s string) bool {
	return len(s) >= 2 &&
		isASCIIAlphaByte(s[0]) &&
		(s[1] == ':' || s[1] == '|') &&
		(len(s) == 2 || s[2] == '/' || s[2] == '\\' || s[2] == '?' || s[2] == '#')
}

func startsWithWindowsDriveLetterSegment(in input) bool {
	a, ok1, r1 := in.splitFirst()
	b, ok2, r2 := r1.splitFirst()
	c, ok3, _ := r2.splitFirst()
	if ok1 && ok2 && isASCIIAlpha(a) && (b == ':' || b == '|') {
		if !ok3 {
			return true
		}
		return c == '/' || c == '\\' || c == '?' || c == '#'
	}
	return false
}
