//go:build darwin && !ios

// Copyright 2015 Sebastian Thiel
// SPDX-License-Identifier: MIT
//
// Translated from open 5.4.5, src/macos.rs.

package open

import "os/exec"

func commands(path string) []launcher {
	return []launcher{{cmd: exec.Command("/usr/bin/open", "--", path)}}
}

func withCommand(path, app string) *exec.Cmd {
	return exec.Command("/usr/bin/open", "-a", app, "--", path)
}

func thatDetached(path string) error { return tryLaunchers(commands(path), status) }

func withDetached(path, app string) error {
	return tryLaunchers([]launcher{{cmd: withCommand(path, app)}}, status)
}
