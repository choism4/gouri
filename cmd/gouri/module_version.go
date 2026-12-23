package main

import (
	"debug/buildinfo"
	"fmt"
	"io"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/migrate"
)

const gouriModulePath = "github.com/choism4/gouri"

// oldestAdvisedGouri is the first Gouri version an application should be built
// with. A newer gouri command does not raise the version in go.mod.
const oldestAdvisedGouri = "v0.5.0"

// warnOldGouri warns when the program was built with a Gouri library before
// oldestAdvisedGouri. It reads the version from the program itself, as
// `go version -m` does, so replace directives, go.work, vendoring and versions
// raised by other modules are already taken into account.
func warnOldGouri(binPath string, stderr io.Writer) {
	info, err := buildinfo.ReadFile(binPath)
	if err != nil {
		return
	}
	if msg := oldGouriWarning(info.Deps); msg != "" {
		fmt.Fprint(stderr, msg)
	}
}

func oldGouriWarning(deps []*debug.Module) string {
	for _, dep := range deps {
		if dep.Path != gouriModulePath {
			continue
		}
		used, todo := dep.Version, fmt.Sprintf("Run this in the project folder, then build again:\n    go get %s@%s", gouriModulePath, migrate.DefaultGouriModuleVersion)
		if r := dep.Replace; r != nil {
			if r.Path != gouriModulePath {
				return "" // a local folder or a fork: its version says nothing
			}
			used, todo = r.Version, fmt.Sprintf("A replace line in go.mod or go.work selects this version. Remove it or raise it to %s, then build again.", migrate.DefaultGouriModuleVersion)
		}
		if !versionBefore(used, oldestAdvisedGouri) {
			return ""
		}
		return fmt.Sprintf("gouri: warning: this application was built with the Gouri library %s. Versions before %s have known security problems, and a newer gouri command does not change the version in go.mod.\n  %s\n  Read the changelog of %s first: applications have to change something.\n",
			used, oldestAdvisedGouri, todo, oldestAdvisedGouri)
	}
	return ""
}

// versionBefore reports whether v is an older version than release, which has
// no pre-release part. Pseudo-versions are pre-releases of the version after
// their base. A v that is no version, such as "(devel)", is not older.
func versionBefore(v, release string) bool {
	core, pre, ok := splitVersion(v)
	want, _, _ := splitVersion(release)
	if !ok {
		return false
	}
	for i := range core {
		if core[i] != want[i] {
			return core[i] < want[i]
		}
	}
	return pre
}

func splitVersion(v string) (core [3]int, pre, ok bool) {
	v, ok = strings.CutPrefix(v, "v")
	if !ok {
		return core, false, false
	}
	v, _, _ = strings.Cut(v, "+")
	v, _, pre = strings.Cut(v, "-")
	parts := strings.Split(v, ".")
	if len(parts) != len(core) {
		return core, false, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return core, false, false
		}
		core[i] = n
	}
	return core, pre, true
}
