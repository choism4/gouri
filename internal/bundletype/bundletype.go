// Package bundletype tells a program which installer it came in.
//
// Like the bundler of Tauri, `gouri build` changes a text in the program that it packs: each installer gets a copy with
// the name of its kind. The texts are those of Tauri, so a tool that knows them works with both.
package bundletype

import (
	"bytes"
	"runtime"
)

const prefix = "__TAURI_BUNDLE_TYPE_VAR_"

// mark is __TAURI_BUNDLE_TYPE of tauri-utils. Nothing in the program changes it.
var mark = prefix + "UNK"

var names = map[string]string{"DEB": "deb", "RPM": "rpm", "PAC": "pacman", "APP": "appimage", "MSI": "msi", "NSS": "nsis"}

// Mark is the text in this program.
func Mark() string { return mark }

// Name is the kind of installer that this program came in: deb, rpm, appimage, pacman, msi or nsis, app on macOS, or "" if it
// is not known.
func Name() string {
	if name := names[mark[len(prefix):]]; name != "" {
		return name
	}
	if runtime.GOOS == "darwin" {
		return "app"
	}
	return ""
}

// Set writes the kind of installer into the program and reports whether it has a place for it. A program with an older
// Gouri library has none.
func Set(program []byte, name string) bool {
	for short, n := range names {
		if n != name {
			continue
		}
		found := false
		for rest := program; ; {
			at := bytes.Index(rest, []byte(prefix+"UNK"))
			if at < 0 {
				return found
			}
			found = true
			copy(rest[at+len(prefix):], short)
			rest = rest[at+len(prefix):]
		}
	}
	return false
}
