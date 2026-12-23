// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/windows/mod.rs.
// Native Registry / AssocQueryStringW / CommandLineToArgvW calls are omitted
// for Zero-Cgo cross-OS headless portability; pure helpers are testable anywhere.

package osutil

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// WindowsConsts mirrors cargo_mobile2::os::windows::consts.
const (
	WindowsClang    = "clang.cmd"
	WindowsClangXX  = "clang++.cmd"
	WindowsLD       = "ld.exe"
	WindowsAR       = "ar.exe"
	WindowsReadelf  = "readelf.exe"
	WindowsNDKStack = "ndk-stack.cmd"
)

// WindowsOpenFileWith mirrors src/os/windows/mod.rs::open_file_with.
// Registry fallback (SHRegGetPathW) is injected via fallbackAppPath so tests
// run headlessly without Win32 cgo calls.
func WindowsOpenFileWith(runner util.Runner, app, targetPath string, env map[string]string, lookPath func(string) (string, bool), fallbackAppPath func() (string, error)) error {
	if app != "Android Studio" {
		return fmt.Errorf("open_file_with on Windows is only implemented for Android Studio, got %q", app)
	}
	appPath := ""
	if lookPath != nil {
		if p, ok := lookPath("studio.cmd"); ok {
			appPath = p
		}
	}
	if appPath == "" && fallbackAppPath != nil {
		p, err := fallbackAppPath()
		if err != nil {
			return err
		}
		appPath = p
	}
	if appPath == "" {
		return fmt.Errorf("Android Studio executable not found")
	}
	if abs, err := filepath.Abs(targetPath); err == nil {
		targetPath = abs
	}
	_, err := util.RunCommand(runner, util.Command{
		Program: appPath,
		Args:    []string{targetPath},
		Env:     env,
		Detach:  true,
	})
	return err
}

// WindowsCommandPath mirrors src/os/windows/mod.rs::command_path using runner.
func WindowsCommandPath(runner util.Runner, name string) (util.CommandOutput, error) {
	return util.RunCommand(runner, util.Command{Program: "where.exe", Args: []string{name}})
}

// WindowsCodeCommand mirrors src/os/windows/mod.rs::code_command.
func WindowsCodeCommand() util.Command {
	return util.Command{Program: "code.cmd"}
}

// ReplaceWindowsCommandArg mirrors Application::replace_command_arg in src/os/windows/mod.rs:
// replaces %0 or %1 with arg1, drops %2..%9, and passes everything else through.
func ReplaceWindowsCommandArg(arg, arg1 string) string {
	var b strings.Builder
	isPercent := false
	for i := 0; i < len(arg); i++ {
		c := arg[i]
		if isPercent {
			if c == '0' || c == '1' {
				b.WriteString(arg1)
			} else if c >= '2' && c <= '9' {
				// dropped
			} else {
				b.WriteByte(c)
			}
			isPercent = false
			continue
		}
		if c == '%' {
			isPercent = true
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}
