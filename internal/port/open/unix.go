//go:build !windows && !(darwin && !ios)

// Copyright 2015 Sebastian Thiel
// SPDX-License-Identifier: MIT
//
// Translated from open 5.4.5, src/unix.rs.

package open

import "os/exec"

// desktopLaunchers is DESKTOP_LAUNCHERS. A program without separator gets ./ before a path that starts with a dash.
var desktopLaunchers = []struct {
	program   string
	args      []string
	separator bool
}{
	{program: "xdg-open"},
	{program: "gio", args: []string{"open"}},
	{program: "gnome-open"},
	{program: "kde-open6", separator: true},
	{program: "kde-open5", separator: true},
	{program: "kde-open", separator: true},
}

func optionSafePath(path string) string {
	if isUnixPath(path) {
		return "./" + path
	}
	return path
}

func commands(path string) []launcher {
	var all []launcher
	if isWSL() {
		all = append(all, wslCommand(path))
	}
	for _, l := range desktopLaunchers {
		args := append([]string(nil), l.args...)
		if l.separator {
			args = append(args, "--", path)
		} else {
			args = append(args, optionSafePath(path))
		}
		all = append(all, launcher{cmd: exec.Command(l.program, args...), retry: true})
	}
	return all
}

func withCommand(path, app string) *exec.Cmd { return exec.Command(app, path) }

func thatDetached(path string) error {
	return tryLaunchers(commands(path), statusWithTimeout(detachedFailureCheckTimeout))
}

func withDetached(path, app string) error { return spawnDetached(withCommand(path, app)) }
