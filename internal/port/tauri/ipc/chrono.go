// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/choism4/gouri/internal/port/serdejson"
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

// FromStr for DateTime accepts a relaxed RFC 3339 spelling. Offset
// minutes are mandatory even when a colon is omitted.
func (p *chronoParser) zonePair() int {
	if p.err != nil {
		return 0
	}
	if len(p.rest) < 2 {
		p.err = errChronoShort
		return 0
	}
	a, b := p.rest[0], p.rest[1]
	if a < '0' || a > '9' || b < '0' || b > '9' {
		p.err = errChronoInvalid
		return 0
	}
	p.rest = p.rest[2:]
	return int(a-'0')*10 + int(b-'0')
}

func (p *chronoParser) offset() int {
	p.space()
	if p.err != nil {
		return 0
	}
	if p.rest == "" {
		p.err = errChronoShort
		return 0
	}
	if len(p.rest) >= 3 && strings.EqualFold(p.rest[:3], "UTC") {
		p.rest = p.rest[3:]
		return 0
	}
	sign := 1
	switch {
	case p.rest[0] == 'Z' || p.rest[0] == 'z':
		p.rest = p.rest[1:]
		return 0
	case p.rest[0] == '+':
		p.rest = p.rest[1:]
	case p.rest[0] == '-':
		p.rest = p.rest[1:]
		sign = -1
	case strings.HasPrefix(p.rest, "−"):
		p.rest = p.rest[len("−"):]
		sign = -1
	default:
		p.err = errChronoInvalid
		return 0
	}
	h := p.zonePair()
	p.rest = strings.TrimLeftFunc(p.rest, func(c rune) bool { return c == ':' || unicode.IsSpace(c) })
	m := p.zonePair()
	if m >= 60 {
		p.err = errChronoRange
	}
	return sign * (h*3600 + m*60)
}

func chronoZone(offset int) string {
	if offset == 0 {
		return "Z"
	}
	sign := "+"
	if offset < 0 {
		sign = "-"
		offset = -offset
	}
	minutes := (offset + 30) / 60
	return fmt.Sprintf("%s%02d:%02d", sign, minutes/60, minutes%60)
}

func chronoArgument(text, hint string) (string, error) {
	p := chronoParser{rest: text}
	var year, month, day, hour, minute, second, nanos, offset int
	zoned := hint == "DateTimeUtc" || hint == "DateTimeLocal" || hint == "DateTimeFixedOffset"
	if hint != "NaiveTime" {
		year, month, day = p.date()
	}
	if hint == "NaiveDateTime" {
		p.space()
		p.literal('T')
	} else if zoned {
		if p.rest != "" && (p.rest[0] == 't' || p.rest[0] == ' ') {
			p.rest = p.rest[1:]
		} else {
			p.literal('T')
		}
	}
	if hint != "NaiveDate" {
		hour, minute, second, nanos = p.clock(hint == "NaiveTime")
	}
	if zoned {
		offset = p.offset()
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
	var zone string
	if zoned {
		if offset <= -86400 || offset >= 86400 {
			return "", errChronoRange
		}
		// Leap seconds are represented separately from the wall clock.
		// Go would otherwise normalize :60 into the following minute.
		instant := time.Date(year, time.Month(month), day, hour, minute, min(second, 59), nanos, time.UTC).Add(-time.Duration(offset) * time.Second)
		if instant.Year() < -262143 || instant.Year() > 262142 {
			return "", errChronoRange
		}
		if hint != "DateTimeFixedOffset" {
			if hint == "DateTimeLocal" {
				instant = instant.Local()
			}
			year, month, day = instant.Year(), int(instant.Month()), instant.Day()
			hour, minute = instant.Hour(), instant.Minute()
			if second != 60 {
				second = instant.Second()
			}
			_, offset = instant.Zone()
		}
		zone = chronoZone(offset)
	}
	date := chronoDate(year, month, day)
	if hint == "NaiveDate" {
		return date, nil
	}
	return date + "T" + chronoClock(hour, minute, second, nanos) + zone, nil
}

// Unix timestamp adapters use integers, with a unit-specific error for
// DateTime<Utc> and a common one for NaiveDateTime. Perform the range
// check in epoch seconds to avoid an intermediate nanosecond overflow.
func chronoTimestamp(v any, hint string) (int64, error) {
	h, naive := strings.CutPrefix(hint, "naive_")
	unit := strings.TrimPrefix(h, "ts_")
	expected := "a unix timestamp"
	if !naive {
		expected += " in " + unit
	}
	var value int64
	switch n := v.(type) {
	case int64:
		value = n
	case uint64:
		if n > math.MaxInt64 {
			return 0, fmt.Errorf("value is not a legal timestamp: %d", n)
		}
		value = int64(n)
	case serdejson.Number:
		i, err := strconv.ParseInt(n.String(), 10, 64)
		if err != nil {
			return 0, errors.New("invalid number")
		}
		value = i
	default:
		return 0, InvalidType(v, expected)
	}
	var perSecond int64
	switch unit {
	case "seconds":
		perSecond = 1
	case "milliseconds":
		perSecond = 1000
	case "microseconds":
		perSecond = 1000000
	case "nanoseconds":
		return value, nil
	default:
		return 0, errors.New("unsupported timestamp unit")
	}
	// Both limits are whole seconds. All values up to microsecond
	// resolution fit in int64 throughout chrono's calendar.
	minSec := time.Date(-262143, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	endSec := time.Date(262143, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	if value < minSec*perSecond || value >= endSec*perSecond {
		return 0, fmt.Errorf("value is not a legal timestamp: %d", value)
	}
	return value, nil
}
