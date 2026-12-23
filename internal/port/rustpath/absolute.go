// Copyright The Rust Project Contributors
// SPDX-License-Identifier: MIT
// From library/std/src/sys/path/{unix,windows}.rs at 48a229cea.
package rustpath

import (
	"errors"
	"strings"
)

// Context supplies the environment visible to std::path::absolute.
// FullPath models GetFullPathNameW. Pass it for native Win32 behavior.
// Without it we perform only lexical Windows resolution, using Drives
// for remembered current directories keyed by uppercase drive letter.
type Context struct {
	Current  string
	Drives   map[byte]string
	FullPath func(string) (string, error)
}

func (s System) Absolute(p string, ctx Context) (string, error) {
	if p == "" {
		return "", errors.New("cannot make an empty path absolute")
	}
	if s == Windows {
		if strings.IndexByte(p, 0) >= 0 {
			return "", errors.New("strings passed to WinAPI cannot contain NULs")
		}
		if s.Prefix(p).IsVerbatim() {
			return p, nil
		}
		if ctx.FullPath != nil {
			return ctx.FullPath(p)
		}
		return windowsAbsolute(p, ctx)
	}
	out := ctx.Current
	if s.IsAbsolute(p) {
		out = "/"
		if strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "///") {
			out = "//"
		}
	} else if !s.IsAbsolute(out) {
		return "", errors.New("absolute current directory required")
	}
	for _, c := range s.Components(p).parts {
		if c.Kind != RootDir && c.Kind != CurDir {
			s.Push(&out, c.Text)
		}
	}
	if strings.HasSuffix(p, "/") {
		s.Push(&out, "")
	}
	return out, nil
}

func windowsAbsolute(p string, ctx Context) (string, error) {
	pre := Windows.Prefix(p)
	cwd := ctx.Current
	if !Windows.IsAbsolute(p) {
		if pre.Kind == Disk {
			if Windows.Prefix(cwd).Name != pre.Name {
				cwd = ctx.Drives[pre.Name[0]]
				if cwd == "" {
					cwd = pre.Raw + "\\"
				}
			}
			p = p[2:]
		}
		if !Windows.IsAbsolute(cwd) {
			return "", errors.New("absolute current directory required")
		}
		if p == "" {
			p = cwd
		} else {
			p = Windows.Join(cwd, p)
		}
	}
	pre = Windows.Prefix(p)
	root := strings.ReplaceAll(pre.Raw, "/", "\\")
	if pre.Kind == Disk {
		root += "\\"
	}
	var parts []string
	for _, c := range Windows.Components(p).parts {
		switch c.Kind {
		case ParentDir:
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		case Normal:
			parts = append(parts, c.Text)
		}
	}
	if len(parts) > 0 && !strings.HasSuffix(root, "\\") {
		root += "\\"
	}
	out := root + strings.Join(parts, "\\")
	if Windows.sep(p[len(p)-1]) && !strings.HasSuffix(out, "\\") {
		out += "\\"
	}
	return out, nil
}
