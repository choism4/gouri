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

func isWindowsSep(b byte) bool {
	return b == '\\' || b == '/'
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// windowsPrefix splits a Windows path into (prefix, rest, isVerbatim).
// Recognizes verbatim disk `\\?\C:`, verbatim UNC `\\?\UNC\srv\shr`,
// verbatim generic `\\?\...`, UNC `\\srv\shr`, and disk `C:`.
func windowsPrefix(p string) (prefix string, rest string, verbatim bool) {
	if len(p) >= 4 && isWindowsSep(p[0]) && isWindowsSep(p[1]) && p[2] == '?' && isWindowsSep(p[3]) {
		// Verbatim prefix.
		r := p[4:]
		if len(r) >= 4 && strings.EqualFold(r[:3], "UNC") && isWindowsSep(r[3]) {
			// \\?\UNC\server\share
			after := r[4:]
			idx1 := strings.IndexAny(after, `\/`)
			if idx1 < 0 {
				return p, "", true
			}
			after2 := after[idx1+1:]
			idx2 := strings.IndexAny(after2, `\/`)
			if idx2 < 0 {
				return p, "", true
			}
			end := 4 + 4 + idx1 + 1 + idx2
			return p[:end], p[end:], true
		}
		if len(r) >= 2 && isASCIILetter(r[0]) && r[1] == ':' {
			return p[:6], p[6:], true
		}
		idx := strings.IndexAny(r, `\/`)
		if idx < 0 {
			return p, "", true
		}
		end := 4 + idx
		return p[:end], p[end:], true
	}
	if len(p) >= 2 && isWindowsSep(p[0]) && isWindowsSep(p[1]) {
		// \\server\share
		after := p[2:]
		idx1 := strings.IndexAny(after, `\/`)
		if idx1 < 0 {
			return p, "", false
		}
		after2 := after[idx1+1:]
		idx2 := strings.IndexAny(after2, `\/`)
		if idx2 < 0 {
			return p, "", false
		}
		end := 2 + idx1 + 1 + idx2
		return p[:end], p[end:], false
	}
	if len(p) >= 2 && isASCIILetter(p[0]) && p[1] == ':' {
		return p[:2], p[2:], false
	}
	return "", p, false
}

func isAbsForOS(p, goos string) bool {
	if goos == "windows" {
		prefix, rest, verbatim := windowsPrefix(p)
		if verbatim {
			return true
		}
		return prefix != "" && len(rest) > 0 && isWindowsSep(rest[0])
	}
	return strings.HasPrefix(p, "/")
}

// IsAbsForOS reports whether p is absolute using Rust std::path::Path::is_absolute
// semantics for the given GOOS.
func IsAbsForOS(p, goos string) bool {
	return isAbsForOS(p, goos)
}

// RustFileNameForOS mirrors Rust std::path::Path::file_name() semantics for the
// given GOOS: returns ("", false) for empty paths, root/prefix, ".", and paths
// ending in "..", and strips interior "." and trailing separators.
func RustFileNameForOS(p, goos string) (string, bool) {
	comps := rustComponents(p, goos)
	if len(comps) == 0 {
		return "", false
	}
	last := comps[len(comps)-1]
	if last.kind != "normal" {
		return "", false
	}
	return last.text, true
}

// pathComp represents a Rust Path::components() entry with its byte range in the original string.
type pathComp struct {
	kind  string // "prefix", "root", "cur", "parent", "normal"
	text  string
	start int // byte offset in original path where this component begins
	end   int // byte offset just past this component in original path
}

// rustComponents mirrors Rust std::path::Path::components():
// - Normalizes redundant `/` (and `\` on Windows).
// - Drops interior `.` components (keeps leading `.` only for relative paths without prefix/root).
// - Preserves `..` and preserves `\` as a literal character on Unix.
func rustComponents(p, goos string) []pathComp {
	if p == "" {
		return nil
	}
	isWin := goos == "windows"
	isSep := func(b byte) bool {
		if isWin {
			return isWindowsSep(b)
		}
		return b == '/'
	}

	var out []pathComp
	i := 0
	hasPrefixOrRoot := false
	if isWin {
		prefix, rest, _ := windowsPrefix(p)
		if prefix != "" {
			out = append(out, pathComp{kind: "prefix", text: prefix, start: 0, end: len(prefix)})
			i = len(prefix)
			hasPrefixOrRoot = true
			_ = rest
		}
	}
	if i < len(p) && isSep(p[i]) {
		out = append(out, pathComp{kind: "root", text: string(p[i]), start: i, end: i + 1})
		hasPrefixOrRoot = true
		for i < len(p) && isSep(p[i]) {
			i++
		}
	}
	firstNormal := !hasPrefixOrRoot
	for i < len(p) {
		start := i
		for i < len(p) && !isSep(p[i]) {
			i++
		}
		end := i
		seg := p[start:end]
		for i < len(p) && isSep(p[i]) {
			i++
		}
		switch seg {
		case "":
		case ".":
			if firstNormal {
				out = append(out, pathComp{kind: "cur", text: ".", start: start, end: end})
				firstNormal = false
			}
		case "..":
			out = append(out, pathComp{kind: "parent", text: "..", start: start, end: end})
			firstNormal = false
		default:
			out = append(out, pathComp{kind: "normal", text: seg, start: start, end: end})
			firstNormal = false
		}
	}
	return out
}

// RustPathToForwardSlashesForOS mirrors
// `dunce::simplified(path).components().map(|c| c.as_os_str().to_str().unwrap()).collect::<Vec<_>>().join("/")`
// (used by bicycle::TransformPathForOS before Handlebars rendering).
func RustPathToForwardSlashesForOS(p, goos string) string {
	if p == "" {
		return ""
	}
	if goos == "windows" {
		p = dunceSimplified(p)
	}
	comps := rustComponents(p, goos)
	parts := make([]string, len(comps))
	for i, c := range comps {
		parts[i] = c.text
	}
	return strings.Join(parts, "/")
}

func compsEqual(a, b pathComp, goos string) bool {
	if a.kind != b.kind {
		return false
	}
	if a.kind == "root" {
		return true
	}
	if goos == "windows" && a.kind == "prefix" {
		return strings.EqualFold(a.text, b.text)
	}
	return a.text == b.text
}

// PrefixPath mirrors cargo_mobile2::util::prefix_path.
func PrefixPath(root, path string) string {
	return PrefixPathForOS(root, path, runtime.GOOS)
}

// PrefixPathForOS mirrors cargo_mobile2::util::prefix_path for a given GOOS,
// allowing Windows path rules to be tested on macOS and Linux.
func PrefixPathForOS(root, path, goos string) string {
	if goos == "windows" {
		rootPrefix, _, verbatim := windowsPrefix(root)
		if verbatim {
			return prefixVerbatimWindows(root, path)
		}
		pathPrefix, pathRest, _ := windowsPrefix(path)
		if pathPrefix != "" && len(pathRest) > 0 && isWindowsSep(pathRest[0]) {
			// Full absolute path replaces root.
			return path
		}
		if pathPrefix == "" && len(pathRest) > 0 && isWindowsSep(pathRest[0]) {
			// Rooted path without prefix (/x or \x): Rust Path::join keeps only root's prefix.
			if rootPrefix != "" {
				return rootPrefix + path
			}
			return path
		}
		if pathPrefix != "" {
			if strings.EqualFold(pathPrefix, rootPrefix) {
				if pathRest == "" {
					return root
				}
				return joinRaw(root, pathRest, `\`, true)
			}
			return path
		}
		return joinRaw(root, path, `\`, true)
	}

	// Unix: '\' is a literal character, only leading '/' replaces root.
	if strings.HasPrefix(path, "/") {
		return path
	}
	return joinRaw(root, path, "/", false)
}

func joinRaw(root, path, sep string, isWin bool) string {
	if root == "" {
		return path
	}
	last := root[len(root)-1]
	hasTrailing := last == '/' || (isWin && last == '\\')
	if path == "" {
		// Mirror Rust PathBuf::join(""): appends trailing separator if absent.
		if hasTrailing {
			return root
		}
		return root + sep
	}
	if hasTrailing {
		return root + path
	}
	return root + sep + path
}

func prefixVerbatimWindows(root, path string) string {
	rootPrefix, rootRest, _ := windowsPrefix(root)
	pathPrefix, pathRest, _ := windowsPrefix(path)

	// Match Rust Path::components handling in cargo-mobile2 prefix_path for verbatim roots.
	if pathPrefix != "" && len(pathRest) > 0 && isWindowsSep(pathRest[0]) {
		return path
	}

	buf := []string{rootPrefix}
	if len(rootRest) > 0 && isWindowsSep(rootRest[0]) {
		buf = append(buf, `\`)
	}
	for _, c := range rustComponents(rootRest, "windows") {
		if c.kind == "root" {
			continue
		}
		buf = append(buf, c.text)
	}
	for _, c := range rustComponents(pathRest, "windows") {
		switch c.kind {
		case "root":
			buf = buf[:1]
			buf = append(buf, `\`)
		case "cur":
		case "parent":
			if len(buf) > 1 {
				buf = buf[:len(buf)-1]
			}
		default:
			buf = append(buf, c.text)
		}
	}
	if len(buf) == 1 {
		return buf[0]
	}
	if buf[1] == `\` {
		if len(buf) == 2 {
			return buf[0] + `\`
		}
		return buf[0] + `\` + strings.Join(buf[2:], `\`)
	}
	return strings.Join(buf, `\`)
}

// UnprefixPath mirrors cargo_mobile2::util::unprefix_path.
func UnprefixPath(root, path string) (string, error) {
	return UnprefixPathForOS(root, path, runtime.GOOS)
}

// UnprefixPathForOS mirrors cargo_mobile2::util::unprefix_path for a given GOOS,
// matching Rust std::path::Path::strip_prefix semantics (ignores `.` components,
// treats `\` as a literal character on Unix).
func UnprefixPathForOS(root, path, goos string) (string, error) {
	rc := rustComponents(root, goos)
	pc := rustComponents(path, goos)
	if len(pc) < len(rc) {
		return "", &PathNotPrefixed{Path: path, Prefix: root}
	}
	for i := range rc {
		if !compsEqual(pc[i], rc[i], goos) {
			return "", &PathNotPrefixed{Path: path, Prefix: root}
		}
	}
	if len(pc) == len(rc) {
		return "", nil
	}
	return path[pc[len(rc)].start:pc[len(pc)-1].end], nil
}

func commonRootForOS(absSrc, absDest, goos string) string {
	srcComps := rustComponents(absSrc, goos)
	destComps := rustComponents(absDest, goos)
	n := 0
	for n < len(srcComps) && n < len(destComps) && compsEqual(srcComps[n], destComps[n], goos) {
		n++
	}
	if n == 0 {
		panic("`abs_src` and `abs_dest` have no common root")
	}
	if n == len(destComps) {
		return absDest
	}
	// Reconstruct the prefix up to destComps[n-1].
	end := destComps[n].start
	return absDest[:end]
}

func hasPathPrefixForOS(path, prefix, goos string) bool {
	_, err := UnprefixPathForOS(prefix, path, goos)
	return err == nil
}

// RelativizePath mirrors cargo_mobile2::util::relativize_path.
func RelativizePath(absPath, absRelativeTo string) string {
	return RelativizePathForOS(absPath, absRelativeTo, runtime.GOOS)
}

// RelativizePathForOS mirrors cargo_mobile2::util::relativize_path for a given GOOS.
func RelativizePathForOS(absPath, absRelativeTo, goos string) string {
	if !isAbsForOS(absPath, goos) {
		panic("absPath must be absolute: " + absPath)
	}
	if !isAbsForOS(absRelativeTo, goos) {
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
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	rComps := rustComponents(rTail, goos)
	rel := ""
	for range rComps {
		rel = joinRaw(rel, "..", sep, goos == "windows")
	}
	if pTail == "" && rel == "" {
		return ""
	}
	return joinRaw(rel, pTail, sep, goos == "windows")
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

func dunceSimplified(p string) string {
	if strings.HasPrefix(p, `\\?\`) {
		rest := p[4:]
		if len(rest) >= 2 && isASCIILetter(rest[0]) && rest[1] == ':' {
			return rest
		}
	}
	return p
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
	simpRoot := dunceSimplified(root)
	normRoot, err := NormalizePath(simpRoot)
	if err != nil {
		return false, err
	}
	normRoot = dunceSimplified(normRoot)
	joined := PrefixPath(normRoot, path)
	norm, err := NormalizePath(joined)
	if err != nil {
		return false, err
	}
	return hasPathPrefixForOS(dunceSimplified(norm), normRoot, runtime.GOOS), nil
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
