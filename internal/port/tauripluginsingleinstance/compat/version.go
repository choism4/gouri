// Package compat identifies the single-instance behavior selected by Cargo.
// It can be used by the migration CLI without pulling in a desktop runtime.
package compat

import "github.com/choism4/gouri/internal/port/semver"

// ReplacesLinuxInstance reports whether a second process can take the
// D-Bus name from the first. Plugin 2.2.1 started using zbus 5's builder.
// Version 5.9 changed the default, and plugin 2.3.1 turned replacement off.
func ReplacesLinuxInstance(plugin, zbus string) bool {
	p, err := semver.ParseVersion(plugin)
	if err != nil || p.Major != 2 || p.Pre != "" ||
		!(p.Minor == 2 && p.Patch >= 1 || p.Minor == 3 && p.Patch == 0) {
		return false
	}
	z, err := semver.ParseVersion(zbus)
	return err == nil && z.Major == 5 && z.Minor >= 9 && z.Pre == ""
}
