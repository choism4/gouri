// SPDX-License-Identifier: CC0-1.0 OR MIT-0 OR Apache-2.0
//
// Translated from dunce 1.0.5, src/lib.rs: simplified.

package rustpath

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Simplified removes the \\?\ in front of a Windows path when the path means the
// same without it.
func Simplified(style Style, path string) string {
	if style != Windows || !isSafeToStripUNC(path) || !utf8.ValidString(path) {
		return path
	}
	return path[4:]
}

func windowsCharLen(s string) int { return len(utf16.Encode([]rune(s))) }

func isValidFilename(name string) bool {
	if (len(name) > 255 && windowsCharLen(name) > 255) || name == "" || !utf8.ValidString(name) {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < 32 {
			return false
		}
	}
	if strings.ContainsAny(name, `<>:"/\|?*`) {
		return false
	}
	// Filename can't end with . or space (except before extension, but this checks the whole name)
	return !strings.HasSuffix(name, " ") && !strings.HasSuffix(name, ".")
}

var reservedNames = [...]string{
	"AUX", "NUL", "PRN", "CON", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8",
	"COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
}

// isReserved reports a DOS device name; con.txt is reserved too.
func isReserved(name string) bool {
	stem, ok := fileStem(Windows, name)
	if !ok {
		return false
	}
	// "con.. .txt" is "CON" for DOS
	stem = strings.TrimRight(stem, " .")
	for _, reserved := range reservedNames {
		if strings.EqualFold(stem, reserved) {
			return true
		}
	}
	return false
}

func isSafeToStripUNC(path string) bool {
	comps := NewComponents(Windows, path)
	if comps.prefix.kind != verbatimDisk {
		return false
	}
	comps.Next()
	for {
		c, ok := comps.Next()
		if !ok {
			break
		}
		switch c.Kind {
		case RootDir:
		case Normal:
			if !isValidFilename(c.Text) || isReserved(c.Text) {
				return false
			}
		default:
			return false // UNC paths take things like ".." literally
		}
	}
	return len(path) <= 260 || windowsCharLen(path) <= 260
}
