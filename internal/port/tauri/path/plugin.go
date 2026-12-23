// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/path/plugin.rs (and src/path/init.js).

package path

import (
	"os"
	"runtime"
	"strings"
)

type compKind int

const (
	compPrefix compKind = iota
	compRootDir
	compCurDir
	compParentDir
	compNormal
)

type pathComp struct {
	kind compKind
	text string
}

func mainSep(goos string) byte {
	if goos == "windows" {
		return '\\'
	}
	return '/'
}

func isSep(b byte, goos string) bool {
	if goos == "windows" {
		return b == '/' || b == '\\'
	}
	return b == '/'
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// splitRustComponents mirrors Rust std::path::Path::components() for POSIX and Windows.
func splitRustComponents(p, goos string) []pathComp {
	if p == "" {
		return nil
	}
	var out []pathComp
	i := 0
	if goos == "windows" {
		// Verbatim prefix `\\?\` or drive prefix `C:`.
		if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
			out = append(out, pathComp{kind: compPrefix, text: p[:2]})
			i = 2
		} else if len(p) >= 4 && isSep(p[0], goos) && isSep(p[1], goos) && p[2] == '?' && isSep(p[3], goos) {
			if len(p) >= 6 && isASCIIAlpha(p[4]) && p[5] == ':' {
				out = append(out, pathComp{kind: compPrefix, text: p[:6]})
				i = 6
			} else {
				out = append(out, pathComp{kind: compPrefix, text: p[:4]})
				i = 4
			}
		}
	}
	if i < len(p) && isSep(p[i], goos) {
		out = append(out, pathComp{kind: compRootDir, text: string(mainSep(goos))})
		for i < len(p) && isSep(p[i], goos) {
			i++
		}
	}
	// Leading "." is emitted as CurDir; subsequent "." components are skipped by Rust Path::components().
	firstAfterPrefix := true
	for i < len(p) {
		start := i
		for i < len(p) && !isSep(p[i], goos) {
			i++
		}
		seg := p[start:i]
		for i < len(p) && isSep(p[i], goos) {
			i++
		}
		if seg == "" {
			continue
		}
		switch seg {
		case ".":
			if firstAfterPrefix && len(out) == 0 {
				out = append(out, pathComp{kind: compCurDir, text: "."})
			}
		case "..":
			out = append(out, pathComp{kind: compParentDir, text: ".."})
		default:
			out = append(out, pathComp{kind: compNormal, text: seg})
		}
		firstAfterPrefix = false
	}
	return out
}

func hasRustRoot(p, goos string) bool {
	for _, c := range splitRustComponents(p, goos) {
		if c.kind == compRootDir {
			return true
		}
	}
	return false
}

func isRustAbsolute(p, goos string) bool {
	if goos == "windows" {
		comps := splitRustComponents(p, goos)
		return len(comps) >= 2 && comps[0].kind == compPrefix && comps[1].kind == compRootDir
	}
	return strings.HasPrefix(p, "/")
}

func joinComponentTexts(comps []pathComp, goos string) string {
	out := ""
	for _, c := range comps {
		out = rustPathPush(out, c.text, goos)
	}
	return out
}

// rustPathPush mirrors Rust PathBuf::push.
func rustPathPush(base, p, goos string) string {
	if p == "" {
		return base
	}
	if goos == "windows" {
		if isRustAbsolute(p, goos) {
			return p
		}
		comps := splitRustComponents(p, goos)
		if len(comps) > 0 && comps[0].kind == compPrefix {
			return p
		}
		if len(comps) > 0 && comps[0].kind == compRootDir {
			bComps := splitRustComponents(base, goos)
			if len(bComps) > 0 && bComps[0].kind == compPrefix {
				return bComps[0].text + p
			}
			return p
		}
	} else if strings.HasPrefix(p, "/") {
		return p
	}
	if base == "" {
		return p
	}
	if isSep(base[len(base)-1], goos) {
		return base + p
	}
	return base + string(mainSep(goos)) + p
}

// rustPathPop mirrors Rust PathBuf::pop (used by normalize_path).
func rustPathPop(p, goos string) string {
	parent, ok := rustParent(p, goos)
	if !ok {
		return p
	}
	return parent
}

// rustParent mirrors Rust std::path::Path::parent().
func rustParent(p, goos string) (string, bool) {
	comps := splitRustComponents(p, goos)
	if len(comps) == 0 {
		return "", false
	}
	last := comps[len(comps)-1]
	if len(comps) == 1 && (last.kind == compRootDir || last.kind == compPrefix) {
		return "", false
	}
	if len(comps) == 2 && comps[0].kind == compPrefix && last.kind == compRootDir {
		return "", false
	}
	return joinComponentTexts(comps[:len(comps)-1], goos), true
}

// rustFileName mirrors Rust std::path::Path::file_name().
func rustFileName(p, goos string) (string, bool) {
	comps := splitRustComponents(p, goos)
	if len(comps) == 0 {
		return "", false
	}
	last := comps[len(comps)-1]
	if last.kind != compNormal {
		return "", false
	}
	return last.text, true
}

// rustExtension mirrors Rust std::path::Path::extension().
func rustExtension(p, goos string) (string, bool) {
	fn, ok := rustFileName(p, goos)
	if !ok {
		return "", false
	}
	dot := strings.LastIndexByte(fn, '.')
	if dot <= 0 {
		return "", false
	}
	return fn[dot+1:], true
}

// dunceSimplified mirrors dunce::simplified for Windows verbatim prefixes (`\\?\C:\...`).
func dunceSimplified(p, goos string) string {
	if goos != "windows" {
		return p
	}
	if strings.HasPrefix(p, `\\?\`) && len(p) >= 6 && isASCIIAlpha(p[4]) && p[5] == ':' {
		return p[4:]
	}
	return p
}

// normalizePath mirrors path/plugin.rs::normalize_path.
func normalizePath(p, goos string) string {
	comps := splitRustComponents(p, goos)
	ret := ""
	start := 0
	if len(comps) > 0 && comps[0].kind == compPrefix {
		ret = comps[0].text
		start = 1
	}
	for _, c := range comps[start:] {
		switch c.kind {
		case compRootDir:
			ret = rustPathPush(ret, c.text, goos)
		case compCurDir:
		case compParentDir:
			ret = rustPathPop(ret, goos)
		case compNormal:
			ret = rustPathPush(ret, c.text, goos)
		}
	}
	return ret
}

// normalizePathNoAbsolute mirrors path/plugin.rs::normalize_path_no_absolute.
func normalizePathNoAbsolute(p, goos string) string {
	comps := splitRustComponents(p, goos)
	ret := ""
	start := 0
	if len(comps) > 0 && comps[0].kind == compPrefix {
		ret = comps[0].text
		start = 1
	}
	sep := string(mainSep(goos))
	for _, c := range comps[start:] {
		switch c.kind {
		case compRootDir:
			ret = rustPathPush(ret, c.text, goos)
		case compCurDir:
		case compParentDir:
			ret = rustPathPop(ret, goos)
		case compNormal:
			if ret != "" && !strings.HasSuffix(ret, "/") && !strings.HasSuffix(ret, `\`) {
				ret += sep
			}
			ret += c.text
		}
	}
	return ret
}

// normalizeKeepParent mirrors path/mod.rs::normalize (removes `.` and trailing
// separators while keeping `..` components).
func normalizeKeepParent(p, goos string) string {
	return joinComponentTexts(splitRustComponents(p, goos), goos)
}

// ResolveDirectory mirrors `plugin:path|resolve_directory`.
func ResolveDirectory(r *PathResolver, dir BaseDirectory, rel *string) (string, error) {
	var (
		res string
		err error
	)
	if rel != nil {
		res, err = r.resolvePath(dir, *rel, true)
	} else {
		res, err = r.resolvePath(dir, "", false)
	}
	if err != nil {
		return "", err
	}
	return dunceSimplified(res, r.effectiveGOOS()), nil
}

// Resolve mirrors `plugin:path|resolve` using os.Getwd.
func Resolve(paths []string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", &CurrentDirError{Err: err}
	}
	return ResolveFrom(cwd, paths, runtime.GOOS), nil
}

// ResolveFrom mirrors `plugin:path|resolve` with an explicit cwd and GOOS.
func ResolveFrom(cwd string, paths []string, goos string) string {
	p := cwd
	for _, elem := range paths {
		p = rustPathPush(p, elem, goos)
	}
	return dunceSimplified(normalizePath(p, goos), goos)
}

// Normalize mirrors `plugin:path|normalize` for runtime.GOOS.
func Normalize(p string) string {
	return NormalizeForOS(p, runtime.GOOS)
}

// NormalizeForOS mirrors `plugin:path|normalize` including the upstream quirk
// at src/path/plugin.rs:124: `(!p.ends_with('/') || !p.ends_with('\\'))` is
// always true, so any input ending in `/` or `\` gets a trailing MAIN_SEPARATOR.
func NormalizeForOS(raw, goos string) string {
	p := dunceSimplified(normalizePathNoAbsolute(raw, goos), goos)
	if p == "" && raw == ".." {
		return ".."
	}
	if p == "" && (raw == "" || raw == ".") {
		return "."
	}
	if strings.HasSuffix(raw, "/") || strings.HasSuffix(raw, `\`) {
		p += string(mainSep(goos))
	}
	return p
}

// Join mirrors `plugin:path|join` for runtime.GOOS.
func Join(paths []string) string {
	return JoinForOS(paths, runtime.GOOS)
}

// JoinForOS mirrors `plugin:path|join` for the specified OS.
func JoinForOS(paths []string, goos string) string {
	sep := string(mainSep(goos))
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p)
		if p != "" && !strings.HasSuffix(p, "/") && !strings.HasSuffix(p, `\`) {
			b.WriteString(sep)
		}
	}
	p := dunceSimplified(normalizePathNoAbsolute(b.String(), goos), goos)
	if p == "" {
		return "."
	}
	return p
}

// Dirname mirrors `plugin:path|dirname` for runtime.GOOS.
func Dirname(p string) (string, error) {
	return DirnameForOS(p, runtime.GOOS)
}

// DirnameForOS mirrors `plugin:path|dirname` for the specified OS, preserving
// internal separators and raw input prefix (matching Rust Path::parent).
func DirnameForOS(p, goos string) (string, error) {
	if p == "" {
		return "", ErrNoParent
	}
	if goos == "linux" || goos == "darwin" || goos == "ios" || goos == "android" {
		// Strip trailing slashes unless the entire string is slashes.
		end := len(p)
		for end > 0 && p[end-1] == '/' {
			end--
		}
		if end == 0 {
			return "", ErrNoParent
		}
		trimmed := p[:end]
		slash := strings.LastIndexByte(trimmed, '/')
		if slash < 0 {
			return "", nil
		}
		// Keep leading slashes if the parent is only root slashes (e.g. "/a" -> "/").
		parentEnd := slash
		for parentEnd > 0 && trimmed[parentEnd-1] == '/' {
			parentEnd--
		}
		if parentEnd == 0 {
			return "/", nil
		}
		return trimmed[:parentEnd], nil
	}
	parent, ok := rustParent(p, goos)
	if !ok {
		return "", ErrNoParent
	}
	return dunceSimplified(parent, goos), nil
}

// Extname mirrors `plugin:path|extname`.
func Extname(r *PathResolver, p string) (string, error) {
	goos := r.effectiveGOOS()
	fn, ok := r.FileName(p)
	if !ok {
		return "", ErrNoExtension
	}
	ext, ok := rustExtension(fn, goos)
	if !ok {
		return "", ErrNoExtension
	}
	return ext, nil
}

// Basename mirrors `plugin:path|basename`.
func Basename(r *PathResolver, p string, ext *string) (string, error) {
	fn, ok := r.FileName(p)
	if !ok {
		return "", ErrNoBasename
	}
	if ext != nil {
		return strings.TrimSuffix(fn, *ext), nil
	}
	return fn, nil
}

// IsAbsolute mirrors `plugin:path|is_absolute` for runtime.GOOS.
func IsAbsolute(p string) bool {
	return IsAbsoluteForOS(p, runtime.GOOS)
}

// IsAbsoluteForOS mirrors `plugin:path|is_absolute` for the specified OS.
func IsAbsoluteForOS(p, goos string) bool {
	return isRustAbsolute(p, goos)
}

// initScriptTemplate is verbatim from tauri 2.12.7 src/path/init.js.
const initScriptTemplate = `// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

Object.defineProperty(window.__TAURI_INTERNALS__.plugins, 'path', {
  value: {
    sep: __TEMPLATE_sep__,
    delimiter: __TEMPLATE_delimiter__
  }
})`

// InitScript renders src/path/init.js for the given target OS.
func InitScript(goos string) string {
	sep, delim := `"/"`, `":"`
	if goos == "windows" {
		sep, delim = `"\\"`, `";"`
	}
	out := strings.Replace(initScriptTemplate, "__TEMPLATE_sep__", sep, 1)
	return strings.Replace(out, "__TEMPLATE_delimiter__", delim, 1)
}
