package migrate

import (
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
)

// watchImmediate and watch share one command. A capability alone cannot
// enable a command that was not compiled into the original Rust app.
func (c crate) fsSource(locked string) string {
	if !c.has("watch") {
		return "tauriplugin.FSWithOptions(tauriplugin.FSOptions{})"
	}
	version := locked
	if version == "" {
		// Keep the old notification behavior for a broad requirement
		// such as "2". A simple minimum of 2.8 or newer is unambiguous.
		version = strings.TrimSpace(c.requirement)
		for _, prefix := range []string{">=", "=", "^", "~"} {
			if strings.HasPrefix(version, prefix) {
				version = strings.TrimSpace(strings.TrimPrefix(version, prefix))
				break
			}
		}
		if strings.Count(version, ".") == 1 {
			version += ".0"
		}
	}
	v, err := semver.ParseVersion(version)
	if err == nil && v.Major == 2 && v.Compare(semver.Version{Major: 2, Minor: 8}) >= 0 {
		return "tauriplugin.FSWithOptions(tauriplugin.FSOptions{Watch:true,Debounce08:true})"
	}
	return "tauriplugin.FS()"
}
