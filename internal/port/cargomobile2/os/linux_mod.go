// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/linux/mod.rs.
// Note: upstream uses `sh -c "command -v {name}"`; here LinuxCommandPath passes
// args directly to `which` via util.Runner (no shell interpolation).

package osutil

import "github.com/choism4/gouri/internal/port/cargomobile2/util"

// LinuxConsts mirrors cargo_mobile2::os::linux::consts.
const (
	LinuxClang    = "clang"
	LinuxClangXX  = "clang++"
	LinuxAR       = "ar"
	LinuxLD       = "ld"
	LinuxReadelf  = "readelf"
	LinuxNDKStack = "ndk-stack"
)

// LinuxCommandPath mirrors src/os/linux/mod.rs::command_path without shell quoting.
func LinuxCommandPath(runner util.Runner, name string) (util.CommandOutput, error) {
	return util.RunCommand(runner, util.Command{Program: "which", Args: []string{name}})
}

// LinuxCodeCommand mirrors src/os/linux/mod.rs::code_command.
func LinuxCodeCommand() util.Command {
	return util.Command{Program: "code"}
}
