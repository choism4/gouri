// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/linux/mod.rs.
// Note: upstream uses `sh -c "command -v {name}"`; here LinuxCommandPath uses
// `sh -c 'command -v "$1"' sh <name>` via util.Runner (no shell interpolation).

package osutil

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// LinuxConsts mirrors cargo_mobile2::os::linux::consts.
const (
	LinuxClang    = "clang"
	LinuxClangXX  = "clang++"
	LinuxAR       = "ar"
	LinuxLD       = "ld"
	LinuxReadelf  = "readelf"
	LinuxNDKStack = "ndk-stack"
)

// LinuxDetectEditorError mirrors src/os/linux/mod.rs::DetectEditorError.
type LinuxDetectEditorError struct {
	Msg string
	Err error
}

func (e *LinuxDetectEditorError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Msg, e.Err)
	}
	return e.Msg
}

func (e *LinuxDetectEditorError) Unwrap() error { return e.Err }

// LinuxApplication mirrors src/os/linux/mod.rs::Application.
type LinuxApplication struct {
	ExecCommand  string
	Icon         string
	XDGEntryPath string
}

// LinuxDetectEditor mirrors Application::detect_editor in src/os/linux/mod.rs.
func LinuxDetectEditor(runner util.Runner, envLookup func(string) (string, bool), home string) (LinuxApplication, error) {
	entry, ok := QueryMimeEntry(runner, "text/rust")
	if !ok {
		entry, ok = QueryMimeEntry(runner, "text/plain")
	}
	if !ok {
		return LinuxApplication{}, &LinuxDetectEditorError{Msg: `No default editor is set: xdg-mime queries for "text/rust" and "text/plain" both failed`}
	}
	for _, dir := range GetXDGDataDirs(envLookup, home) {
		appsDir := filepath.Join(dir, "applications")
		found, ok, err := FindEntryInDir(appsDir, entry)
		if err != nil || !ok {
			continue
		}
		parsed, err := ParseDesktopEntry(found)
		if err != nil {
			return LinuxApplication{}, &LinuxDetectEditorError{Msg: "Entry Parse Error: xdg-mime returned an entry that could not be parsed", Err: err}
		}
		execCmd, ok := parsed.AttrFirst("Desktop Entry", "Exec")
		if !ok {
			return LinuxApplication{}, &LinuxDetectEditorError{Msg: "Exec field on desktop entry was not found"}
		}
		icon, _ := parsed.AttrFirst("Desktop Entry", "Icon")
		return LinuxApplication{
			ExecCommand:  execCmd,
			Icon:         icon,
			XDGEntryPath: found,
		}, nil
	}
	return LinuxApplication{}, &LinuxDetectEditorError{Msg: "Entry Not Found: xdg-mime returned an entry name that could not be found"}
}

// OpenFile mirrors Application::open_file in src/os/linux/mod.rs.
func (a LinuxApplication) OpenFile(runner util.Runner, targetPath string) error {
	parts := ParseXDGCommand(a.ExecCommand, targetPath, a.Icon, a.XDGEntryPath)
	if len(parts) == 0 {
		return errors.New("Command parsing failed")
	}
	_, err := util.RunCommand(runner, util.Command{Program: parts[0], Args: parts[1:], Detach: true})
	return err
}

// LinuxOpenFileWith mirrors src/os/linux/mod.rs::open_file_with.
func LinuxOpenFileWith(runner util.Runner, envLookup func(string) (string, bool), home, app, targetPath string, env map[string]string) error {
	var parts []string
	for _, dir := range GetXDGDataDirs(envLookup, home) {
		appsDir := filepath.Join(dir, "applications")
		entry, entryPath, ok := FindEntryByAppName(appsDir, app)
		if !ok {
			continue
		}
		execCmd, ok := entry.AttrFirst("Desktop Entry", "Exec")
		if !ok {
			continue
		}
		icon, _ := entry.AttrFirst("Desktop Entry", "Icon")
		p := ParseXDGCommand(execCmd, targetPath, icon, entryPath)
		if len(p) > 0 {
			parts = p
			break
		}
	}
	if len(parts) == 0 {
		parts = []string{app}
	}
	_, err := util.RunCommand(runner, util.Command{
		Program: parts[0],
		Args:    parts[1:],
		Env:     env,
		Detach:  true,
	})
	return err
}

// LinuxCommandPath mirrors src/os/linux/mod.rs::command_path without shell interpolation.
func LinuxCommandPath(runner util.Runner, name string) (util.CommandOutput, error) {
	return util.RunCommand(runner, util.Command{Program: "sh", Args: []string{"-c", `command -v "$1"`, "sh", name}})
}

// LinuxCodeCommand mirrors src/os/linux/mod.rs::code_command.
func LinuxCodeCommand() util.Command {
	return util.Command{Program: "code"}
}
