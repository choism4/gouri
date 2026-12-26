// Copyright (c) 2015-2025 Sean McArthur
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from httparse 1.10.1, src/lib.rs.

// Package httparse translates the parser of responses of httparse 1.10.1 with its default settings.
package httparse

// Error is a mistake in what was parsed.
type Error string

func (e Error) Error() string { return string(e) }

// The errors of a response.
const (
	ErrHeaderName     Error = "invalid header name"
	ErrHeaderValue    Error = "invalid header value"
	ErrNewLine        Error = "invalid new line"
	ErrStatus         Error = "invalid response status"
	ErrTooManyHeaders Error = "too many headers"
	ErrVersion        Error = "invalid HTTP version"

	partial Error = "partial"
)

// Header is one line. Its value is a part of the parsed bytes.
type Header struct {
	Name  string
	Value []byte
}

// Response is a response without its body.
type Response struct {
	Minor   int // of the version, which is 1.0 or 1.1
	Code    uint16
	Reason  string
	Headers []Header
}

func isToken(b byte) bool {
	switch {
	case 'A' <= b && b <= 'Z', 'a' <= b && b <= 'z', '0' <= b && b <= '9':
		return true
	}
	switch b {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}
	return false
}

func isValue(b byte) bool { return b == '\t' || b >= ' ' && b != 0x7f }

// parser goes through b. Its functions end with partial when they need more than b has.
type parser struct {
	b  []byte
	at int
}

func (p *parser) next() (byte, error) {
	if p.at == len(p.b) {
		return 0, partial
	}
	p.at++
	return p.b[p.at-1], nil
}

func (p *parser) expect(want byte, otherwise Error) error {
	b, err := p.next()
	if err == nil && b != want {
		return otherwise
	}
	return err
}

// ParseResponse returns the length of the head of the response, or 0 if b does not have all of it.
func ParseResponse(b []byte, maxHeaders int) (r Response, size int, err error) {
	p := &parser{b: b}
	if err = p.response(&r, maxHeaders); err == partial {
		return Response{}, 0, nil
	}
	return r, p.at, err
}

func (p *parser) response(r *Response, maxHeaders int) (err error) {
	if err = p.skipEmptyLines(); err != nil {
		return err
	}
	if r.Minor, err = p.version(); err != nil {
		return err
	}
	if err = p.expect(' ', ErrVersion); err != nil {
		return err
	}
	for range 3 {
		digit, err := p.next()
		if err != nil {
			return err
		}
		if digit < '0' || digit > '9' {
			return ErrStatus
		}
		r.Code = r.Code*10 + uint16(digit-'0')
	}
	// A response without a reason is one from HTTP/2.
	b, err := p.next()
	if err != nil {
		return err
	}
	switch b {
	case ' ':
		if r.Reason, err = p.reason(); err != nil {
			return err
		}
	case '\r':
		if err = p.expect('\n', ErrStatus); err != nil {
			return err
		}
	case '\n':
	default:
		return ErrStatus
	}
	for {
		h, end, err := p.header()
		if err != nil || end {
			return err
		}
		if len(r.Headers) == maxHeaders {
			return ErrTooManyHeaders
		}
		r.Headers = append(r.Headers, h)
	}
}

func (p *parser) skipEmptyLines() error {
	for {
		b, err := p.next()
		if err != nil {
			return err
		}
		switch b {
		case '\r':
			if err := p.expect('\n', ErrNewLine); err != nil {
				return err
			}
		case '\n':
		default:
			p.at--
			return nil
		}
	}
}

func (p *parser) version() (int, error) {
	const start = "HTTP/1."
	if len(p.b)-p.at > len(start) {
		p.at += len(start) + 1
		switch string(p.b[p.at-len(start)-1 : p.at]) {
		case start + "0":
			return 0, nil
		case start + "1":
			return 1, nil
		}
		return 0, ErrVersion
	}
	for i := range start {
		if err := p.expect(start[i], ErrVersion); err != nil {
			return 0, err
		}
	}
	return 0, partial
}

// reason is empty if it has bytes that are not ASCII.
func (p *parser) reason() (string, error) {
	start, other := p.at, false
	for {
		b, err := p.next()
		if err != nil {
			return "", err
		}
		end := p.at - 1
		switch {
		case b == '\r':
			if err := p.expect('\n', ErrStatus); err != nil {
				return "", err
			}
			fallthrough
		case b == '\n':
			if other {
				return "", nil
			}
			return string(p.b[start:end]), nil
		case !isValue(b):
			return "", ErrStatus
		case b >= 0x80:
			other = true
		}
	}
}

// header reads one header, or the empty line at the end.
func (p *parser) header() (h Header, end bool, err error) {
	b, err := p.next()
	if err != nil {
		return h, false, err
	}
	switch {
	case b == '\r':
		return h, true, p.expect('\n', ErrNewLine)
	case b == '\n':
		return h, true, nil
	case !isToken(b):
		return h, false, ErrHeaderName
	}
	start := p.at - 1
	for isToken(b) {
		if b, err = p.next(); err != nil {
			return h, false, err
		}
	}
	if b != ':' {
		return h, false, ErrHeaderName
	}
	h.Name = string(p.b[start : p.at-1])
	for {
		if b, err = p.next(); err != nil {
			return h, false, err
		}
		if b != ' ' && b != '\t' {
			break
		}
	}
	start = p.at - 1
	for isValue(b) {
		if b, err = p.next(); err != nil {
			return h, false, err
		}
	}
	last := p.at - 1
	if b == '\r' {
		if err := p.expect('\n', ErrHeaderValue); err != nil {
			return h, false, err
		}
	} else if b != '\n' {
		return h, false, ErrHeaderValue
	}
	for last > start && (p.b[last-1] == ' ' || p.b[last-1] == '\t') {
		last--
	}
	h.Value = p.b[start:last]
	return h, false, nil
}
