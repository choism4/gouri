// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/updater.rs: the parts of the installers that need no system,
// so that every system can test them. The checks of the formats are those of infer 0.22.0.

package tauripluginupdater

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/rustpath"
)

func isExe(b []byte) bool { return bytes.HasPrefix(b, []byte("MZ")) }
func isMsi(b []byte) bool { return bytes.HasPrefix(b, []byte("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1")) }
func isGz(b []byte) bool  { return bytes.HasPrefix(b, []byte("\x1F\x8B\x08")) }
func isElf(b []byte) bool { return len(b) > 52 && bytes.HasPrefix(b, []byte("\x7FELF")) }
func isDeb(b []byte) bool { return bytes.HasPrefix(b, []byte("!<arch>\ndebian-binary")) }
func isRpm(b []byte) bool { return len(b) > 96 && bytes.HasPrefix(b, []byte("\xED\xAB\xEE\xDB")) }
func isZip(b []byte) bool {
	for _, magic := range []string{"PK\x03\x04", "PK\x05\x06", "PK\x07\x08", "PK00PK\x03\x04"} { // the last one is of winzip
		if bytes.HasPrefix(b, []byte(magic)) {
			return true
		}
	}
	return false
}

// extractPathFromExecutable is extract_path_from_executable. A path of macOS or Windows is that of the system it
// runs on.
func extractPathFromExecutable(executablePath, goos string) (string, error) {
	system := rustpath.Unix
	if goos == "windows" {
		system = rustpath.Windows
	}
	// Return the path of the current executable by default
	// Example C:\Program Files\My App\
	path, ok := system.Parent(executablePath)
	if !ok {
		return "", ErrFailedToDetermineExtractPath
	}
	// MacOS example binary is in /Applications/TestApp.app/Contents/MacOS/myApp
	// We need to get /Applications/<app>.app
	if goos == "darwin" && strings.Contains(path, "Contents/MacOS") {
		for range 2 {
			if path, ok = system.Parent(path); !ok {
				return "", ErrFailedToDetermineExtractPath
			}
		}
	}
	return path, nil
}

// windowsParameters is updater_parameters. msi is the path of a package for msiexec, or empty for an installer
// of NSIS. currentExeArgs starts with the program.
func (c *updaterContext) windowsParameters(msi string) string {
	var mode WindowsUpdateInstallMode
	var own []string
	if w := c.config.Windows; w != nil {
		mode, own = w.InstallMode, w.InstallerArgs
	}
	var current []string
	if len(c.currentExeArgs) > 0 {
		current = c.currentExeArgs[1:]
	}
	var args []string
	if msi == "" {
		args = append(mode.nsisArgs(), "/UPDATE")
		if c.restartAfterInstall {
			args = append(append(args, mode.nsisRestartAfterInstallArgs()...), "/ARGS")
			for _, arg := range current {
				args = append(args, escapeNsisCurrentExeArg(arg))
			}
		}
		return strings.Join(append(args, own...), " ")
	}
	args = append([]string{"/i", `"` + msi + `"`}, mode.msiexecArgs()...)
	args = append(append(args, "/promptrestart"), own...)
	if c.restartAfterInstall {
		escaped := make([]string, len(current))
		for i, arg := range current {
			escaped[i] = escapeMsiPropertyArg(arg)
		}
		args = append(append(args, mode.msiRestartAfterInstallArgs()...), `LAUNCHAPPARGS="`+strings.Join(escaped, " ")+`"`)
	}
	return strings.Join(args, " ")
}

// escapeNsisCurrentExeArg is escape_nsis_current_exe_arg: compared to std it additionally quotes `/`, so that
// NSIS won't take it for the beginning of an argument of its own.
func escapeNsisCurrentExeArg(arg string) string {
	var b strings.Builder
	quote := arg == "" || strings.ContainsAny(arg, " \t/")
	if quote {
		b.WriteByte('"')
	}
	backslashes := 0
	for i := 0; i < len(arg); i++ {
		switch arg[i] {
		case '\\':
			backslashes++
		case '"':
			// Add n+1 backslashes to total 2n+1 before internal '"'.
			b.WriteString(strings.Repeat(`\`, backslashes+1))
			backslashes = 0
		default:
			backslashes = 0
		}
		b.WriteByte(arg[i])
	}
	if quote {
		// Add n backslashes to total 2n before ending '"'.
		b.WriteString(strings.Repeat(`\`, backslashes) + `"`)
	}
	return b.String()
}

// escapeMsiPropertyArg is escape_msi_property_arg.
func escapeMsiPropertyArg(arg string) string {
	// Otherwise this argument will get lost in ShellExecute
	if arg == "" {
		return `""""`
	}
	if !strings.ContainsAny(arg, ` "`) {
		return arg
	}
	arg = strings.ReplaceAll(arg, `"`, `""""`)
	if strings.HasPrefix(arg, "-") {
		if name, value, ok := strings.Cut(arg, "="); ok {
			return name + `=""` + value + `""`
		}
	}
	return `""` + arg + `""`
}

// replaceBundle is replace_bundle.
func replaceBundle(target, staged, backup string) error {
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(staged, target); err != nil {
		// Best effort: the error worth reporting is the one from the failed move.
		_ = os.Rename(backup, target)
		return err
	}
	return nil
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

// keepBackupIfNotRestored is keep_backup_if_not_restored: after an install that failed, it says where the
// previous app is if it is not in its place. backup is in a directory that the caller removes, unless the backup
// is still there.
func keepBackupIfNotRestored(target, backup string, fallbackDir string) (string, bool) {
	if exists(target) || !exists(backup) {
		return "", false
	}
	extension := filepath.Ext(target)
	name := strings.TrimSuffix(filepath.Base(target), extension) + " (previous version)" + extension
	for _, dir := range []string{filepath.Dir(target), fallbackDir} {
		// Rename replaces an empty directory, so never move onto anything already there
		if kept := filepath.Join(dir, name); dir != "" && !exists(kept) && os.Rename(backup, kept) == nil {
			return kept, true
		}
	}
	return backup, true
}

func shQuote(path string) string { return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'" }

func applescriptString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

const swapBundleJXA = `function run(argv) {
  ObjC.import("stdio");
  return $.renamex_np(argv[0], argv[1], 2) === 0 ? "swapped" : "failed";
}`

// privilegedInstallCommand is privileged_install_command: the command of a shell that swaps the bundles, or
// moves them where the file system cannot swap. The current app is only deleted once the new one is in place.
func privilegedInstallCommand(target, staged, backup string) string {
	return strings.NewReplacer("{swap}", shQuote(swapBundleJXA), "{target}", shQuote(target), "{staged}", shQuote(staged), "{backup}", shQuote(backup)).Replace(
		`case "$(/usr/bin/osascript -l JavaScript -e {swap} {staged} {target} 2>/dev/null)" in swapped) rm -rf {staged};; failed) mv -f {target} {backup} && { mv -f {staged} {target} || { mv -f {backup} {target}; exit 1; }; } && rm -rf {backup};; *) exit 1;; esac`)
}
