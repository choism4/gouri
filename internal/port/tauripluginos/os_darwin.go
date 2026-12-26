//go:build darwin && !ios

// SPDX-License-Identifier: MIT
//
// Translated from os_info 3.15.0, src/macos/mod.rs, sys-locale 0.3.2, src/apple.rs, and gethostname 1.1.0, src/lib.rs.

package tauripluginos

import (
	"os"
	"os/exec"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/plist"
	"github.com/choism4/gouri/internal/port/sys/objc"
)

func version() string {
	if data, err := os.ReadFile("/System/Library/CoreServices/SystemVersion.plist"); err == nil {
		if v, err := plist.ReadTopLevelString(data, "ProductVersion"); err == nil {
			return versionText(v)
		}
	}
	out, _ := exec.Command("sw_vers").Output()
	if v, ok := findPrefixedVersion(string(out), "ProductVersion:"); ok {
		return versionText(v)
	}
	return "Unknown"
}

// locale is the first language of CFLocaleCopyPreferredLanguages, which NSLocale has too.
func locale() (first *string) {
	objc.AutoreleasePool(func() {
		if list := pureobjc.ID(objc.Class("NSLocale")).Send(objc.Sel("preferredLanguages")); list != 0 {
			if s := list.Send(objc.Sel("firstObject")); s != 0 {
				if text := objc.GoString(s); text != "" {
					first = &text
				}
			}
		}
	})
	return first
}

func hostname() string {
	name, _ := os.Hostname()
	return name
}
