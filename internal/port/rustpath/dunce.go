// SPDX-License-Identifier: CC0-1.0
// From dunce 1.0.5 src/lib.rs (Kornel Lesiński and contributors).
package rustpath

import (
	"strings"
	"unicode/utf8"
)

func wideLen(s string) int {
	n := 0
	for _, c := range s {
		n++
		if c > 0xffff {
			n++
		}
	}
	return n
}

func validFilename(name string) bool {
	if name == "" || !utf8.ValidString(name) || wideLen(name) > 255 || strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, c := range name {
		if c < 32 || strings.ContainsRune("<>:\"/\\|?*", c) {
			return false
		}
	}
	return true
}

// Reserved follows dunce's last-extension rule, including its short list
// of ASCII DOS names. This is deliberately not a general Win32 validator.
func Reserved(name string) bool {
	base, ok := Windows.FileStem(name)
	if !ok {
		return false
	}
	base = strings.TrimRight(base, ". ")
	if len(base) < 3 || len(base) > 4 {
		return false
	}
	for _, b := range base {
		if b > 127 {
			return false
		}
	}
	base = strings.ToUpper(base)
	switch base {
	case "CON", "AUX", "PRN", "NUL":
		return true
	}
	return len(base) == 4 && (base[:3] == "COM" || base[:3] == "LPT") && base[3] >= '1' && base[3] <= '9'
}

// IsSafeToStripUNC mirrors dunce's private is_safe_to_strip_unc.
// Only a verbatim disk path can qualify, never a verbatim network share.
func (s System) IsSafeToStripUNC(p string) bool {
	if s != Windows || s.Prefix(p).Kind != VerbatimDisk || wideLen(p) > 260 {
		return false
	}
	it := s.Components(p)
	it.Next()
	for _, c := range it.parts {
		if c.Kind == RootDir {
			continue
		}
		if c.Kind != Normal || !validFilename(c.Text) || Reserved(c.Text) {
			return false
		}
	}
	return true
}
func (s System) Simplified(p string) string {
	if s.IsSafeToStripUNC(p) && utf8.ValidString(p) {
		return p[4:]
	}
	return p
}

// Canonicalize lets the caller choose the filesystem and propagates its errors.
func (s System) Canonicalize(p string, resolve func(string) (string, error)) (string, error) {
	v, err := resolve(p)
	if err != nil {
		return "", err
	}
	return s.Simplified(v), nil
}
