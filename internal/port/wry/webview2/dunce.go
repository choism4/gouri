// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Written after dunce 1.0.5, src/lib.rs, as it is on Windows.

package webview2

import (
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// simplified is dunce::simplified: `\\?\C:\Windows` becomes `C:\Windows`, unless the short
// form means something else.
func simplified(path string) string {
	rest, ok := strings.CutPrefix(path, `\\?\`)
	if !ok || !utf8.ValidString(path) || len(rest) < 2 || rest[1] != ':' || !isLetter(rest[0]) {
		return path
	}
	if len(rest) > 2 && rest[2] != '\\' {
		return path
	}
	for name := range strings.SplitSeq(rest[2:], `\`) {
		if name != "" && (!isValidFilename(name) || isReserved(name)) {
			return path
		}
	}
	// However, if the path is going to be used as a directory it's 248
	if utf16Len(path) > 260 {
		return path
	}
	return rest
}

func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

func utf16Len(s string) (n int) {
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func isValidFilename(name string) bool {
	if utf16Len(name) > 255 || strings.ContainsAny(name, `<>:"/\|?*`) ||
		strings.ContainsFunc(name, func(r rune) bool { return r < 32 }) {
		return false
	}
	// Filename can't end with . or space (except before extension, but this checks the whole name)
	return name != "" && !strings.HasSuffix(name, " ") && !strings.HasSuffix(name, ".")
}

var reservedNames = []string{
	"AUX", "NUL", "PRN", "CON", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8",
	"COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
}

// isReserved: con.txt is reserved too, and "con.. .txt" is "CON" for DOS.
func isReserved(name string) bool {
	stem := name
	if dot := strings.LastIndexByte(name, '.'); dot > 0 { // file_stem
		stem = name[:dot]
	}
	return slices.Contains(reservedNames, strings.ToUpper(strings.TrimRight(stem, " .")))
}
