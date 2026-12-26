// Copyright 2013-2015 The rust-url developers.
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from url 2.5.9, src/lib.rs: Url::to_file_path.

package url

import (
	"runtime"
	"strings"
	"unicode/utf8"
)

// ToFilePath returns the path that the URL names, whatever its scheme is, and false when it names none.
func (u *URL) ToFilePath() (string, bool) { return u.toFilePath(runtime.GOOS == "windows") }

func (u *URL) toFilePath(windows bool) (string, bool) {
	path, ok := strings.CutPrefix(u.Path(), "/")
	if !ok {
		return "", false
	}
	segments := strings.Split(path, "/")
	host := ""
	if h, ok := u.Host(); ok && h.String() != "localhost" {
		if !windows || u.Scheme() != "file" {
			return "", false
		}
		host = u.HostStr()
	}
	if windows {
		return windowsFilePath(host, segments)
	}
	var b []byte
	for _, s := range segments {
		b = append(append(b, '/'), PercentDecodeStr(s)...)
	}
	// A windows drive letter must end with a slash.
	if n := len(b); n > 2 && letter(b[n-2]) && (b[n-1] == ':' || b[n-1] == '|') {
		b = append(b, '/')
	}
	return string(b), true
}

func letter(b byte) bool { return b|32 >= 'a' && b|32 <= 'z' }

func windowsFilePath(host string, segments []string) (string, bool) {
	out := `\\` + host
	if host == "" {
		first := segments[0]
		segments = segments[1:]
		if first == "" || !letter(first[0]) || first[1:] != ":" && !strings.EqualFold(first[1:], "%3a") {
			return "", false
		}
		out = first[:1] + ":"
	}
	for _, s := range segments {
		text := PercentDecodeStr(s)
		if !utf8.Valid(text) {
			return "", false
		}
		out += `\` + string(text)
	}
	return out, true
}
