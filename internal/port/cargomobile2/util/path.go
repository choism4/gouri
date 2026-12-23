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

// PathNotPrefixed mirrors cargo_mobile2::util::PathNotPrefixed.
type PathNotPrefixed struct {
	Path   string
	Prefix string
}

func (e *PathNotPrefixed) Error() string {
	return fmt.Sprintf("Path %q didn't have prefix %q.", e.Path, e.Prefix)
}

func isVerbatimWindowsPrefix(p string) bool {
	return strings.HasPrefix(p, `\\?\`)
}

// splitWindowsVerbatim splits `\\?\C:\foo\bar` into (`\\?\C:`, `\`, ["foo","bar"]).
func splitPathComponents(p string) []string {
	cleaned := strings.ReplaceAll(p, `\`, "/")
	var parts []string
	if strings.HasPrefix(cleaned, "/") {
		parts = append(parts, "/")
		cleaned = cleaned[1:]
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" {
			continue
		}
		parts = append(parts, seg)
	}
	return parts
}

// PrefixPath mirrors cargo_mobile2::util::prefix_path.
// On Unix, mirrors Rust Path::join: if path is absolute, returns path as-is.
// On Windows verbatim paths (\\?\...), resolves `.`, `..`, and root components.
func PrefixPath(root, path string) string {
	if isVerbatimWindowsPrefix(root) {
		return prefixVerbatimWindows(root, path)
	}
	if filepath.IsAbs(path) {
		return path
	}
	if root == "" {
		return path
	}
	if runtime.GOOS == "windows" {
		return joinPath(root, path, `\`)
	}
	return joinPath(root, path, "/")
}

func joinPath(root, path, sep string) string {
	if path == "" {
		return root
	}
	if strings.HasSuffix(root, sep) || strings.HasSuffix(root, "/") {
		return root + path
	}
	return root + sep + path
}

func prefixVerbatimWindows(root, path string) string {
	// root starts with `\\?\C:\...`
	rest := root[4:]
	prefix := `\\?\`
	if idx := strings.IndexAny(rest, `\/`); idx >= 0 {
		prefix = root[:4+idx]
		rest = rest[idx:]
	} else {
		prefix = root
		rest = ""
	}
	buf := []string{prefix}
	for _, seg := range strings.Split(strings.ReplaceAll(rest, `\`, "/"), "/") {
		if seg == "" {
			if len(buf) == 1 {
				buf = append(buf, `\`)
			}
			continue
		}
		buf = append(buf, seg)
	}
	for _, seg := range strings.Split(strings.ReplaceAll(path, `\`, "/"), "/") {
		switch seg {
		case "":
			continue
		case ".":
			continue
		case "..":
			if len(buf) > 1 {
				buf = buf[:len(buf)-1]
			}
		default:
			buf = append(buf, seg)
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
// Matches Rust Path::strip_prefix semantics (component-wise).
func UnprefixPath(root, path string) (string, error) {
	rc := splitPathComponents(root)
	pc := splitPathComponents(path)
	if len(pc) < len(rc) {
		return "", &PathNotPrefixed{Path: path, Prefix: root}
	}
	for i := range rc {
		if pc[i] != rc[i] {
			return "", &PathNotPrefixed{Path: path, Prefix: root}
		}
	}
	tail := pc[len(rc):]
	return strings.Join(tail, string(filepath.Separator)), nil
}

func commonRoot(absSrc, absDest string) string {
	destRoot := filepath.Clean(absDest)
	srcClean := filepath.Clean(absSrc)
	for {
		if hasPathPrefix(srcClean, destRoot) {
			return destRoot
		}
		parent := filepath.Dir(destRoot)
		if parent == destRoot {
			panic("`abs_src` and `abs_dest` have no common root")
		}
		destRoot = parent
	}
}

func hasPathPrefix(path, prefix string) bool {
	_, err := UnprefixPath(prefix, path)
	return err == nil
}

// RelativizePath mirrors cargo_mobile2::util::relativize_path.
func RelativizePath(absPath, absRelativeTo string) string {
	if !filepath.IsAbs(absPath) {
		panic("absPath must be absolute: " + absPath)
	}
	if !filepath.IsAbs(absRelativeTo) {
		panic("absRelativeTo must be absolute: " + absRelativeTo)
	}
	root := commonRoot(absPath, absRelativeTo)
	pTail, err := UnprefixPath(root, absPath)
	if err != nil {
		panic(err)
	}
	rTail, err := UnprefixPath(root, absRelativeTo)
	if err != nil {
		panic(err)
	}
	var segs []string
	if rTail != "" {
		for range strings.Split(rTail, string(filepath.Separator)) {
			segs = append(segs, "..")
		}
	}
	if pTail != "" {
		segs = append(segs, pTail)
	}
	if len(segs) == 0 {
		return ""
	}
	// Match Rust PathBuf::join(path): when path is empty, Path::join appends a
	// trailing separator (e.g. "../../.." + "" -> "../../../").
	if pTail == "" {
		return strings.Join(segs, string(filepath.Separator)) + string(filepath.Separator)
	}
	return filepath.Join(segs...)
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
		if len(rest) >= 2 && rest[1] == ':' {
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
func UnderRoot(path, root string) (bool, error) {
	simpRoot := dunceSimplified(root)
	joined := PrefixPath(simpRoot, path)
	norm, err := NormalizePath(joined)
	if err != nil {
		return false, err
	}
	return hasPathPrefix(dunceSimplified(norm), simpRoot), nil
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
