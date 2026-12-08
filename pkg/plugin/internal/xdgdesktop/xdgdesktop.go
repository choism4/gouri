// Package xdgdesktop holds helpers shared by the Linux plugins that write
// freedesktop.org Desktop Entry files.
package xdgdesktop

import (
	"os"
	"path/filepath"
	"strings"
)

// reserved are the characters that force an Exec argument to be quoted.
const reserved = " \t\n\"'\\><~|&;$*?#()`"

// QuoteExecArg renders one argument of an Exec= value per the Desktop Entry
// spec: the argument is quoted when it holds a reserved character, `"`, "`",
// `$` and `\` are backslash-escaped inside the quotes, the result is escaped
// once more as a string value (so each `\` is doubled), and a literal `%` is
// written `%%` so it is not read as a field code.
func QuoteExecArg(arg string) string {
	quoted := arg
	if arg == "" || strings.ContainsAny(arg, reserved) {
		var b strings.Builder
		b.WriteByte('"')
		for _, r := range arg {
			switch r {
			case '"', '`', '$', '\\':
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		b.WriteByte('"')
		quoted = b.String()
	}
	var b strings.Builder
	for _, r := range quoted {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '%':
			b.WriteString("%%")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// LaunchPath returns the path a desktop entry should start: the AppImage file
// when running from one (os.Executable then points into a temporary mount
// that disappears on exit), otherwise exe.
func LaunchPath(exe string) string {
	if img := strings.TrimSpace(os.Getenv("APPIMAGE")); img != "" && filepath.IsAbs(img) {
		return img
	}
	return exe
}
