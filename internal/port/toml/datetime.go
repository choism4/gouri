// Copyright (c) Individual contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from toml_datetime 1.0.0+spec-1.1.0, src/datetime.rs.

package toml

import (
	"fmt"
	"strconv"
	"strings"
)

// Date is a TOML calendar date (YYYY-MM-DD).
type Date struct {
	Year  uint16
	Month uint8
	Day   uint8
}

func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// Time is a TOML time-of-day (HH:MM[:SS][.fraction]).
type Time struct {
	Hour       uint8
	Minute     uint8
	Second     *uint8 // nil when omitted in TOML 1.1
	Nanosecond uint32
}

func (t Time) String() string {
	var b strings.Builder
	if t.Second != nil {
		fmt.Fprintf(&b, "%02d:%02d:%02d", t.Hour, t.Minute, *t.Second)
		if t.Nanosecond != 0 {
			frac := fmt.Sprintf("%09d", t.Nanosecond)
			frac = strings.TrimRight(frac, "0")
			b.WriteByte('.')
			b.WriteString(frac)
		}
	} else {
		fmt.Fprintf(&b, "%02d:%02d", t.Hour, t.Minute)
	}
	return b.String()
}

// Offset is a UTC offset for an offset date-time.
type Offset struct {
	IsZ     bool
	Minutes int16 // negative for west of UTC, positive for east
}

func (o Offset) String() string {
	if o.IsZ {
		return "Z"
	}
	sign := '+'
	m := int(o.Minutes)
	if m < 0 {
		sign = '-'
		m = -m
	}
	return fmt.Sprintf("%c%02d:%02d", sign, m/60, m%60)
}

// Datetime represents one of the four TOML date-time types matching
// toml_datetime::Datetime.
type Datetime struct {
	Date   *Date
	Time   *Time
	Offset *Offset
}

// Kind returns the toml-test tagged type name:
// "datetime", "datetime-local", "date-local", or "time-local".
func (dt Datetime) Kind() string {
	switch {
	case dt.Date != nil && dt.Time != nil && dt.Offset != nil:
		return "datetime"
	case dt.Date != nil && dt.Time != nil:
		return "datetime-local"
	case dt.Date != nil:
		return "date-local"
	default:
		return "time-local"
	}
}

// String formats dt matching toml_datetime::Datetime Display.
func (dt Datetime) String() string {
	var b strings.Builder
	if dt.Date != nil {
		b.WriteString(dt.Date.String())
		if dt.Time != nil {
			b.WriteByte('T')
		}
	}
	if dt.Time != nil {
		b.WriteString(dt.Time.String())
	}
	if dt.Offset != nil {
		b.WriteString(dt.Offset.String())
	}
	return b.String()
}

// ParseDatetime parses a TOML 1.0 / 1.1 date-time, date, or time literal.
func ParseDatetime(s string) (Datetime, error) {
	if len(s) < 5 {
		return Datetime{}, fmt.Errorf("invalid date-time")
	}
	if s[2] == ':' {
		t, rest, err := parseTimePart(s)
		if err != nil || rest != "" {
			return Datetime{}, fmt.Errorf("invalid date-time")
		}
		return Datetime{Time: &t}, nil
	}
	d, rest, err := parseDatePart(s)
	if err != nil {
		return Datetime{}, err
	}
	if rest == "" {
		return Datetime{Date: &d}, nil
	}
	sep := rest[0]
	if sep != 'T' && sep != 't' && sep != ' ' {
		return Datetime{}, fmt.Errorf("invalid date-time")
	}
	rest = rest[1:]
	t, rest, err := parseTimePart(rest)
	if err != nil {
		return Datetime{}, err
	}
	if rest == "" {
		return Datetime{Date: &d, Time: &t}, nil
	}
	off, rest, err := parseOffsetPart(rest)
	if err != nil || rest != "" {
		return Datetime{}, fmt.Errorf("invalid date-time")
	}
	return Datetime{Date: &d, Time: &t, Offset: &off}, nil
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

func parseDigitsExact(s string, n int) (int, string, bool) {
	if len(s) < n {
		return 0, s, false
	}
	v := 0
	for i := 0; i < n; i++ {
		if !isASCIIDigit(s[i]) {
			return 0, s, false
		}
		v = v*10 + int(s[i]-'0')
	}
	return v, s[n:], true
}

func isLeapYear(y int) bool {
	return (y%4 == 0 && y%100 != 0) || y%400 == 0
}

func daysInMonth(year, month int) int {
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if isLeapYear(year) {
			return 29
		}
		return 28
	default:
		return 0
	}
}

func parseDatePart(s string) (Date, string, error) {
	y, r, ok := parseDigitsExact(s, 4)
	if !ok || len(r) == 0 || r[0] != '-' {
		return Date{}, "", fmt.Errorf("invalid date-time")
	}
	m, r, ok := parseDigitsExact(r[1:], 2)
	if !ok || m < 1 || m > 12 || len(r) == 0 || r[0] != '-' {
		return Date{}, "", fmt.Errorf("invalid date-time")
	}
	d, r, ok := parseDigitsExact(r[1:], 2)
	if !ok || d < 1 || d > daysInMonth(y, m) {
		return Date{}, "", fmt.Errorf("invalid date-time")
	}
	return Date{Year: uint16(y), Month: uint8(m), Day: uint8(d)}, r, nil
}

func parseTimePart(s string) (Time, string, error) {
	h, r, ok := parseDigitsExact(s, 2)
	if !ok || h > 23 || len(r) == 0 || r[0] != ':' {
		return Time{}, "", fmt.Errorf("invalid date-time")
	}
	min, r, ok := parseDigitsExact(r[1:], 2)
	if !ok || min > 59 {
		return Time{}, "", fmt.Errorf("invalid date-time")
	}
	t := Time{Hour: uint8(h), Minute: uint8(min)}
	if len(r) == 0 || r[0] != ':' {
		// TOML 1.1: optional seconds
		return t, r, nil
	}
	sec, r, ok := parseDigitsExact(r[1:], 2)
	if !ok || sec > 60 {
		return Time{}, "", fmt.Errorf("invalid date-time")
	}
	secU := uint8(sec)
	t.Second = &secU
	if len(r) > 0 && r[0] == '.' {
		r = r[1:]
		n := 0
		for n < len(r) && isASCIIDigit(r[n]) {
			n++
		}
		if n == 0 {
			return Time{}, "", fmt.Errorf("invalid date-time")
		}
		frac := r[:n]
		if len(frac) > 9 {
			frac = frac[:9]
		}
		for len(frac) < 9 {
			frac += "0"
		}
		ns, err := strconv.ParseUint(frac, 10, 32)
		if err != nil {
			return Time{}, "", fmt.Errorf("invalid date-time")
		}
		t.Nanosecond = uint32(ns)
		r = r[n:]
	}
	return t, r, nil
}

func parseOffsetPart(s string) (Offset, string, error) {
	if len(s) == 0 {
		return Offset{}, "", fmt.Errorf("invalid date-time")
	}
	if s[0] == 'Z' || s[0] == 'z' {
		return Offset{IsZ: true}, s[1:], nil
	}
	sign := 0
	if s[0] == '+' {
		sign = 1
	} else if s[0] == '-' {
		sign = -1
	} else {
		return Offset{}, "", fmt.Errorf("invalid date-time")
	}
	h, r, ok := parseDigitsExact(s[1:], 2)
	if !ok || h > 23 || len(r) == 0 || r[0] != ':' {
		return Offset{}, "", fmt.Errorf("invalid date-time")
	}
	m, r, ok := parseDigitsExact(r[1:], 2)
	if !ok || m > 59 {
		return Offset{}, "", fmt.Errorf("invalid date-time")
	}
	return Offset{Minutes: int16(sign * (h*60 + m))}, r, nil
}
