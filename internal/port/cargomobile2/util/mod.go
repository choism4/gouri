// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/mod.rs.
//
// Explicitly retired (Rust-only; Go toolchain/SDK equivalents belong in M2/M3):
//   - rustup_add (invokes `rustup target add`)
//   - host_target_triple (invokes `rustc --verbose --version`)
//   - RustVersion, RustVersionFlavor, RustVersionDetails, RustVersionError
//     (invokes `rustc --version` and checks 1.49.0 iOS linking bug)
//
// Not translated here (platform launchers live in os/ or require M2/M3 configs):
//   - open_in_editor (wired via os/ package)
//   - gradlew (helper GradlewCommand takes projectDir + explicit env + Runner)

package util

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// ListDisplay mirrors cargo_mobile2::util::list_display.
func ListDisplay(list []string) string {
	switch len(list) {
	case 0:
		return ""
	case 1:
		return list[0]
	case 2:
		return list[0] + " and " + list[1]
	default:
		var b strings.Builder
		for i, item := range list {
			if i+1 == len(list) {
				b.WriteString("and ")
				b.WriteString(item)
			} else {
				b.WriteString(item)
				b.WriteString(", ")
			}
		}
		return b.String()
	}
}

// ReverseDomain mirrors cargo_mobile2::util::reverse_domain.
func ReverseDomain(domain string) string {
	parts := strings.Split(domain, ".")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".")
}

// VersionTripleError mirrors cargo_mobile2::util::VersionTripleError.
type VersionTripleError struct {
	Version string
	Part    string
	Err     error
}

func (e *VersionTripleError) Error() string {
	if e.Part == "" {
		return fmt.Sprintf("Failed to parse version string %q: string must be in format <major>[.minor][.patch]", e.Version)
	}
	return fmt.Sprintf("Failed to parse %s version from %q: %v", e.Part, e.Version, e.Err)
}

// VersionTriple mirrors cargo_mobile2::util::VersionTriple.
type VersionTriple struct {
	Major uint32
	Minor uint32
	Patch uint32
}

func (v VersionTriple) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// parseUint32Strict mirrors Rust's u32::from_str (accepts optional leading '+').
func parseUint32Strict(s string) (uint32, error) {
	if s == "" {
		return 0, fmt.Errorf("cannot parse integer from empty string")
	}
	digits := s
	if digits[0] == '+' {
		digits = digits[1:]
		if digits == "" {
			return 0, fmt.Errorf("invalid digit found in string")
		}
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, fmt.Errorf("invalid digit found in string")
		}
	}
	n, err := strconv.ParseUint(digits, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("number too large to fit in target type")
	}
	return uint32(n), nil
}

// ParseVersionTriple mirrors VersionTriple::from_str.
func ParseVersionTriple(v string) (VersionTriple, error) {
	parts := strings.Split(v, ".")
	switch len(parts) {
	case 1:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "major", Err: err}
		}
		return VersionTriple{Major: major}, nil
	case 2:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "major", Err: err}
		}
		minor, err := parseUint32Strict(parts[1])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "minor", Err: err}
		}
		return VersionTriple{Major: major, Minor: minor}, nil
	case 3:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "major", Err: err}
		}
		minor, err := parseUint32Strict(parts[1])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "minor", Err: err}
		}
		patch, err := parseUint32Strict(parts[2])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "patch", Err: err}
		}
		return VersionTriple{Major: major, Minor: minor, Patch: patch}, nil
	default:
		return VersionTriple{}, &VersionTripleError{Version: v}
	}
}

// VersionDoubleError mirrors cargo_mobile2::util::VersionDoubleError.
type VersionDoubleError struct {
	Version string
	Part    string
	Err     error
}

func (e *VersionDoubleError) Error() string {
	if e.Part == "" {
		return fmt.Sprintf("Failed to parse version string %q: string must be in format <major>[.minor]", e.Version)
	}
	return fmt.Sprintf("Failed to parse %s version from %q: %v", e.Part, e.Version, e.Err)
}

// VersionDouble mirrors cargo_mobile2::util::VersionDouble.
type VersionDouble struct {
	Major uint32
	Minor uint32
}

func (v VersionDouble) String() string {
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

// ParseVersionDouble mirrors VersionDouble::from_str.
func ParseVersionDouble(v string) (VersionDouble, error) {
	parts := strings.Split(v, ".")
	switch len(parts) {
	case 1:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionDouble{}, &VersionDoubleError{Version: v, Part: "major", Err: err}
		}
		return VersionDouble{Major: major}, nil
	case 2:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionDouble{}, &VersionDoubleError{Version: v, Part: "major", Err: err}
		}
		minor, err := parseUint32Strict(parts[1])
		if err != nil {
			return VersionDouble{}, &VersionDoubleError{Version: v, Part: "minor", Err: err}
		}
		return VersionDouble{Major: major, Minor: minor}, nil
	default:
		return VersionDouble{}, &VersionDoubleError{Version: v}
	}
}

// Pod mirrors cargo_mobile2::util::Pod.
type Pod struct {
	Name    string  `json:"name"`
	Version *string `json:"version"`
}

// PrependToPathForOS mirrors cargo_mobile2::util::prepend_to_path (using ':' on
// Unix and ';' on Windows). Note: upstream util::prepend_to_path always uses ':'.
func PrependToPath(path, basePath string) string {
	return path + ":" + basePath
}

// RunAndSearchError mirrors cargo_mobile2::util::RunAndSearchError.
type RunAndSearchError struct {
	Command string
	Output  string
	Err     error
}

func (e *RunAndSearchError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("failed to run command %s: %v", e.Command, e.Err)
	}
	return fmt.Sprintf("%q output failed to match regex: %q", e.Command, e.Output)
}

func (e *RunAndSearchError) Unwrap() error { return e.Err }

// RunAndSearch mirrors cargo_mobile2::util::run_and_search using Runner.
func RunAndSearch[T any](runner Runner, cmd Command, re *regexp.Regexp, fn func(output string, caps []string) (T, error)) (T, error) {
	var zero T
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := RunCommand(runner, cmd)
	if err != nil {
		return zero, &RunAndSearchError{Command: cmdStr, Err: err}
	}
	text := string(out.Stdout)
	caps := re.FindStringSubmatch(text)
	if caps == nil {
		return zero, &RunAndSearchError{Command: cmdStr, Output: text}
	}
	return fn(text, caps)
}

// LookPath resolves name on PATH using os/exec.LookPath (no `which` binary required).
func LookPath(name string) (string, bool) {
	p, err := exec.LookPath(name)
	return p, err == nil
}

// CommandPresent mirrors cargo_mobile2::util::command_present using Runner:
//   - darwin: `command -v <name>` (InheritStdio, matching src/os/macos/mod.rs)
//   - windows: `where.exe <name>` (matching src/os/windows/mod.rs)
//   - linux/other: `sh -c 'command -v "$1"' sh <name>` (avoids shell
//     interpolation of name; falls back to exec.LookPath if `sh` is missing on a
//     minimal Linux host)
//
// When runner is nil, uses os/exec.LookPath.
func CommandPresent(runner Runner, name, goos string) bool {
	if runner == nil {
		_, ok := LookPath(name)
		return ok
	}
	var cmd Command
	switch goos {
	case "darwin":
		cmd = Command{Program: "command", Args: []string{"-v", name}, InheritStdio: true}
	case "windows":
		cmd = Command{Program: "where.exe", Args: []string{name}}
	default:
		cmd = Command{Program: "sh", Args: []string{"-c", `command -v "$1"`, "sh", name}}
	}
	_, err := RunCommand(runner, cmd)
	if err == nil {
		return true
	}
	if goos != "darwin" && goos != "windows" && (os.IsNotExist(err) || errors.Is(err, exec.ErrNotFound)) {
		_, ok := LookPath(name)
		return ok
	}
	return false
}

// OpenInEditor mirrors cargo_mobile2::util::open_in_editor using an injectable
// platform opener (os/macos, os/linux, or os/windows).
func OpenInEditor(path string, openFn func(string) error) error {
	if openFn == nil {
		return fmt.Errorf("no editor opener configured for %q", path)
	}
	return openFn(path)
}

// CaptureGroupError mirrors cargo_mobile2::util::CaptureGroupError.
type CaptureGroupError struct {
	Group  string
	String string
}

func (e *CaptureGroupError) Error() string {
	return fmt.Sprintf("Capture group %q missing from string %q", e.Group, e.String)
}

// GetStringForGroup mirrors cargo_mobile2::util::get_string_for_group.
func GetStringForGroup(re *regexp.Regexp, caps []string, group, text string) (string, error) {
	idx := re.SubexpIndex(group)
	if idx < 0 || idx >= len(caps) {
		return "", &CaptureGroupError{Group: group, String: text}
	}
	return caps[idx], nil
}

// InstalledCommitMsgError mirrors cargo_mobile2::util::InstalledCommitMsgError.
type InstalledCommitMsgError struct {
	Path string
	Err  error
}

func (e *InstalledCommitMsgError) Error() string {
	if e.Path == "" {
		return e.Err.Error()
	}
	return fmt.Sprintf("Failed to read version info from %q: %v", e.Path, e.Err)
}

func (e *InstalledCommitMsgError) Unwrap() error { return e.Err }

// InstalledCommitMsg mirrors cargo_mobile2::util::installed_commit_msg.
func InstalledCommitMsg() (*string, error) {
	dir, err := InstallDir()
	if err != nil {
		return nil, &InstalledCommitMsgError{Err: err}
	}
	return InstalledCommitMsgIn(dir)
}

// InstalledCommitMsgIn reads the commit marker from an explicit install dir.
func InstalledCommitMsgIn(installDir string) (*string, error) {
	p := filepath.Join(installDir, "commit")
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return nil, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, &InstalledCommitMsgError{Path: p, Err: err}
	}
	s := string(b)
	return &s, nil
}

// FormatCommitMsg mirrors cargo_mobile2::util::format_commit_msg.
func FormatCommitMsg(msg string) string {
	return fmt.Sprintf("Contains commits up to %q", msg)
}

// UnwrapEither mirrors cargo_mobile2::util::unwrap_either.
func UnwrapEither[T any](val T, err T, isErr bool) T {
	if isErr {
		return err
	}
	return val
}

// WithWorkingDirError mirrors cargo_mobile2::util::WithWorkingDirError.
type WithWorkingDirError struct {
	Path string
	Op   string
	Err  error
}

func (e *WithWorkingDirError) Error() string {
	if e.Path == "" {
		return fmt.Sprintf("Failed to %s: %v", e.Op, e.Err)
	}
	return fmt.Sprintf("Failed to %s %q: %v", e.Op, e.Path, e.Err)
}

func (e *WithWorkingDirError) Unwrap() error { return e.Err }

// WithWorkingDir mirrors cargo_mobile2::util::with_working_dir.
func WithWorkingDir[T any](workingDir string, fn func() (T, error)) (T, error) {
	var zero T
	cur, err := os.Getwd()
	if err != nil {
		return zero, &WithWorkingDirError{Op: "get current directory", Err: err}
	}
	if err := os.Chdir(workingDir); err != nil {
		return zero, &WithWorkingDirError{Path: workingDir, Op: "set working directory", Err: err}
	}
	res, ferr := fn()
	if cerr := os.Chdir(cur); cerr != nil && ferr == nil {
		return zero, &WithWorkingDirError{Path: cur, Op: "set working directory", Err: cerr}
	}
	if ferr != nil {
		return zero, ferr
	}
	return res, nil
}

// OneOrMany mirrors cargo_mobile2::util::OneOrMany.
type OneOrMany[T any] struct {
	Values []T
}

// GradlewCommand mirrors cargo_mobile2::util::gradlew without coupling M1 to
// android.env.Env; M2 passes projectDir and env map.
func GradlewCommand(runner Runner, projectDir string, env map[string]string, exists func(string) bool, goos string) Command {
	gradlewName, gradleName := "gradlew", "gradle"
	if goos == "windows" {
		gradlewName, gradleName = "gradlew.bat", "gradle.bat"
	}
	simp := dunceSimplified(projectDir)
	gradlewPath := PrefixPathForOS(simp, gradlewName, goos)
	args := []string{"--project-dir", simp}
	if exists(gradlewPath) {
		return Command{Program: gradlewPath, Args: args, Env: env, InheritStdio: true}
	}
	if _, err := RunCommand(runner, Command{Program: gradlewName, Args: []string{"-v"}}); err == nil {
		return Command{Program: gradlewName, Args: args, Env: env, InheritStdio: true}
	}
	return Command{Program: gradleName, Args: args, Env: env, InheritStdio: true}
}

// HostGOOS returns runtime.GOOS (exists so tests stay uniform).
func HostGOOS() string { return runtime.GOOS }
