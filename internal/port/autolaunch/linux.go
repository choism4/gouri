// Copyright (c) 2022 zzzgydi
// SPDX-License-Identifier: MIT
//
// Translated from auto-launch 0.6.1, src/linux.rs.

package autolaunch

import (
	"os"
	"path/filepath"
	"strings"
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
	file, err := a.xdgDesktopFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return ioError(err)
	}
	return ioError(os.WriteFile(file, []byte(a.xdgAutostartData()), 0o666))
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
	return ioError(os.Remove(file))
}

func (a *AutoLaunch) xdgAutostartData() string {
	args := make([]string, len(a.Args))
	for i, arg := range a.Args {
		args[i] = quoteXDGExecArgument(arg)
	}
	return "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Version=1.0\n" +
		"Name=" + a.Name + "\n" +
		"Comment=" + a.Name + " startup script\n" +
		"Exec=" + quoteXDGExecArgument(a.Path) + " " + strings.Join(args, " ") + "\n" +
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
