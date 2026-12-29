// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/process.rs.
//
// Executable resolution and restart behavior (matching upstream +
// tauri-utils 2.10.4 platform/starting_binary.rs):
//   - Linux AppImage: when Env.AppImage is set, CurrentBinary returns that path
//     directly without reading StartupBinary().
//   - Startup path capture: StartupBinary() must be captured ONCE by the
//     platform layer before main (canonicalized even when symlinks are allowed,
//     checking original macOS ancestors for symlinks unless AllowSymlinkMacOS()
//     is true). Both success and failure are cached for the process lifetime.
//     If an updater deletes or replaces the executable on disk after startup,
//     Restart still attempts the original canonical pathname (and exits 0 if
//     spawn fails). A relative path returned by an adapter would depend on the
//     eventual working directory; platform adapters must return an absolute path.
//   - Arguments: ArgsOS[0] is skipped; ArgsOS[1:] are forwarded verbatim.
//   - macOS .app bundle: when currentBinary lives at <bundle>/Contents/MacOS/<bin>:
//     1. Since 2.12.2, first runs `/usr/bin/open -n <bundle> --args <args[1:]...>`
//        with stdin=/dev/null. Since 2.12.6, adds -g after -n. On success calls Exit(0).
//     2. Otherwise reads `<bundle>/Contents/Info.plist` using the shared
//        internal/port/plist reader (full-document validation for XML, binary
//        `bplist00`, and OpenStep ASCII, matching plist 1.10.0) for the
//        top-level `CFBundleExecutable` string; if present, spawns
//        `<bundle>/Contents/MacOS/<CFBundleExecutable>` (preserving spaces,
//        empty string, and Rust Path::join semantics) with
//        (since 2.12.2) stdin/stdout/stderr=/dev/null and process_group(0), and calls Exit(0)
//        even if Spawn fails (logging the error). Incomplete or malformed
//        plists are rejected as a whole and fall through to step 3.
//     3. If neither path exited, falls through to spawning currentBinary directly
//        with ArgsOS[1:], and calls Exit(0).

package tauri

import (
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"

	"github.com/choism4/gouri/internal/port/plist"
	"github.com/choism4/gouri/internal/port/semver"
)

// ErrSymlinkExecutableMacOS is returned on macOS when the startup executable path
// contains a symlink and AllowSymlinkMacOS is false.
var ErrSymlinkExecutableMacOS = errors.New("current executable path contains symlinks on macOS")

// Env mirrors the subset of tauri::Env consumed by src/process.rs.
type Env struct {
	ArgsOS            []string
	AppImage          *string
	TauriCrateVersion string // selects the restart behavior of an imported application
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

// ProcessSys abstracts OS startup executable capture, plist reads, spawning,
// and exit so tests run without restarting the host process.
type ProcessSys interface {
	OS() string // "linux", "darwin", "windows"
	// StartupBinary returns the canonicalized absolute executable path captured
	// ONCE at startup (caching both success and error), checking original macOS
	// ancestors for symlinks unless AllowSymlinkMacOS is true.
	StartupBinary() (string, error)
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
	return sys.StartupBinary()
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
			if restartMacOSApp(sys, exe, args, env.TauriCrateVersion) {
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
func restartMacOSApp(sys ProcessSys, currentBinary string, args []string, version string) bool {
	cleaned := path.Clean(currentBinary)
	macosDir := path.Dir(cleaned)
	if path.Base(macosDir) != "MacOS" {
		return false
	}
	contentsDir := path.Dir(macosDir)
	if path.Base(contentsDir) != "Contents" {
		return false
	}
	// 2.12.2 moved bundle restarts to LaunchServices and detached the
	// fallback process from the original app's streams and process group.
	v, err := semver.ParseVersion(version)
	detached := err != nil || v.Compare(semver.Version{Major: 2, Minor: 12, Patch: 2}) >= 0
	bundleRoot := path.Dir(contentsDir)
	if detached && bundleRoot != "" && bundleRoot != "." {
		openArgs := make([]string, 0, 4+len(args))
		openArgs = append(openArgs, "-n")
		if err != nil || v.Compare(semver.Version{Major: 2, Minor: 12, Patch: 6}) >= 0 {
			openArgs = append(openArgs, "-g")
		}
		openArgs = append(openArgs, bundleRoot, "--args")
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
				Path:            rustPathJoin(macosDir, binName),
				Args:            args,
				NullStdin:       detached,
				NullStdout:      detached,
				NullStderr:      detached,
				NewProcessGroup: detached,
			}); err != nil {
				slog.Error(fmt.Sprintf("tauri: failed to restart app: %v", err))
			}
			sys.Exit(0)
			return true
		}
	}
	return false
}

// rustPathJoin matches std::path::Path::join semantics: an absolute child
// replaces base; otherwise joins with a single '/' without stripping spaces.
func rustPathJoin(base, child string) string {
	if strings.HasPrefix(child, "/") {
		return child
	}
	if base == "" {
		return child
	}
	if strings.HasSuffix(base, "/") {
		return base + child
	}
	return base + "/" + child
}

// extractCFBundleExecutable validates the full property list via internal/port/plist
// and returns the top-level CFBundleExecutable string (including empty string,
// matching Rust plist::Value::as_string()). Any malformed plist, non-dict root,
// missing key, or non-string value returns ("", false).
func extractCFBundleExecutable(data []byte) (string, bool) {
	v, err := plist.ReadTopLevelString(data, "CFBundleExecutable")
	if err != nil {
		return "", false
	}
	return v, true
}
