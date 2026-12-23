// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/path.rs.
// Not translated: home_dir, expand_home, contract_home, install_dir,
// checkouts_dir, tools_dir (host Cargo home lookup; not needed by C1).

package util

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/rustpath"
)

// ErrNoHomeDir mirrors cargo_mobile2::util::NoHomeDir.
var ErrNoHomeDir = fmt.Errorf("Failed to get user's home directory!")

// HomeDir mirrors cargo_mobile2::util::home_dir.
func HomeDir() (string, error) {
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return "", ErrNoHomeDir
	}
	return h, nil
}

// ExpandHome mirrors cargo_mobile2::util::expand_home using home as the user home dir.
func ExpandHome(path, home string) (string, error) {
	if home == "" {
		return "", ErrNoHomeDir
	}
	return ExpandHomeForOS(path, home, runtime.GOOS), nil
}

// ExpandHomeForOS expands a leading "~" path component for the given OS.
func ExpandHomeForOS(path, home, goos string) string {
	rel, err := UnprefixPathForOS("~", path, goos)
	if err != nil {
		return path
	}
	return PrefixPathForOS(home, rel, goos)
}

// ContractHomeForOS mirrors cargo_mobile2::util::contract_home for the given OS.
// On non-Windows hosts it replaces occurrences of home with "~"; on Windows it
// returns path unchanged.
func ContractHomeForOS(path, home, goos string) string {
	if goos == "windows" {
		return path
	}
	if home == "" {
		return path
	}
	return strings.ReplaceAll(path, home, "~")
}

// ContractHome mirrors cargo_mobile2::util::contract_home.
func ContractHome(path string) (string, error) {
	if runtime.GOOS == "windows" {
		return path, nil
	}
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return ContractHomeForOS(path, home, runtime.GOOS), nil
}

// InstallDirForOS mirrors cargo_mobile2::util::install_dir using envLookup.
func InstallDirForOS(envLookup func(string) (string, bool), home, goos string) (string, error) {
	const dirName = ".cargo-mobile2"
	if ch, ok := envLookup("CARGO_HOME"); ok {
		return PrefixPathForOS(ch, dirName, goos), nil
	}
	if home == "" {
		return "", ErrNoHomeDir
	}
	return PrefixPathForOS(PrefixPathForOS(home, ".cargo", goos), dirName, goos), nil
}

// InstallDir mirrors cargo_mobile2::util::install_dir.
func InstallDir() (string, error) {
	home, _ := HomeDir()
	return InstallDirForOS(os.LookupEnv, home, runtime.GOOS)
}

// CheckoutsDir mirrors cargo_mobile2::util::checkouts_dir.
func CheckoutsDir() (string, error) {
	dir, err := InstallDir()
	if err != nil {
		return "", err
	}
	return PrefixPath(dir, "checkouts"), nil
}

// ToolsDir mirrors cargo_mobile2::util::tools_dir.
func ToolsDir() (string, error) {
	dir, err := InstallDir()
	if err != nil {
		return "", err
	}
	return PrefixPath(dir, "tools"), nil
}

// PathNotPrefixed mirrors cargo_mobile2::util::PathNotPrefixed.
type PathNotPrefixed struct {
	Path   string
	Prefix string
}

func (e *PathNotPrefixed) Error() string {
	return fmt.Sprintf("Path %q didn't have prefix %q.", e.Path, e.Prefix)
}

func rustSys(goos string) rustpath.System {
	if goos == "windows" {
		return rustpath.Windows
	}
	return rustpath.Unix
}

// IsAbsForOS reports whether p is absolute using Rust std::path::Path::is_absolute
// semantics for the given GOOS.
func IsAbsForOS(p, goos string) bool {
	return rustSys(goos).IsAbsolute(p)
}

// RustFileNameForOS mirrors Rust std::path::Path::file_name() semantics for the
// given GOOS: returns ("", false) for empty paths, root/prefix, ".", and paths
// ending in "..", and strips interior "." and trailing separators.
func RustFileNameForOS(p, goos string) (string, bool) {
	return rustSys(goos).FileName(p)
}

// RustPathToForwardSlashesForOS mirrors
// `dunce::simplified(path).components().map(|c| c.as_os_str().to_str().unwrap()).collect::<Vec<_>>().join("/")`
// (used by bicycle::TransformPathForOS before Handlebars rendering).
func RustPathToForwardSlashesForOS(p, goos string) string {
	if p == "" {
		return ""
	}
	sys := rustSys(goos)
	if sys == rustpath.Windows {
		p = sys.Simplified(p)
	}
	it := sys.Components(p)
	var parts []string
	for {
		c, ok := it.Next()
		if !ok {
			break
		}
		parts = append(parts, c.Text)
	}
	return strings.Join(parts, "/")
}

// PrefixPath mirrors cargo_mobile2::util::prefix_path.
func PrefixPath(root, path string) string {
	return PrefixPathForOS(root, path, runtime.GOOS)
}

func collectComponents(sys rustpath.System, p string) []rustpath.Component {
	var out []rustpath.Component
	it := sys.Components(p)
	for {
		c, ok := it.Next()
		if !ok {
			return out
		}
		out = append(out, c)
	}
}

// PrefixPathForOS mirrors cargo_mobile2::util::prefix_path for a given GOOS,
// allowing Windows path rules to be tested on macOS and Linux.
func PrefixPathForOS(root, path, goos string) string {
	sys := rustSys(goos)
	buf := collectComponents(sys, root)
	if len(buf) == 0 || buf[0].Kind != rustpath.PrefixComponent || !buf[0].Prefix.IsVerbatim() {
		return sys.Join(root, path)
	}
	// cargo-mobile2 0.22.5 src/util/path.rs:86-112 keeps its own verbatim
	// root branch instead of delegating to Path::join.
	for _, c := range collectComponents(sys, path) {
		switch c.Kind {
		case rustpath.RootDir:
			if len(buf) > 1 {
				buf = buf[:1]
			}
			buf = append(buf, c)
		case rustpath.CurDir:
		case rustpath.ParentDir:
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
			}
		default:
			buf = append(buf, c)
		}
	}
	var b strings.Builder
	need := false
	for _, c := range buf {
		if c.Kind == rustpath.PrefixComponent {
			b.Reset()
			need = false
		} else if need && c.Kind != rustpath.RootDir {
			b.WriteString(sys.Separator())
		}
		b.WriteString(c.Text)
		need = c.Kind != rustpath.RootDir && (c.Kind != rustpath.PrefixComponent || c.Prefix.Kind != rustpath.Disk)
	}
	return b.String()
}

// UnprefixPath mirrors cargo_mobile2::util::unprefix_path.
func UnprefixPath(root, path string) (string, error) {
	return UnprefixPathForOS(root, path, runtime.GOOS)
}

// UnprefixPathForOS mirrors cargo_mobile2::util::unprefix_path for a given GOOS,
// matching Rust std::path::Path::strip_prefix semantics (ignores `.` components,
// treats `\` as a literal character on Unix).
func UnprefixPathForOS(root, path, goos string) (string, error) {
	rel, ok := rustSys(goos).StripPrefix(path, root)
	if !ok {
		return "", &PathNotPrefixed{Path: path, Prefix: root}
	}
	return rel, nil
}

func commonRootForOS(absSrc, absDest, goos string) string {
	sys := rustSys(goos)
	sIt := sys.Components(absSrc)
	dIt := sys.Components(absDest)
	var b strings.Builder
	need := false
	matched := false
	for {
		sc, sOK := sIt.Next()
		dc, dOK := dIt.Next()
		if !sOK || !dOK || !sc.Equal(dc) {
			break
		}
		matched = true
		if need && dc.Kind != rustpath.RootDir {
			b.WriteString(sys.Separator())
		}
		b.WriteString(dc.Text)
		need = dc.Kind != rustpath.RootDir && (dc.Kind != rustpath.PrefixComponent || dc.Prefix.Kind != rustpath.Disk)
	}
	if !matched {
		panic("`abs_src` and `abs_dest` have no common root")
	}
	return b.String()
}

// RelativizePath mirrors cargo_mobile2::util::relativize_path.
func RelativizePath(absPath, absRelativeTo string) string {
	return RelativizePathForOS(absPath, absRelativeTo, runtime.GOOS)
}

// RelativizePathForOS mirrors cargo_mobile2::util::relativize_path for a given GOOS.
func RelativizePathForOS(absPath, absRelativeTo, goos string) string {
	sys := rustSys(goos)
	if !sys.IsAbsolute(absPath) {
		panic("absPath must be absolute: " + absPath)
	}
	if !sys.IsAbsolute(absRelativeTo) {
		panic("absRelativeTo must be absolute: " + absRelativeTo)
	}
	root := commonRootForOS(absPath, absRelativeTo, goos)
	pTail, err := UnprefixPathForOS(root, absPath, goos)
	if err != nil {
		panic(err)
	}
	rTail, err := UnprefixPathForOS(root, absRelativeTo, goos)
	if err != nil {
		panic(err)
	}
	rIt := sys.Components(rTail)
	var rel string
	for {
		if _, ok := rIt.Next(); !ok {
			break
		}
		sys.Push(&rel, "..")
	}
	if pTail == "" && rel == "" {
		return ""
	}
	return sys.Join(rel, pTail)
}

// NormalizationError mirrors cargo_mobile2::util::NormalizationError.
type NormalizationError struct {
	Path    string
	IsCanon bool
	Cause   error
}

func (e *NormalizationError) Error() string {
	if e.IsCanon {
		return fmt.Sprintf("Failed to canonicalize existing path %q: %v", e.Path, e.Cause)
	}
	return fmt.Sprintf("Failed to normalize non-existent path %q: %v", e.Path, e.Cause)
}

// NormalizePath mirrors cargo_mobile2::util::normalize_path.
func NormalizePath(path string) (string, error) {
	if _, err := os.Stat(path); err == nil {
		canon, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", &NormalizationError{Path: path, IsCanon: true, Cause: err}
		}
		abs, err := filepath.Abs(canon)
		if err != nil {
			return "", &NormalizationError{Path: path, IsCanon: true, Cause: err}
		}
		return abs, nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", &NormalizationError{Path: path, IsCanon: false, Cause: err}
	}
	return filepath.Clean(abs), nil
}

// UnderRoot mirrors cargo_mobile2::util::under_root.
// Normalize root too so Windows 8.3 short paths (e.g. RUNNER~1) and symlinks
// match the canonicalized target path returned by NormalizePath.
func UnderRoot(path, root string) (bool, error) {
	sys := rustSys(runtime.GOOS)
	simpRoot := sys.Simplified(root)
	normRoot, err := NormalizePath(simpRoot)
	if err != nil {
		return false, err
	}
	normRoot = sys.Simplified(normRoot)
	joined := PrefixPath(normRoot, path)
	norm, err := NormalizePath(joined)
	if err != nil {
		return false, err
	}
	return sys.StartsWith(sys.Simplified(norm), normRoot), nil
}

// LastModified mirrors cargo_mobile2::util::last_modified.
func LastModified(first, second string) string {
	var firstMod, secondMod int64
	if info, err := os.Stat(first); err == nil {
		firstMod = info.ModTime().UnixNano()
	}
	if info, err := os.Stat(second); err == nil {
		secondMod = info.ModTime().UnixNano()
	}
	if firstMod < secondMod {
		return second
	}
	return first
}
