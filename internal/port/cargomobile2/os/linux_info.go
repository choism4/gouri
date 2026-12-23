// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/linux/info.rs.

package osutil

import (
	"fmt"
	stdos "os"
	"regexp"
)

var (
	osReleaseNameRe    = regexp.MustCompile(`\bNAME="?(.*)\b`)
	osReleaseVersionRe = regexp.MustCompile(`\bVERSION="?(.*)\b`)
)

// Info mirrors cargo_mobile2::os::Info.
type Info struct {
	Name    string
	Version string
}

// ParseOSRelease parses /etc/os-release text matching src/os/linux/info.rs::check.
func ParseOSRelease(path, release string) (Info, error) {
	nm := osReleaseNameRe.FindStringSubmatch(release)
	if nm == nil {
		return Info{}, fmt.Errorf("Failed to find `NAME` in %q: %q", path, release)
	}
	vm := osReleaseVersionRe.FindStringSubmatch(release)
	if vm == nil {
		return Info{}, fmt.Errorf("Failed to find `VERSION` in %q: %q", path, release)
	}
	return Info{Name: nm[1], Version: vm[1]}, nil
}

// CheckLinuxInfo mirrors src/os/linux/info.rs::check.
func CheckLinuxInfo() (Info, error) {
	const path = "/etc/os-release"
	data, err := stdos.ReadFile(path)
	if err != nil {
		return Info{}, fmt.Errorf("Failed to read %q: %w", path, err)
	}
	return ParseOSRelease(path, string(data))
}
