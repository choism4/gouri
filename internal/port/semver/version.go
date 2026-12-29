// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from semver 1.0.28, src/parse.rs, src/error.rs and src/impls.rs.

// Package semver implements the Rust version ordering used by Tauri's bundler and updater.
package semver

import (
	"cmp"
	"errors"
	"fmt"
	"math/bits"
	"strings"
	"unicode"
	"unicode/utf8"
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
	c, _ := utf8.DecodeRuneInString(s)
	switch c {
	case 0:
		return `'\0'`
	case '\n':
		return `'\n'`
	case '\r':
		return `'\r'`
	case '\t':
		return `'\t'`
	case '\\', '\'':
		return `'\` + string(c) + `'`
	default:
		if unicode.IsPrint(c) && !unicode.In(c, unicode.Mn, unicode.Me) {
			return "'" + string(c) + "'"
		}
		return fmt.Sprintf(`'\u{%x}'`, c)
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
