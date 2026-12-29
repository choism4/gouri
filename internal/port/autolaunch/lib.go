// Copyright (c) 2022 zzzgydi
// SPDX-License-Identifier: MIT
//
// Translated from auto-launch 0.6.1, src/lib.rs.

// Package autolaunch translates auto-launch 0.6.1: programs that start when the person logs in. It has what
// tauri-plugin-autostart uses, so neither systemd nor SMAppService.
package autolaunch

import (
	"errors"
	"runtime"

	"github.com/choism4/gouri/internal/port/rustio"
)

// Version selects the behavior of auto-launch for a migrated plugin.
// 2.6 still uses 0.5 but treats a missing entry on disable as success.
type Version uint8

const (
	V061 Version = iota
	V060
	V05
	V05IgnoreMissing
)

func (v Version) is05() bool { return v == V05 || v == V05IgnoreMissing }

// AutoLaunch is AutoLaunch. Path is absolute. AppleScript is MacOSLaunchMode::AppleScript instead of LaunchAgent.
type AutoLaunch struct {
	Version     Version
	Name, Path  string
	Args        []string
	AppleScript bool
	Home        func() (string, error) // the home folder of the person

	sys system
}

// system is what a test replaces.
type system struct {
	goos      string
	osascript func(args ...string) (stdout string, code int, err error)
	registry  registry
}

func (a *AutoLaunch) system() system {
	if a.sys.goos == "" {
		return system{runtime.GOOS, osascript, nativeRegistry(a.Version)}
	}
	return a.sys
}

var errUnsupported = errors.New("Unsupported target os") //nolint:staticcheck // the text of auto-launch

// Enable starts the program at each login.
func (a *AutoLaunch) Enable() error {
	switch s := a.system(); s.goos {
	case "darwin":
		return a.enableMacOS(s)
	case "linux":
		return a.enableXDGAutostart()
	case "windows":
		return a.enableWindows(s.registry)
	}
	return errUnsupported
}

// Disable undoes Enable. Windows plugins before 2.6 report missing entries.
func (a *AutoLaunch) Disable() error {
	switch s := a.system(); s.goos {
	case "darwin":
		return a.disableMacOS(s)
	case "linux":
		return a.disableXDGAutostart()
	case "windows":
		return a.disableWindows(s.registry)
	}
	return errUnsupported
}

func (a *AutoLaunch) IsEnabled() (bool, error) {
	switch s := a.system(); s.goos {
	case "darwin":
		return a.isEnabledMacOS(s)
	case "linux":
		file, err := a.xdgDesktopFile()
		return err == nil && exists(file), err
	case "windows":
		return a.isEnabledWindows(s.registry)
	}
	return false, errUnsupported
}

func (a *AutoLaunch) home() (string, error) {
	home, err := a.Home()
	if err != nil || home == "" {
		return "", errors.New("Failed to find home directory") //nolint:staticcheck // the text of auto-launch
	}
	return home, nil
}

func ioError(err error) error {
	if err == nil {
		return nil
	}
	return rustio.Error(err)
}
