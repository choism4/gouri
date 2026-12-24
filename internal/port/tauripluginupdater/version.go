// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from semver 1.0.28, src/parse.rs, src/error.rs and src/impls.rs, and from time 0.3.55,
// src/parsing/parsable.rs, for the parts that tauri-plugin-updater 2.14.1 calls.

package tauripluginupdater

import (
	"cmp"
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Version is semver::Version.
type Version struct {
	Major, Minor, Patch uint64
	Pre, Build          string
}

const (
	posMajor = "major version number"
	posMinor = "minor version number"
	posPatch = "patch version number"
	posPre   = "pre-release identifier"
	posBuild = "build metadata"
)

// quotedChar is the first character of s as Rust prints it for debugging.
func quotedChar(s string) string {
	switch c := string([]rune(s)[0]); c {
	case `"`:
		return `'"'`
	case `'`:
		return `'\''`
	default:
		text := ipc.DebugString(c)
		return "'" + text[1:len(text)-1] + "'"
	}
}

// ParseVersion is Version::from_str.
func ParseVersion(text string) (v Version, err error) {
	if text == "" {
		return v, errors.New("empty string, expected a semver version")
	}
	numbers := []struct {
		pos string
		dst *uint64
	}{{posMajor, &v.Major}, {posMinor, &v.Minor}, {posPatch, &v.Patch}}
	pos := posMajor
	for i, n := range numbers {
		if i > 0 {
			if text == "" {
				return Version{}, fmt.Errorf("unexpected end of input while parsing %s", pos)
			}
			if text[0] != '.' {
				return Version{}, fmt.Errorf("unexpected character %s after %s", quotedChar(text), pos)
			}
			text = text[1:]
		}
		pos = n.pos
		if *n.dst, text, err = numericIdentifier(text, pos); err != nil {
			return Version{}, err
		}
	}
	for _, part := range []struct {
		sign, pos string
		dst       *string
	}{{"-", posPre, &v.Pre}, {"+", posBuild, &v.Build}} {
		rest, ok := strings.CutPrefix(text, part.sign)
		if !ok {
			continue
		}
		pos = part.pos
		if *part.dst, text, err = identifier(rest, pos); err != nil {
			return Version{}, err
		}
		if *part.dst == "" {
			return Version{}, fmt.Errorf("empty identifier segment in %s", pos)
		}
	}
	if text != "" {
		return Version{}, fmt.Errorf("unexpected character %s after %s", quotedChar(text), pos)
	}
	return v, nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func numericIdentifier(input, pos string) (value uint64, rest string, err error) {
	n := 0
	for ; n < len(input) && isDigit(input[n]); n++ {
		if value == 0 && n > 0 {
			return 0, "", fmt.Errorf("invalid leading zero in %s", pos)
		}
		high, low := bits.Mul64(value, 10)
		sum, carry := bits.Add64(low, uint64(input[n]-'0'), 0)
		if high != 0 || carry != 0 {
			return 0, "", fmt.Errorf("value of %s exceeds u64::MAX", pos)
		}
		value = sum
	}
	switch {
	case n > 0:
		return value, input[n:], nil
	case input != "":
		return 0, "", fmt.Errorf("unexpected character %s while parsing %s", quotedChar(input), pos)
	}
	return 0, "", fmt.Errorf("unexpected end of input while parsing %s", pos)
}

func identifier(input, pos string) (string, string, error) {
	done, segment, nonDigit := 0, 0, false
	for {
		c := byte(0)
		if done+segment < len(input) {
			c = input[done+segment]
		}
		switch {
		case c|0x20 >= 'a' && c|0x20 <= 'z' || c == '-':
			segment++
			nonDigit = true
			continue
		case isDigit(c):
			segment++
			continue
		}
		if segment == 0 {
			if done == 0 && c != '.' {
				return "", input, nil
			}
			return "", "", fmt.Errorf("empty identifier segment in %s", pos)
		}
		if pos == posPre && segment > 1 && !nonDigit && input[done] == '0' {
			return "", "", fmt.Errorf("invalid leading zero in %s", pos)
		}
		done += segment
		if c != '.' {
			return input[:done], input[done:], nil
		}
		done, segment, nonDigit = done+1, 0, false
	}
}

func (v Version) String() string {
	text := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		text += "-" + v.Pre
	}
	if v.Build != "" {
		text += "+" + v.Build
	}
	return text
}

// Compare is the total order of semver::Version, which looks at the build metadata, too.
func (v Version) Compare(w Version) int {
	if c := cmp.Or(cmp.Compare(v.Major, w.Major), cmp.Compare(v.Minor, w.Minor), cmp.Compare(v.Patch, w.Patch)); c != 0 {
		return c
	}
	if v.Pre != w.Pre {
		switch {
		case v.Pre == "": // A real release compares greater than prerelease.
			return 1
		case w.Pre == "":
			return -1
		}
		return compareIdentifiers(v.Pre, w.Pre, func(a, b string) int {
			return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
		})
	}
	if v.Build == w.Build {
		return 0
	}
	return compareIdentifiers(v.Build, w.Build, func(a, b string) int {
		// 0 < 00 < 1 < 01 < 001 < 2 < 02 < 002 < 10
		x, y := strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
		return cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(x, y), cmp.Compare(len(a), len(b)))
	})
}

// compareIdentifiers compares two lists that differ. An empty list is that of a version without metadata.
func compareIdentifiers(a, b string, numbers func(a, b string) int) int {
	numeric := func(s string) bool { return strings.Trim(s, "0123456789") == "" }
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		c := 0
		switch m, n := numeric(x[i]), numeric(y[i]); {
		case m && n:
			c = numbers(x[i], y[i])
		case m:
			return -1
		case n:
			return 1
		default:
			c = strings.Compare(x[i], y[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(x), len(y))
}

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
