// Package buildmode tells a program built by `gouri build` for its users from
// one that is being developed.
//
// `gouri build` sets the production mark with the linker. A marked program
// ignores the development signals: the environment variables GOURI_DEV and
// GOURI_DEV_URL, and the DevMode options. A program without the mark (go run,
// go build, gouri dev) honours them, and is a production program too while
// none of them is set.
package buildmode

import (
	"os"
	"strings"
)

// LinkerFlag is the -ldflags argument that marks a production build.
const LinkerFlag = "-X github.com/choism4/gouri/internal/buildmode.production=1"

const (
	envDev    = "GOURI_DEV"
	envDevURL = "GOURI_DEV_URL"
)

// production is set by LinkerFlag.
var production string

// Production reports whether the program carries the production mark.
func Production() bool { return production != "" }

// SetProductionForTest changes the mark and returns a function that restores it.
func SetProductionForTest(on bool) (restore func()) {
	old := production
	production = ""
	if on {
		production = "1"
	}
	return func() { production = old }
}

// EnvDevURL returns GOURI_DEV_URL, or "" in a production build.
func EnvDevURL() string {
	if Production() {
		return ""
	}
	return strings.TrimSpace(os.Getenv(envDevURL))
}

// EnvDev returns GOURI_DEV, or "" in a production build.
func EnvDev() string {
	if Production() {
		return ""
	}
	return strings.TrimSpace(os.Getenv(envDev))
}

// DevMode returns enabled, or false in a production build.
func DevMode(enabled bool) bool { return enabled && !Production() }

// Development reports whether the environment asks for development mode and the
// program honours it.
func Development() bool { return EnvDevURL() != "" || truthy(EnvDev()) }

// Ignored lists the development signals that are set but have no effect
// because the program is a production build.
func Ignored(devMode bool) []string {
	if !Production() {
		return nil
	}
	var out []string
	for _, name := range []string{envDev, envDevURL} {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			out = append(out, name)
		}
	}
	if devMode {
		out = append(out, "WithDevMode (devUrl only; developer tools stay on)")
	}
	return out
}

func truthy(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// DevURL returns the address of the development server the application uses:
// GOURI_DEV_URL, or the configured devUrl when DevMode or GOURI_DEV asks for
// it. It is empty in a production build and without a development signal.
func DevURL(devMode, smokeTest bool, configured string) string {
	if u := EnvDevURL(); u != "" {
		return u
	}
	if !smokeTest && (DevMode(devMode) || truthy(EnvDev())) {
		return strings.TrimSpace(configured)
	}
	return ""
}
