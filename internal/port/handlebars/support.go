// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/support.rs (mod str).

package handlebars

import (
	"io"
	"strings"
)

// EscapeHTML mirrors handlebars::html_escape (src/support.rs::str::escape_html).
// See https://github.com/handlebars-lang/handlebars.js/blob/37411901da42200ced8e1a7fc2f67bf83526b497/lib/handlebars/utils.js#L1
func EscapeHTML(s string) string {
	var output strings.Builder
	for _, c := range s {
		switch c {
		case '<':
			output.WriteString("&lt;")
		case '>':
			output.WriteString("&gt;")
		case '"':
			output.WriteString("&quot;")
		case '&':
			output.WriteString("&amp;")
		case '\'':
			output.WriteString("&#x27;")
		case '`':
			output.WriteString("&#x60;")
		case '=':
			output.WriteString("&#x3D;")
		default:
			output.WriteRune(c)
		}
	}
	return output.String()
}

// NoEscape mirrors handlebars::no_escape.
func NoEscape(s string) string {
	return s
}

func writeIndented(s, indent string, w io.Writer) error {
	i := 0
	for {
		nextNL := strings.IndexByte(s[i:], '\n')
		if nextNL < 0 {
			if _, err := io.WriteString(w, s[i:]); err != nil {
				return err
			}
			return nil
		}
		if _, err := io.WriteString(w, s[i:i+nextNL+1]); err != nil {
			return err
		}
		i += nextNL + 1
		if i == len(s) {
			return nil
		}
		if _, err := io.WriteString(w, indent); err != nil {
			return err
		}
	}
}

func whitespaceMatcher(r rune) bool {
	return r == ' ' || r == '\t'
}

func newlineMatcher(r rune) bool {
	return r == '\n' || r == '\r'
}

func stripFirstNewline(s string) string {
	if rest, ok := strings.CutPrefix(s, "\r\n"); ok {
		return rest
	}
	if rest, ok := strings.CutPrefix(s, "\n"); ok {
		return rest
	}
	return s
}

func endsWithEmptyLine(text string) bool {
	s := strings.TrimRightFunc(text, whitespaceMatcher)
	if s == "" {
		return true
	}
	last := rune(s[len(s)-1])
	return newlineMatcher(last)
}

func startsWithEmptyLine(text string) bool {
	s := strings.TrimLeftFunc(text, whitespaceMatcher)
	if s == "" {
		return false
	}
	return newlineMatcher(rune(s[0]))
}
