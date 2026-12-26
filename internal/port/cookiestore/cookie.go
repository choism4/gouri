// Copyright 2014 Alex Crichton
// Copyright 2017-2026 Sergio Benitez
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from cookie 0.18.4, src/parse.rs and the Display of src/lib.rs.

// Package cookiestore keeps cookies as crate cookie_store 0.22.0 does, with the parser of crate cookie 0.18.4. Its file
// has the same format.
package cookiestore

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Errors of Parse.
var (
	ErrMissingPair    = errors.New("the cookie is missing a name/value pair")
	ErrEmptyName      = errors.New("the cookie's name is empty")
	ErrInvalidControl = errors.New("cookie contains an invalid control character")
)

// Raw is Cookie of crate cookie: a header Set-Cookie. What the header does not have is nil or false.
type Raw struct {
	Name, Value         string
	Path, Domain        *string // Domain as it is written
	MaxAge              *int64  // seconds
	Expires             *time.Time
	SameSite            string // Strict, Lax or None
	Secure, HTTPOnly, P bool   // P is Partitioned
}

// prefixes have a meaning for a browser.
var prefixes = []string{"__Host-", "__Secure-", "__Http-", "__Host-Http-"}

// trimName does not give the name such a prefix that a browser has not seen.
func trimName(s string) (string, error) {
	s = strings.TrimLeft(strings.TrimRightFunc(s, unicode.IsSpace), " \t")
	name := strings.TrimLeftFunc(s, unicode.IsSpace)
	if len(name) == len(s) {
		return name, nil
	}
	for _, p := range prefixes {
		if len(name) >= len(p) && lower(name[:len(p)]) == lower(p) {
			for _, b := range []byte(s[:len(s)-len(name)]) {
				if (b < ' ' || b == 0x7f) && b != '\t' {
					return "", ErrInvalidControl
				}
			}
			return s, nil
		}
	}
	return name, nil
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c | 0x20
		}
	}
	return string(b)
}

// Parse is Cookie::parse.
func Parse(s string) (Raw, error) {
	var c Raw
	pair, attributes, _ := strings.Cut(s, ";")
	name, value, ok := strings.Cut(pair, "=")
	if !ok {
		return c, ErrMissingPair
	}
	name, err := trimName(name)
	if err != nil {
		return c, err
	}
	if name == "" {
		return c, ErrEmptyName
	}
	c.Name, c.Value = name, strings.TrimSpace(value)
	for attribute := range strings.SplitSeq(attributes, ";") {
		key, value, has := strings.Cut(attribute, "=")
		value = strings.TrimSpace(value)
		switch key = lower(strings.TrimSpace(key)); {
		case key == "secure":
			c.Secure = true
		case key == "httponly":
			c.HTTPOnly = true
		case key == "partitioned":
			c.P = true
		case !has:
		case key == "max-age":
			digits, negative := strings.CutPrefix(value, "-")
			if digits == "" || strings.Trim(digits, "0123456789") != "" {
				continue
			}
			seconds, err := strconv.ParseInt(digits, 10, 64)
			if err != nil {
				seconds = math.MaxInt64
			}
			if negative {
				seconds = 0
			}
			c.MaxAge = &seconds
		case key == "domain" && value != "":
			c.Domain = &value
		case key == "path":
			c.Path = &value
		case key == "samesite":
			for _, name := range []string{"Strict", "Lax", "None"} {
				if lower(value) == lower(name) {
					c.SameSite = name
				}
			}
		case key == "expires":
			if t, ok := parseDate(value); ok {
				c.Expires = &t
			}
		}
	}
	return c, nil
}

// domain is Cookie::domain.
func (c Raw) domain() (string, bool) {
	if c.Domain == nil {
		return "", false
	}
	return strings.TrimPrefix(*c.Domain, "."), true
}

func (c Raw) String() string {
	s := c.Name + "=" + c.Value
	if c.HTTPOnly {
		s += "; HttpOnly"
	}
	if c.SameSite != "" {
		s += "; SameSite=" + c.SameSite
	}
	if c.P {
		s += "; Partitioned"
	}
	if c.Secure || c.P || c.SameSite == "None" {
		s += "; Secure"
	}
	if c.Path != nil {
		s += "; Path=" + *c.Path
	}
	if domain, ok := c.domain(); ok {
		s += "; Domain=" + domain
	}
	if c.MaxAge != nil {
		s += "; Max-Age=" + strconv.FormatInt(*c.MaxAge, 10)
	}
	if c.Expires != nil {
		sign, year := "", c.Expires.Year()
		if year < 0 {
			sign, year = "-", -year
		}
		s += "; Expires=" + c.Expires.Format("Mon, 02 Jan ") + sign + strconv.Itoa(year) + c.Expires.Format(" 15:04:05 GMT")
	}
	return s
}

var (
	shortDays = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	longDays  = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}
	months    = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
)

// dateReader takes a date apart. It has the rules of crate time: letters in their case, and a weekday that need not fit.
type dateReader struct {
	s  string
	ok bool
}

func (r *dateReader) text(want string) {
	rest, ok := strings.CutPrefix(r.s, want)
	r.s, r.ok = rest, r.ok && ok
}

// weekday may be missing with what is behind it.
func (r *dateReader) weekday(names []string, behind string) {
	for _, name := range names {
		if rest, ok := strings.CutPrefix(r.s, name+behind); ok {
			r.s = rest
			return
		}
	}
}

func (r *dateReader) month() time.Month {
	for i, name := range months {
		if rest, ok := strings.CutPrefix(r.s, name); ok {
			r.s = rest
			return time.Month(i + 1)
		}
	}
	r.ok = false
	return 0
}

// number has min to max digits.
func (r *dateReader) number(min, max int) int {
	n, i := 0, 0
	for i < len(r.s) && i < max && '0' <= r.s[i] && r.s[i] <= '9' {
		n = 10*n + int(r.s[i]-'0')
		i++
	}
	r.s, r.ok = r.s[i:], r.ok && i >= min
	return n
}

func (r *dateReader) year() int {
	sign := 1
	if r.s != "" && (r.s[0] == '-' || r.s[0] == '+') {
		if r.s[0] == '-' {
			sign = -1
		}
		r.s = r.s[1:]
	}
	return sign * r.number(1, 4)
}

func (r *dateReader) clock() (hour, minute, second int) {
	hour = r.number(2, 2)
	r.text(":")
	minute = r.number(2, 2)
	r.text(":")
	second = r.number(2, 2)
	r.ok = r.ok && hour < 24 && minute < 60 && second < 60
	return
}

// date makes the date if the whole text was one.
func (r *dateReader) date(year int, month time.Month, day, hour, minute, second int) (time.Time, bool) {
	if !r.ok || r.s != "" || !exists(year, month, day) {
		return time.Time{}, false
	}
	switch {
	case 0 <= year && year <= 69:
		year += 2000
	case 70 <= year && year <= 99:
		year += 1900
	}
	return time.Date(year, month, day, hour, minute, second, 0, time.UTC), exists(year, month, day)
}

func exists(year int, month time.Month, day int) bool {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Day() == day && day > 0
}

// parseDate reads the formats of parse_inner.
func parseDate(s string) (time.Time, bool) {
	for _, f := range []struct {
		days      []string
		separator string
	}{{shortDays, " "}, {longDays, "-"}, {shortDays, "-"}} {
		if f.separator == "-" && len(f.days[0]) > 3 && !twoDigitYear(s) {
			continue
		}
		r := dateReader{s, true}
		r.weekday(f.days, ", ")
		day := r.number(2, 2)
		r.text(f.separator)
		month := r.month()
		r.text(f.separator)
		year := r.year()
		r.text(" ")
		hour, minute, second := r.clock()
		r.text(" GMT")
		if t, ok := r.date(year, month, day, hour, minute, second); ok {
			return t, true
		}
	}
	r := dateReader{s, true}
	r.weekday(shortDays, " ")
	month := r.month()
	r.text(" ")
	day := 0
	if rest, ok := strings.CutPrefix(r.s, " "); ok {
		r.s = rest
		day = r.number(1, 1)
	} else {
		day = r.number(2, 2)
	}
	r.text(" ")
	hour, minute, second := r.clock()
	r.text(" ")
	return r.date(r.year(), month, day, hour, minute, second)
}

// twoDigitYear is the check in parse_fmt2.
func twoDigitYear(s string) bool {
	at := len(s) - len("-YY 00:00:00 GMT")
	return at > 0 && s[at] == '-' && s[at-1] != '-' && strings.Trim(s[at+1:at+3], "0123456789") == "" && s[at+3] == ' '
}
