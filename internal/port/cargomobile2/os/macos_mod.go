// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/macos/mod.rs.
// Native LaunchServices FFI (src/os/macos/ffi.rs) is retired for headless Zero-Cgo.

package osutil

import (
	"path"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// MacOSConsts mirrors cargo_mobile2::os::macos::consts.
const (
	MacOSClang    = "clang"
	MacOSClangXX  = "clang++"
	MacOSAR       = "ar"
	MacOSLD       = "ld"
	MacOSReadelf  = "readelf"
	MacOSNDKStack = "ndk-stack"
)

// MacOSCommandPath mirrors src/os/macos/mod.rs::command_path using runner.
func MacOSCommandPath(runner util.Runner, name string) (util.CommandOutput, error) {
	return util.RunCommand(runner, util.Command{Program: "command", Args: []string{"-v", name}})
}

// MacOSCodeCommand mirrors src/os/macos/mod.rs::code_command.
func MacOSCodeCommand() util.Command {
	return util.Command{Program: "code"}
}

// OpenInXcode mirrors src/os/macos/mod.rs::open_in_xcode using runner (detached).
func OpenInXcode(runner util.Runner, path string) error {
	_, err := util.RunCommand(runner, util.Command{Program: "xed", Args: []string{path}, Detach: true})
	return err
}

// MacOSOpenFileWith mirrors src/os/macos/mod.rs::open_file_with using runner.
// Uses POSIX forward-slash path rules regardless of host OS.
func MacOSOpenFileWith(runner util.Runner, app, targetPath string, env map[string]string, xcodeDeveloperDir string) error {
	if app == "Xcode" && xcodeDeveloperDir != "" {
		appDir := path.Dir(path.Dir(xcodeDeveloperDir))
		if path.Ext(appDir) == ".app" {
			app = appDir
		}
	}
	_, err := util.RunCommand(runner, util.Command{
		Program: "open",
		Args:    []string{"-a", app, targetPath},
		Env:     env,
		Detach:  true,
	})
	return err
}
