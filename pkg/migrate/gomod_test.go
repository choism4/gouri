package migrate

import (
	"runtime/debug"
	"testing"
)

func TestProjectModuleVersion(t *testing.T) {
	const installed = "v0.8.1-0.20261227170911-0fbbcef46b57"
	download := debug.Module{Path: gouriModulePath, Version: installed, Sum: "h1:module"}
	for _, tc := range []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{"installed revision", &debug.BuildInfo{Main: download}, installed},
		{"installed release", &debug.BuildInfo{Main: debug.Module{Path: gouriModulePath, Version: "v0.9.0", Sum: "h1:module"}}, "v0.9.0"},
		{"indirect tool", &debug.BuildInfo{Main: debug.Module{Path: "example.org/tool", Version: "v1.0.0", Sum: "h1:other"}, Deps: []*debug.Module{&download}}, installed},
		{"no stamp", nil, DefaultGouriModuleVersion},
		{"checkout", &debug.BuildInfo{Main: debug.Module{Path: gouriModulePath, Version: installed}}, DefaultGouriModuleVersion},
		{"dirty checkout", &debug.BuildInfo{Main: debug.Module{Path: gouriModulePath, Version: installed + "+dirty", Sum: "h1:module"}}, DefaultGouriModuleVersion},
		{"local replacement", &debug.BuildInfo{Deps: []*debug.Module{{Path: gouriModulePath, Version: installed, Sum: "h1:module", Replace: &debug.Module{Path: "../fork"}}}}, DefaultGouriModuleVersion},
		{"unrelated main", &debug.BuildInfo{Main: debug.Module{Path: "example.org/tool", Version: "v1.0.0", Sum: "h1:other"}}, DefaultGouriModuleVersion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := projectModuleVersion(tc.info); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
