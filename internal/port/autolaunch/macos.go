// Copyright (c) 2022 zzzgydi
// SPDX-License-Identifier: MIT
//
// Translated from auto-launch 0.6.1, src/macos.rs.

package autolaunch

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// The values of the application come in argv and are never part of the source.
const (
	appleScriptEnable    = `tell application "System Events" to make login item at end with properties {name:(item 1 of argv), path:(item 2 of argv), hidden:((item 3 of argv) is "true")}`
	appleScriptDisable   = `tell application "System Events" to delete login item (item 1 of argv)`
	appleScriptIsEnabled = `tell application "System Events" to exists login item (item 1 of argv)`
)

// macOSName is app_name after AutoLaunch::new: a login item has the name of the file.
func (a *AutoLaunch) macOSName() string {
	if !a.AppleScript {
		return a.Name
	}
	name := strings.TrimSuffix(a.Path, ".app")
	return name[strings.LastIndexByte(name, '/')+1:]
}

func (a *AutoLaunch) launchAgentFile() (string, error) {
	home, err := a.home()
	return filepath.Join(home, "Library", "LaunchAgents", a.Name+".plist"), err
}

func (a *AutoLaunch) enableMacOS(s system) error {
	if !exists(a.Path) {
		return fmt.Errorf("app path doesn't exist: %s", a.Path)
	}
	if !strings.HasPrefix(a.Path, "/") {
		return fmt.Errorf("app path is not absolute: %s", a.Path)
	}
	if a.AppleScript {
		hidden := slices.Contains(a.Args, "--hidden") || slices.Contains(a.Args, "--minimized")
		return succeeded(s.appleScript(appleScriptEnable, a.macOSName(), a.Path, fmt.Sprint(hidden)))
	}
	file, err := a.launchAgentFile()
	if err != nil {
		return err
	}
	if dir := filepath.Dir(file); !exists(dir) {
		if err := os.Mkdir(dir, 0o777); err != nil {
			return ioError(err)
		}
	}
	return ioError(os.WriteFile(file, []byte(a.launchAgentPlist()), 0o666))
}

func (a *AutoLaunch) disableMacOS(s system) error {
	if a.AppleScript {
		return succeeded(s.appleScript(appleScriptDisable, a.macOSName()))
	}
	file, err := a.launchAgentFile()
	if err != nil {
		return err
	}
	return removeIfExists(file)
}

func (a *AutoLaunch) isEnabledMacOS(s system) (bool, error) {
	if a.AppleScript {
		if a.Version != V061 {
			// Earlier versions looked for a name in a comma-separated list.
			out, code, err := s.osascript("-e", `tell application "System Events" to get the name of every login item`)
			if err != nil || code != 0 {
				return false, err
			}
			for item := range strings.SplitSeq(out, ",") {
				if strings.TrimSpace(item) == a.macOSName() {
					return true, nil
				}
			}
			return false, nil
		}
		out, code, err := s.appleScript(appleScriptIsEnabled, a.macOSName())
		return err == nil && code == 0 && strings.TrimSpace(out) == "true", err
	}
	file, err := a.launchAgentFile()
	return err == nil && exists(file), err
}

func succeeded(_ string, code int, err error) error {
	if err == nil && code != 0 {
		return fmt.Errorf("Failed to execute apple script with status: %d", code) //nolint:staticcheck // the text of auto-launch
	}
	return err
}

func (s system) appleScript(script string, args ...string) (stdout string, code int, err error) {
	return s.osascript(append([]string{"-e", "on run argv\n" + script + "\nend run", "--"}, args...)...)
}

func osascript(args ...string) (stdout string, code int, err error) {
	out, err := exec.Command("osascript", args...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if code = exit.ExitCode(); code < 0 {
			code = 1 // a signal
		}
		return string(out), code, nil
	}
	return string(out), 0, ioError(err)
}

// escapePlist is for the text of an element.
var escapePlist = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func (a *AutoLaunch) launchAgentPlist() string {
	associated := "<key>AssociatedBundleIdentifiers</key>\n  <array></array>\n  "
	if a.Version.is05() {
		associated = ""
	}
	var args strings.Builder
	for _, arg := range append([]string{a.Path}, a.Args...) {
		args.WriteString("<string>" + escapePlist.Replace(arg) + "</string>")
	}
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n" +
		"<plist version=\"1.0\">\n  " +
		"<dict>\n  " +
		"<key>Label</key>\n  " +
		"<string>" + escapePlist.Replace(a.Name) + "</string>\n  " +
		associated +
		"<key>ProgramArguments</key>\n  " +
		"<array>" + args.String() + "</array>\n  " +
		"<key>RunAtLoad</key>\n  " +
		"<true/>\n  " +
		"</dict>\n" +
		"</plist>"
}
