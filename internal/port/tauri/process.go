// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/process.rs.
//
// Executable resolution and restart behavior (matching upstream + tauri-utils::platform::current_exe):
//   - Linux AppImage: when Env.AppImage is set, CurrentBinary returns that path
//     directly without calling CurrentExe().
//   - Symlinks on macOS: unless AllowSymlinkMacOS is true, CurrentBinary refuses
//     an executable path containing symlinks (matching tauri's default security
//     policy against symlink hijacking on macOS).
//   - Changed or deleted executable: CurrentExe errors propagate to callers of
//     CurrentBinary; in Restart, a failure in CurrentBinary skips spawning and
//     still calls Exit(0). On Linux, a trailing " (deleted)" suffix returned by
//     /proc/self/exe is forwarded verbatim to Spawn just as std::env::current_exe
//     does unless the caller replaced the file at the same path.
//   - Arguments: ArgsOS[0] is skipped; ArgsOS[1:] are forwarded verbatim.
//   - macOS .app bundle: when currentBinary lives at <bundle>/Contents/MacOS/<bin>:
//     1. First runs `/usr/bin/open -n -g <bundle> --args <args[1:]...>` with
//        stdin=/dev/null; if exit status is 0, calls Exit(0).
//     2. Otherwise reads `<bundle>/Contents/Info.plist` for `CFBundleExecutable`;
//        if found, spawns `<bundle>/Contents/MacOS/<CFBundleExecutable>` with
//        stdin/stdout/stderr=/dev/null and process_group(0), and calls Exit(0)
//        even if Spawn fails (logging the error).
//     3. If neither path exited, falls through to spawning currentBinary directly
//        with ArgsOS[1:], and calls Exit(0).

package tauri

import (
	"errors"
	"fmt"
	"log/slog"
	"path"
	"regexp"
	"strings"
)

// ErrSymlinkExecutableMacOS is returned on macOS when the current executable path
// contains a symlink and AllowSymlinkMacOS is false.
var ErrSymlinkExecutableMacOS = errors.New("current executable path contains symlinks on macOS")

// Env mirrors the subset of tauri::Env consumed by src/process.rs.
type Env struct {
	ArgsOS   []string
	AppImage *string
}

// SpawnSpec describes a child process launch requested by Restart.
type SpawnSpec struct {
	Path            string
	Args            []string
	NullStdin       bool
	NullStdout      bool
	NullStderr      bool
	NewProcessGroup bool
}

// ProcessSys abstracts OS executable lookup, plist reads, spawning, and exit
// so tests run without restarting the host process.
type ProcessSys interface {
	OS() string // "linux", "darwin", "windows"
	AllowSymlinkMacOS() bool
	CurrentExe() (string, error)
	HasSymlinkComponent(p string) (bool, error)
	ReadFile(p string) ([]byte, error)
	RunOutput(spec SpawnSpec) (stderr []byte, exitCode int, err error)
	Spawn(spec SpawnSpec) error
	Exit(code int)
}

// CurrentBinary mirrors process::current_binary (src/process.rs:48-56).
func CurrentBinary(sys ProcessSys, env Env) (string, error) {
	if sys.OS() == "linux" && env.AppImage != nil {
		return *env.AppImage, nil
	}
	exe, err := sys.CurrentExe()
	if err != nil {
		return "", err
	}
	if sys.OS() == "darwin" && !sys.AllowSymlinkMacOS() {
		hasSym, err := sys.HasSymlinkComponent(exe)
		if err != nil {
			return "", err
		}
		if hasSym {
			return "", ErrSymlinkExecutableMacOS
		}
	}
	return exe, nil
}

// Restart mirrors process::restart (src/process.rs:74-89).
func Restart(sys ProcessSys, env Env) {
	var args []string
	if len(env.ArgsOS) > 1 {
		args = env.ArgsOS[1:]
	}
	exe, err := CurrentBinary(sys, env)
	if err == nil {
		if sys.OS() == "darwin" {
			if restartMacOSApp(sys, exe, args) {
				return
			}
		}
		if err := sys.Spawn(SpawnSpec{
			Path: exe,
			Args: args,
		}); err != nil {
			slog.Error(fmt.Sprintf("tauri: failed to restart app: %v", err))
		}
	}
	sys.Exit(0)
}

// restartMacOSApp mirrors process::restart_macos_app (src/process.rs:92-159).
// Returns true when Exit(0) was already invoked (LaunchServices succeeded or
// Info.plist CFBundleExecutable fallback ran).
func restartMacOSApp(sys ProcessSys, currentBinary string, args []string) bool {
	cleaned := path.Clean(currentBinary)
	macosDir := path.Dir(cleaned)
	if path.Base(macosDir) != "MacOS" {
		return false
	}
	contentsDir := path.Dir(macosDir)
	if path.Base(contentsDir) != "Contents" {
		return false
	}
	bundleRoot := path.Dir(contentsDir)
	if bundleRoot != "" && bundleRoot != "." {
		openArgs := make([]string, 0, 4+len(args))
		openArgs = append(openArgs, "-n", "-g", bundleRoot, "--args")
		openArgs = append(openArgs, args...)
		stderr, code, err := sys.RunOutput(SpawnSpec{
			Path:      "/usr/bin/open",
			Args:      openArgs,
			NullStdin: true,
		})
		if err == nil && code == 0 {
			sys.Exit(0)
			return true
		}
		if err != nil {
			slog.Error(fmt.Sprintf("tauri: failed to restart app with LaunchServices: %v", err))
		} else {
			slog.Error(fmt.Sprintf("tauri: failed to restart app with LaunchServices (exit status: %d): %s", code, strings.TrimSpace(string(stderr))))
		}
	}

	plistBytes, err := sys.ReadFile(path.Join(contentsDir, "Info.plist"))
	if err == nil {
		if binName, ok := extractCFBundleExecutable(plistBytes); ok {
			if err := sys.Spawn(SpawnSpec{
				Path:            path.Join(macosDir, binName),
				Args:            args,
				NullStdin:       true,
				NullStdout:      true,
				NullStderr:      true,
				NewProcessGroup: true,
			}); err != nil {
				slog.Error(fmt.Sprintf("tauri: failed to restart app: %v", err))
			}
			sys.Exit(0)
			return true
		}
	}
	return false
}

var cfBundleExecRe = regexp.MustCompile(`<key>\s*CFBundleExecutable\s*</key>\s*<string>\s*([^<]+?)\s*</string>`)

func extractCFBundleExecutable(plist []byte) (string, bool) {
	m := cfBundleExecRe.FindSubmatch(plist)
	if len(m) < 2 {
		return "", false
	}
	name := strings.TrimSpace(string(m[1]))
	if name == "" {
		return "", false
	}
	return name, true
}
