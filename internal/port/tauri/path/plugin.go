// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/path/plugin.rs (and src/path/init.js).
// Path component, prefix, join, parent, filename, extension, absolute, and
// dunce simplification rules delegate to internal/port/rustpath.

package path

import (
	"os"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/rustpath"
)

func rustSystem(goos string) rustpath.System {
	if goos == "windows" {
		return rustpath.Windows
	}
	return rustpath.Unix
}

func allComponents(sys rustpath.System, p string) []rustpath.Component {
	it := sys.Components(p)
	var out []rustpath.Component
	for {
		c, ok := it.Next()
		if !ok {
			return out
		}
		out = append(out, c)
	}
}

func isRustAbsolute(p, goos string) bool {
	return rustSystem(goos).IsAbsolute(p)
}

func joinComponentTexts(comps []rustpath.Component, sys rustpath.System) string {
	out := ""
	for _, c := range comps {
		sys.Push(&out, c.Text)
	}
	return out
}

func rustPathPush(base, p, goos string) string {
	return rustSystem(goos).Join(base, p)
}

func rustParent(p, goos string) (string, bool) {
	return rustSystem(goos).Parent(p)
}

func rustFileName(p, goos string) (string, bool) {
	return rustSystem(goos).FileName(p)
}

func rustExtension(p, goos string) (string, bool) {
	return rustSystem(goos).Extension(p)
}

func dunceSimplified(p, goos string) string {
	return rustSystem(goos).Simplified(p)
}

// normalizePath mirrors path/plugin.rs::normalize_path.
func normalizePath(p, goos string) string {
	sys := rustSystem(goos)
	comps := allComponents(sys, p)
	ret := ""
	start := 0
	if len(comps) > 0 && comps[0].Kind == rustpath.PrefixComponent {
		ret = comps[0].Text
		start = 1
	}
	for _, c := range comps[start:] {
		switch c.Kind {
		case rustpath.RootDir:
			sys.Push(&ret, c.Text)
		case rustpath.CurDir:
		case rustpath.ParentDir:
			sys.Pop(&ret)
		case rustpath.Normal:
			sys.Push(&ret, c.Text)
		}
	}
	return ret
}

// normalizePathNoAbsolute mirrors path/plugin.rs::normalize_path_no_absolute.
func normalizePathNoAbsolute(p, goos string) string {
	sys := rustSystem(goos)
	comps := allComponents(sys, p)
	ret := ""
	start := 0
	if len(comps) > 0 && comps[0].Kind == rustpath.PrefixComponent {
		ret = comps[0].Text
		start = 1
	}
	sep := sys.Separator()
	for _, c := range comps[start:] {
		switch c.Kind {
		case rustpath.RootDir:
			sys.Push(&ret, c.Text)
		case rustpath.CurDir:
		case rustpath.ParentDir:
			sys.Pop(&ret)
		case rustpath.Normal:
			if ret != "" && !strings.HasSuffix(ret, "/") && !strings.HasSuffix(ret, `\`) {
				ret += sep
			}
			ret += c.Text
		}
	}
	return ret
}

// normalizeKeepParent mirrors path/mod.rs::normalize (removes `.` and trailing
// separators while keeping `..` components).
func normalizeKeepParent(p, goos string) string {
	sys := rustSystem(goos)
	return joinComponentTexts(allComponents(sys, p), sys)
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

// ResolveExternalBin applies the path plugin's dunce::simplified conversion.
func ResolveExternalBin(r *PathResolver, name string) (string, error) {
	p, err := r.ResolveExternalBin(name)
	if err != nil {
		return "", err
	}
	return dunceSimplified(p, r.effectiveGOOS()), nil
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
	sys := rustSystem(goos)
	p := cwd
	for _, elem := range paths {
		sys.Push(&p, elem)
	}
	return sys.Simplified(normalizePath(p, goos))
}

// Normalize mirrors `plugin:path|normalize` for runtime.GOOS.
func Normalize(p string) string {
	return NormalizeForOS(p, runtime.GOOS)
}

// NormalizeForOS mirrors `plugin:path|normalize` including the upstream quirk
// at src/path/plugin.rs:124: `(!p.ends_with('/') || !p.ends_with('\\'))` is
// always true, so any input ending in `/` or `\` gets a trailing MAIN_SEPARATOR.
func NormalizeForOS(raw, goos string) string {
	sys := rustSystem(goos)
	p := sys.Simplified(normalizePathNoAbsolute(raw, goos))
	if p == "" && raw == ".." {
		return ".."
	}
	if p == "" && (raw == "" || raw == ".") {
		return "."
	}
	if strings.HasSuffix(raw, "/") || strings.HasSuffix(raw, `\`) {
		p += sys.Separator()
	}
	return p
}

// Join mirrors `plugin:path|join` for runtime.GOOS.
func Join(paths []string) string {
	return JoinForOS(paths, runtime.GOOS)
}

// JoinForOS mirrors `plugin:path|join` for the specified OS.
func JoinForOS(paths []string, goos string) string {
	return joinForOS(paths, goos, false)
}

// JoinBefore26 matches the original join, where even an empty element
// appended a separator and an empty first element made a path rooted.
func JoinBefore26(paths []string, goos string) string {
	return joinForOS(paths, goos, true)
}

func joinForOS(paths []string, goos string, keepEmpty bool) string {
	sys := rustSystem(goos)
	sep := sys.Separator()
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p)
		if (keepEmpty || p != "") && !strings.HasSuffix(p, "/") && !strings.HasSuffix(p, `\`) {
			b.WriteString(sep)
		}
	}
	p := sys.Simplified(normalizePathNoAbsolute(b.String(), goos))
	if p == "" {
		return "."
	}
	return p
}

// Dirname mirrors `plugin:path|dirname` for runtime.GOOS.
func Dirname(p string) (string, error) {
	return DirnameForOS(p, runtime.GOOS)
}

// DirnameForOS mirrors `plugin:path|dirname` for the specified OS.
// rustpath.System.Parent preserves raw input byte slices and internal separators.
func DirnameForOS(p, goos string) (string, error) {
	sys := rustSystem(goos)
	parent, ok := sys.Parent(p)
	if !ok {
		return "", ErrNoParent
	}
	return sys.Simplified(parent), nil
}

// Extname mirrors `plugin:path|extname`.
func Extname(r *PathResolver, p string) (string, error) {
	sys := rustSystem(r.effectiveGOOS())
	fn, ok := r.FileName(p)
	if !ok {
		return "", ErrNoExtension
	}
	ext, ok := sys.Extension(fn)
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
	return rustSystem(goos).IsAbsolute(p)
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
