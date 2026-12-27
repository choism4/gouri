// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from time 0.3.55, src/parsing/parsable.rs, for the parts
// that tauri-plugin-updater 2.14.1 calls.

package tauripluginupdater

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/semver"
)

// Version is semver::Version.
type Version = semver.Version

// ParseVersion is Version::from_str.
func ParseVersion(text string) (Version, error) { return semver.ParseVersion(text) }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// parseRFC3339 is OffsetDateTime::parse with Rfc3339. Unlike time.Parse it takes any separator between the date
// and the time, a small z, and a leap second.
func parseRFC3339(input string) (time.Time, error) {
	var failed error
	component := func(name string) { failed = fmt.Errorf("the '%s' component could not be parsed", name) }
	digits := func(n int, name string) int {
		if failed != nil {
			return 0
		}
		if len(input) < n || strings.Trim(input[:n], "0123456789") != "" {
			component(name)
			return 0
		}
		value, _ := strconv.Atoi(input[:n])
		input = input[n:]
		return value
	}
	literal := func(c byte) {
		if failed != nil {
			return
		}
		if input == "" || input[0] != c {
			failed = errors.New("a character literal was not valid")
			return
		}
		input = input[1:]
	}
	year := digits(4, "year")
	literal('-')
	month := digits(2, "month")
	if failed == nil && month == 0 {
		component("month")
	}
	literal('-')
	day := digits(2, "day")
	if failed == nil {
		if input == "" {
			component("separator")
		} else {
			input = input[1:]
		}
	}
	hour := digits(2, "hour")
	literal(':')
	minute := digits(2, "minute")
	literal(':')
	second := digits(2, "second")
	nanosecond := 0
	if failed == nil && strings.HasPrefix(input, ".") {
		n := 1
		for scale := 100_000_000; n < len(input) && isDigit(input[n]); n++ {
			nanosecond += int(input[n]-'0') * scale
			scale /= 10
		}
		if n == 1 {
			component("subsecond")
		}
		input = input[n:]
	}
	offset := 0
	switch {
	case failed != nil:
	case input != "" && input[0]|0x20 == 'z':
		input = input[1:]
	case input == "" || input[0] != '+' && input[0] != '-':
		component("offset hour")
	default:
		negative := input[0] == '-'
		input = input[1:]
		hours := digits(2, "offset hour")
		if failed == nil && hours > 23 {
			component("offset hour")
		}
		literal(':')
		minutes := digits(2, "offset minute")
		if failed == nil && minutes > 59 {
			failed = errors.New("offset minute was not in range")
		}
		if offset = hours*3600 + minutes*60; negative {
			offset = -offset
		}
	}
	if failed != nil {
		return time.Time{}, failed
	}
	if input != "" {
		return time.Time{}, errors.New("unexpected trailing characters; the end of input was expected")
	}
	leap := second == 60
	if leap {
		second, nanosecond = 59, 999_999_999
	}
	zone := time.UTC
	if offset != 0 {
		zone = time.FixedZone("", offset)
	}
	t := time.Date(year, time.Month(month), day, hour, minute, second, nanosecond, zone)
	for _, c := range []struct {
		name string
		ok   bool
	}{
		{"month", month <= 12},
		{"day", day >= 1 && day <= time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()},
		{"hour", hour < 24},
		{"minute", minute < 60},
		{"second", second < 60},
	} {
		if !c.ok {
			return time.Time{}, fmt.Errorf("%s was not in range", c.name)
		}
	}
	// A leap second is the last second of a month in UTC.
	if utc := t.UTC(); leap && (utc.Hour() != 23 || utc.Minute() != 59 || utc.AddDate(0, 0, 1).Day() != 1) {
		return time.Time{}, errors.New("second was not in range")
	}
	return t, nil
}
