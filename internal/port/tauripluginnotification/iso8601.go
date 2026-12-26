// Copyright (c) Jacob Pratt et al.
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from time 0.3.55, src/parsing/iso8601.rs, src/parsing/combinator/rfc/iso8601.rs,
// src/parsing/parsable.rs, src/parsing/parsed.rs and src/formatting/iso8601.rs, as far as an
// OffsetDateTime in the well-known format Iso8601 needs them.

package tauripluginnotification

import (
	"errors"
	"fmt"
	"math"
	"time"
)

type extendedKind int

const (
	kindUnknown extendedKind = iota
	kindBasic
	kindExtended
)

func (k *extendedKind) coerce(to extendedKind) bool {
	if *k == kindUnknown {
		*k = to
	}
	return *k == to
}

var (
	errInvalidLiteral          = errors.New("a character literal was not valid")
	errTrailingCharacters      = errors.New("unexpected trailing characters; the end of input was expected")
	errInsufficientInformation = errors.New("the `Parsed` struct did not include enough information to construct the type")
)

func invalidComponent(name string) error {
	return fmt.Errorf("the '%s' component could not be parsed", name)
}

func notInRange(name string) error { return fmt.Errorf("%s was not in range", name) }

// parsed is Parsed. A negative number is a component that is missing, except for the offset.
type parsed struct {
	year                              int
	month, day, ordinal, week         int
	weekday                           int // 1 is Monday
	hour, minute, second, nano        int
	hasOffset                         bool
	offsetHour, offsetMinute          int
	hasCalendar, hasOrdinal, hasWeeks bool
}

// digits reads exactly n digits.
func digits(in string, n int) (int, string, bool) {
	if len(in) < n {
		return 0, in, false
	}
	v := 0
	for i := range n {
		if in[i] < '0' || in[i] > '9' {
			return 0, in, false
		}
		v = v*10 + int(in[i]-'0')
	}
	return v, in[n:], true
}

func char(in string, c byte) (string, bool) {
	if in != "" && in[0] == c {
		return in[1:], true
	}
	return in, false
}

func signOf(in string) (int, string, bool) {
	if rest, ok := char(in, '-'); ok {
		return -1, rest, true
	}
	rest, ok := char(in, '+')
	return 1, rest, ok
}

// float reads two digits and, after a period or a comma, at least one more. fraction is negative
// without them.
func float(in string) (integer int, fraction float64, rest string, ok bool) {
	integer, rest, ok = digits(in, 2)
	if !ok {
		return 0, 0, in, false
	}
	if rest == "" || rest[0] != '.' && rest[0] != ',' {
		return integer, -1, rest, true
	}
	d, rest, ok := digits(rest[1:], 1)
	if !ok {
		return 0, 0, in, false
	}
	fraction = float64(d) / 10
	divisor := 10.0
	for {
		d, next, ok := digits(rest, 1)
		if !ok {
			return integer, fraction, rest, true
		}
		rest = next
		divisor *= 10
		fraction += float64(d) / divisor
	}
}

func (p *parsed) parseDate(in string, kind *extendedKind) (string, error) {
	sign, rest, signed := signOf(in)
	n := 4
	if signed {
		n = 6
	}
	year, rest, ok := digits(rest, n)
	if !ok {
		return in, invalidComponent("year")
	}
	if signed {
		year *= sign
	}
	yearOK := year >= -9999 && year <= 9999
	*kind = kindBasic
	if next, ok := char(rest, '-'); ok {
		rest, *kind = next, kindExtended
	}
	separator := func(in string) (string, bool) {
		if *kind != kindExtended {
			return in, true
		}
		return char(in, '-')
	}

	month, day, end, err := func() (int, int, string, error) {
		month, in, ok := digits(rest, 2)
		if !ok || month < 1 || month > 12 {
			return 0, 0, "", invalidComponent("month")
		}
		if in, ok = separator(in); !ok {
			return 0, 0, "", errInvalidLiteral
		}
		day, in, ok := digits(in, 2)
		if !ok || day == 0 {
			return 0, 0, "", invalidComponent("day")
		}
		return month, day, in, nil
	}()
	if err == nil {
		switch {
		case !yearOK:
			return in, invalidComponent("year")
		case day > 31:
			return in, invalidComponent("day")
		}
		p.year, p.month, p.day, p.hasCalendar = year, month, day, true
		return end, nil
	}
	first := err

	if ordinal, end, ok := digits(rest, 3); ok && ordinal != 0 {
		switch {
		case !yearOK:
			return in, invalidComponent("year")
		case ordinal > 366:
			return in, invalidComponent("ordinal")
		}
		p.year, p.ordinal, p.hasOrdinal = year, ordinal, true
		return end, nil
	}

	rest, ok = char(rest, 'W')
	if !ok {
		return in, first
	}
	week, rest, ok := digits(rest, 2)
	if !ok || week == 0 {
		return in, invalidComponent("week")
	}
	if rest, ok = separator(rest); !ok {
		return in, errInvalidLiteral
	}
	weekday, rest, ok := digits(rest, 1)
	if !ok || weekday < 1 || weekday > 7 {
		return in, invalidComponent("weekday")
	}
	switch {
	case !yearOK:
		return in, invalidComponent("year")
	case week > 53:
		return in, invalidComponent("week")
	}
	p.year, p.week, p.weekday, p.hasWeeks = year, week, weekday, true
	return rest, nil
}

func (p *parsed) parseTime(in string, kind *extendedKind, dateIsPresent bool) (string, error) {
	start := in
	in, ok := char(in, 'T')
	if !ok && dateIsPresent {
		return start, errInvalidLiteral
	}
	hour, fraction, in, ok := float(in)
	if !ok || hour > 23 {
		return start, invalidComponent("hour")
	}
	if fraction >= 0 {
		p.hour = hour
		p.minute = int(fraction * 60)
		p.second = int(math.Mod(fraction*3600, 60))
		p.nano = int(math.Mod(fraction*3600e9, 1e9))
		return in, nil
	}
	p.hour = hour

	if rest, ok := char(in, ':'); ok {
		if !kind.coerce(kindExtended) {
			return start, invalidComponent("minute")
		}
		in = rest
	}
	minute, fraction, rest, ok := float(in)
	switch {
	case !ok && *kind == kindExtended:
		return start, invalidComponent("minute")
	case !ok:
		p.minute, p.second, p.nano = 0, 0, 0
		return in, nil
	}
	in = rest
	kind.coerce(kindBasic)
	if minute > 59 {
		return start, invalidComponent("minute")
	}
	p.minute = minute
	if fraction >= 0 {
		p.second = int(fraction * 60)
		p.nano = int(math.Mod(fraction*60e9, 1e9))
		return in, nil
	}

	if *kind == kindExtended {
		if in, ok = char(in, ':'); !ok {
			p.second, p.nano = 0, 0
			return in, nil
		}
	}
	second, fraction, rest, ok := float(in)
	if !ok {
		if *kind == kindExtended {
			return start, invalidComponent("second")
		}
		second, rest = 0, in
	}
	nano := 0
	if ok && fraction >= 0 {
		nano = int(math.Round(fraction * 1e9))
	}
	if second > 60 {
		return start, invalidComponent("second")
	}
	if nano > 999_999_999 {
		return start, invalidComponent("subsecond")
	}
	p.second, p.nano = second, nano
	return rest, nil
}

func (p *parsed) parseOffset(in string, kind *extendedKind) (string, error) {
	if rest, ok := char(in, 'Z'); ok {
		p.hasOffset, p.offsetHour, p.offsetMinute = true, 0, 0
		return rest, nil
	}
	sign, rest, ok := signOf(in)
	if !ok {
		return in, invalidComponent("offset hour")
	}
	hour, rest, ok := digits(rest, 2)
	if !ok || hour > 25 {
		return in, invalidComponent("offset hour")
	}
	p.hasOffset, p.offsetHour = true, sign*hour
	if *kind != kindBasic {
		if next, ok := char(rest, ':'); ok {
			kind.coerce(kindExtended)
			rest = next
		}
	}
	p.offsetMinute = 0
	if minute, next, ok := digits(rest, 2); ok {
		if minute > 59 {
			return in, invalidComponent("offset minute")
		}
		p.offsetMinute, rest = sign*minute, next
	}
	kind.coerce(kindBasic)
	return rest, nil
}

// parseISO8601 is OffsetDateTime::parse with Iso8601.
func parseISO8601(in string) (time.Time, error) {
	p := parsed{hour: -1, minute: -1, second: -1, nano: -1}
	kind := kindUnknown
	var first error
	note := func(err error) bool {
		if err != nil && first == nil {
			first = err
		}
		return err == nil
	}
	in, err := p.parseDate(in, &kind)
	hasDate := note(err)
	in, err = p.parseTime(in, &kind, hasDate)
	hasTime := note(err)
	hasOffset := false
	if !hasDate || hasTime {
		in, err = p.parseOffset(in, &kind)
		hasOffset = note(err)
	}
	if !hasDate && !hasTime && !hasOffset {
		return time.Time{}, first
	}
	if in != "" {
		return time.Time{}, errTrailingCharacters
	}
	return p.time()
}

// time is TryFrom<Parsed> for OffsetDateTime.
func (p *parsed) time() (time.Time, error) {
	leap := p.second == 60
	if leap {
		p.second, p.nano = 59, 999_999_999
	}
	var date time.Time
	switch {
	case p.hasOrdinal:
		date = time.Date(p.year, 1, p.ordinal, 0, 0, 0, 0, time.UTC)
		if date.Year() != p.year {
			return date, notInRange("ordinal")
		}
	case p.hasCalendar:
		date = time.Date(p.year, time.Month(p.month), p.day, 0, 0, 0, 0, time.UTC)
		if date.Day() != p.day {
			return date, notInRange("day")
		}
	case p.hasWeeks:
		// The week with the 4th of January is the first one.
		fourth := time.Date(p.year, 1, 4, 0, 0, 0, 0, time.UTC)
		monday := fourth.AddDate(0, 0, -(int(fourth.Weekday())+6)%7)
		if _, last := time.Date(p.year, 12, 28, 0, 0, 0, 0, time.UTC).ISOWeek(); p.week > last {
			return date, notInRange("week")
		}
		date = monday.AddDate(0, 0, (p.week-1)*7+p.weekday-1)
	default:
		return date, errInsufficientInformation
	}
	if p.hour < 0 || !p.hasOffset {
		return date, errInsufficientInformation
	}
	zone := time.UTC
	if seconds := (p.offsetHour*60 + p.offsetMinute) * 60; seconds != 0 {
		zone = time.FixedZone("", seconds)
	}
	t := time.Date(date.Year(), date.Month(), date.Day(), p.hour, p.minute, p.second, p.nano, zone)
	if leap {
		if u := t.UTC(); u.Hour() != 23 || u.Minute() != 59 || u.AddDate(0, 0, 1).Day() != 1 {
			return t, notInRange("second")
		}
	}
	return t, nil
}

// formatISO8601 is the format of the module iso8601 in src/models.rs: Iso8601 with a year of four digits.
func formatISO8601(t time.Time) (string, error) {
	if year := t.Year(); year < 0 || year > 9999 {
		return "", errors.New("The year component cannot be formatted into the requested format.")
	}
	return t.Format("2006-01-02T15:04:05.000000000Z07:00"), nil
}
