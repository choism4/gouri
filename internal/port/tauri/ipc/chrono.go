// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// The default chrono 0.4 serde visitors parse from a string. Preserve
// chrono's errors and canonical form while keeping Go command fields
// source-compatible with earlier string bindings.
var (
	errChronoShort   = errors.New("premature end of input")
	errChronoLong    = errors.New("trailing input")
	errChronoInvalid = errors.New("input contains invalid characters")
	errChronoRange   = errors.New("input is out of range")
)

type chronoParser struct {
	rest string
	err  error
}

func (p *chronoParser) space() {
	p.rest = strings.TrimLeftFunc(p.rest, unicode.IsSpace)
}

func (p *chronoParser) literal(c byte) {
	if p.err != nil {
		return
	}
	if p.rest == "" {
		p.err = errChronoShort
		return
	}
	if p.rest[0] != c {
		p.err = errChronoInvalid
		return
	}
	p.rest = p.rest[1:]
}

// Unpadded fields are accepted. An unsigned year consumes at most four
// digits, whereas an explicit sign permits an extended year.
func (p *chronoParser) number(width, lo, hi int) int {
	if p.err != nil {
		return 0
	}
	if p.rest == "" {
		p.err = errChronoShort
		return 0
	}
	value, n := 0, 0
	for n < len(p.rest) && n < width && p.rest[n] >= '0' && p.rest[n] <= '9' {
		digit := int(p.rest[n] - '0')
		if value > hi/10 || value == hi/10 && digit > hi%10 {
			p.err = errChronoRange
			return 0
		}
		value = value*10 + digit
		n++
	}
	if n == 0 {
		p.err = errChronoInvalid
		return 0
	}
	if value < lo {
		p.err = errChronoRange
		return 0
	}
	p.rest = p.rest[n:]
	return value
}

func (p *chronoParser) pair(sep byte, lo, hi int) int {
	p.space()
	p.literal(sep)
	p.space()
	return p.number(2, lo, hi)
}

func (p *chronoParser) date() (year, month, day int) {
	p.space()
	sign, width := 1, 4
	if p.rest != "" && (p.rest[0] == '-' || p.rest[0] == '+') {
		if p.rest[0] == '-' {
			sign = -1
		}
		p.rest = p.rest[1:]
		width = len(p.rest)
	}
	year = sign * p.number(width, 0, 2147483647)
	month = p.pair('-', 1, 12)
	day = p.pair('-', 1, 31)
	return
}

func (p *chronoParser) clock(optionalSeconds bool) (hour, minute, second, nanos int) {
	p.space()
	hour = p.number(2, 0, 23)
	minute = p.pair(':', 0, 59)
	if p.err != nil {
		return
	}
	// NaiveTime optionally parses the whole seconds part. On a malformed
	// suffix the visitor reports leftover input at the original colon.
	suffix := *p
	second = suffix.pair(':', 0, 60)
	if suffix.err == nil && strings.HasPrefix(suffix.rest, ".") {
		suffix.rest = suffix.rest[1:]
		n := len(suffix.rest)
		nanos = suffix.number(9, 0, 999999999)
		for i := n - len(suffix.rest); i < 9; i++ {
			nanos *= 10
		}
		for suffix.rest != "" && suffix.rest[0] >= '0' && suffix.rest[0] <= '9' {
			suffix.rest = suffix.rest[1:]
		}
	}
	if optionalSeconds && suffix.err != nil {
		return hour, minute, 0, 0
	}
	*p = suffix
	return
}

func chronoDate(year, month, day int) string {
	switch {
	case year < 0:
		return fmt.Sprintf("-%04d-%02d-%02d", -year, month, day)
	case year > 9999:
		return fmt.Sprintf("+%d-%02d-%02d", year, month, day)
	default:
		return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
	}
}
func chronoClock(hour, minute, second, nanos int) string {
	clock := fmt.Sprintf("%02d:%02d:%02d", hour, minute, second)
	switch {
	case nanos == 0:
		return clock
	case nanos%1000000 == 0:
		return fmt.Sprintf("%s.%03d", clock, nanos/1000000)
	case nanos%1000 == 0:
		return fmt.Sprintf("%s.%06d", clock, nanos/1000)
	default:
		return fmt.Sprintf("%s.%09d", clock, nanos)
	}
}

func chronoArgument(text, hint string) (string, error) {
	p := chronoParser{rest: text}
	var year, month, day, hour, minute, second, nanos int
	if hint != "NaiveTime" {
		year, month, day = p.date()
	}
	if hint == "NaiveDateTime" {
		p.space()
		p.literal('T')
	}
	if hint != "NaiveDate" {
		hour, minute, second, nanos = p.clock(hint == "NaiveTime")
	}
	if p.err != nil {
		return "", p.err
	}
	p.space()
	if p.rest != "" {
		return "", errChronoLong
	}
	if hint == "NaiveTime" {
		return chronoClock(hour, minute, second, nanos), nil
	}
	// A date that Go would normalize (e.g. February 30) is invalid.
	if year < -262143 || year > 262142 || time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC).Day() != day {
		return "", errChronoRange
	}
	date := chronoDate(year, month, day)
	if hint == "NaiveDate" {
		return date, nil
	}
	return date + "T" + chronoClock(hour, minute, second, nanos), nil
}
