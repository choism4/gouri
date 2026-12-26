// SPDX-License-Identifier: MIT
//
// Translated from os_info 3.15.0, src/version.rs and src/matcher.rs.

package tauripluginos

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// versionText is Version::from_string and its Display: 24.04 becomes 24.4.0.
func versionText(s string) string {
	if s == "" {
		return "Unknown"
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimSpace(s), "."), ".")
	if len(parts) > 3 {
		return s
	}
	numbers := [3]uint64{}
	for i, part := range parts {
		n, err := strconv.ParseUint(strings.TrimPrefix(part, "+"), 10, 64)
		if err != nil {
			return s
		}
		numbers[i] = n
	}
	return fmt.Sprintf("%d.%d.%d", numbers[0], numbers[1], numbers[2])
}

func findPrefixedWord(s, prefix string) (string, bool) {
	_, after, ok := strings.Cut(s, prefix)
	if !ok {
		return "", false
	}
	after = strings.TrimLeftFunc(after, unicode.IsSpace)
	if end := strings.IndexFunc(after, unicode.IsSpace); end >= 0 {
		after = after[:end]
	}
	return after, true
}

func findPrefixedVersion(s, prefix string) (string, bool) {
	word, ok := findPrefixedWord(s, prefix)
	return word, ok && !strings.HasPrefix(word, ".") && !strings.HasSuffix(word, ".")
}

func findByKey(s, key string) (string, bool) {
	for line := range strings.Lines(s) {
		if value, ok := strings.CutPrefix(line, key+"="); ok {
			return strings.TrimFunc(value, func(c rune) bool { return c == '"' || unicode.IsSpace(c) }), true
		}
	}
	return "", false
}
