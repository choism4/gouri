// Copyright (c) 2022 zzzgydi
// SPDX-License-Identifier: MIT
//
// Translated from auto-launch 0.6.1, src/linux.rs.

package autolaunch

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (a *AutoLaunch) xdgDesktopFile() (string, error) {
	home, err := a.home()
	return filepath.Join(home, ".config", "autostart", a.Name+".desktop"), err
}

func (a *AutoLaunch) enableXDGAutostart() error {
	home, err := a.home()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".config", "autostart")
	if !exists(dir) {
		mkdir := os.MkdirAll
		if a.Version.is05() {
			mkdir = os.Mkdir
		}
		if err := mkdir(dir, 0o777); err != nil {
			return ioError(err)
		}
	}
	return ioError(os.WriteFile(filepath.Join(dir, a.Name+".desktop"), []byte(a.xdgAutostartData()), 0o666))
}

func (a *AutoLaunch) disableXDGAutostart() error {
	file, err := a.xdgDesktopFile()
	if err != nil {
		return err
	}
	return removeIfExists(file)
}

func removeIfExists(file string) error {
	if !exists(file) {
		return nil
	}
	// Rust remove_file cannot remove a directory in place of the entry.
	return ioError(syscall.Unlink(file))
}

func (a *AutoLaunch) xdgAutostartData() string {
	comment := a.Name + " startup script"
	if a.Version.is05() {
		comment = a.Name + "startup script"
	}
	// Older releases joined arguments literally. Keep each argument on
	// the Exec line even for a project with a multiline value.
	argument := func(value string) string {
		if a.Version == V061 || strings.ContainsAny(value, "\r\n") {
			return quoteXDGExecArgument(value)
		}
		return value
	}
	args := make([]string, len(a.Args))
	for i, arg := range a.Args {
		args[i] = argument(arg)
	}
	return "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Version=1.0\n" +
		"Name=" + a.Name + "\n" +
		"Comment=" + comment + "\n" +
		"Exec=" + argument(a.Path) + " " + strings.Join(args, " ") + "\n" +
		"StartupNotify=false\n" +
		"Terminal=false"
}

var xdgEscape = strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, "\n", `\n`, "\t", `\t`, "\r", `\r`, `%`, `%%`)

// quoteXDGExecArgument escapes for two layers: strings of a desktop entry are decoded before the arguments of Exec.
func quoteXDGExecArgument(arg string) string {
	if arg != "" && !strings.ContainsAny(arg, " \t\n\r\"'\\><~|&;$*?#()`") {
		return strings.ReplaceAll(arg, "%", "%%")
	}
	return `"` + xdgEscape.Replace(arg) + `"`
}
