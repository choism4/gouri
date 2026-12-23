// Copyright 2014 The Rust Project Developers. See the COPYRIGHT
// file at the top-level directory of this distribution and at
// http://rust-lang.org/COPYRIGHT.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.
//
// Translated from glob 0.3.4, src/lib.rs (glob, glob_with, Paths, GlobError,
// PathWrapper, fill_todo).
// Departure: real symlink cycles during recursive traversal are skipped via an
// active-ancestor os.SameFile chain instead of expanding until OS ELOOP.
// Non-cyclic linked directories are followed identically to glob 0.3.4.

package glob

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// GlobError reports an I/O error encountered while reading a directory during
// glob traversal, matching glob::GlobError.
type GlobError struct {
	Path string
	Err  error
}

// Error implements error, matching glob::GlobError Display.
func (e *GlobError) Error() string {
	return fmt.Sprintf("attempting to read `%s` resulted in an error: %s", e.Path, e.Err)
}

// Unwrap returns the underlying error.
func (e *GlobError) Unwrap() error {
	return e.Err
}

// GlobResult holds either a matched path or a GlobError.
type GlobResult struct {
	Path string
	Err  error
}

type pathWrapper struct {
	path        string
	isDirectory bool
	info        os.FileInfo
	ancestors   []os.FileInfo
}

func pathWrapperFromPath(path string, ancestors []os.FileInfo) pathWrapper {
	info, err := os.Stat(path)
	isDir := err == nil && info.IsDir()
	return pathWrapper{
		path:        path,
		isDirectory: isDir,
		info:        info,
		ancestors:   ancestors,
	}
}

func pathWrapperFromDirEntry(path string, d os.DirEntry, ancestors []os.FileInfo) pathWrapper {
	var isDir bool
	var info os.FileInfo
	if d.Type()&os.ModeSymlink != 0 {
		// Resolve symlink target metadata, matching glob 0.3.4 PathWrapper::from_dir_entry.
		if st, err := os.Stat(path); err == nil {
			isDir = st.IsDir()
			info = st
		}
	} else {
		isDir = d.IsDir()
		if isDir {
			if st, err := os.Stat(path); err == nil {
				info = st
			}
		}
	}
	return pathWrapper{
		path:        path,
		isDirectory: isDir,
		info:        info,
		ancestors:   ancestors,
	}
}

func hasSameAncestor(ancestors []os.FileInfo, info os.FileInfo) bool {
	if info == nil {
		return false
	}
	for _, a := range ancestors {
		if a != nil && os.SameFile(a, info) {
			return true
		}
	}
	return false
}

func pushAncestor(ancestors []os.FileInfo, info os.FileInfo) []os.FileInfo {
	if info == nil {
		return ancestors
	}
	next := make([]os.FileInfo, len(ancestors)+1)
	copy(next, ancestors)
	next[len(ancestors)] = info
	return next
}

type todoEntry struct {
	ok   bool
	path pathWrapper
	idx  int // -1 means already matched by fillTodo
	err  *GlobError
}

// Glob yields all filesystem paths matching pattern with default MatchOptions
// (MatchOptions::new(), CaseSensitive: true), matching glob::glob.
func Glob(pattern string) ([]GlobResult, error) {
	return GlobWith(pattern, NewMatchOptions())
}

// GlobWith yields all filesystem paths matching pattern using options, matching
// glob::glob_with. RequireLiteralSeparator is always enforced component by component.
func GlobWith(pattern string, options MatchOptions) ([]GlobResult, error) {
	// Validate pattern syntax first.
	if _, err := New(pattern); err != nil {
		return nil, err
	}
	options.RequireLiteralSeparator = true

	root, rest, verbatimUnsupported := splitGlobRoot(pattern, runtime.GOOS == "windows")
	if verbatimUnsupported {
		return nil, nil
	}

	scopePath := "."
	if root != "" {
		scopePath = root
	}
	scope := pathWrapperFromPath(scopePath, nil)

	var dirPatterns []*Pattern
	if rest == "" && root != "" {
		emptyPat, err := New("")
		if err != nil {
			return nil, err
		}
		dirPatterns = append(dirPatterns, emptyPat)
	} else {
		comps := splitTerminatorSep(rest, runtime.GOOS == "windows")
		for _, c := range comps {
			p, err := New(c)
			if err != nil {
				return nil, err
			}
			dirPatterns = append(dirPatterns, p)
		}
	}

	requireDir := false
	if pattern != "" {
		last := pattern[len(pattern)-1]
		requireDir = isGlobSep(last, runtime.GOOS == "windows")
	}

	var todo []todoEntry
	if len(dirPatterns) > 0 {
		fillTodo(&todo, dirPatterns, 0, scope, options)
	}

	var results []GlobResult
	for len(dirPatterns) > 0 && len(todo) > 0 {
		entry := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if !entry.ok {
			results = append(results, GlobResult{Err: entry.err})
			continue
		}
		pw := entry.path
		idx := entry.idx

		if idx == -1 {
			if requireDir && !pw.isDirectory {
				continue
			}
			results = append(results, GlobResult{Path: pw.path})
			continue
		}

		if dirPatterns[idx].isRecursive {
			next := idx
			for next+1 < len(dirPatterns) && dirPatterns[next+1].isRecursive {
				next++
			}
			if pw.isDirectory {
				// Avoid real symlink cycles during recursive ** traversal.
				if !hasSameAncestor(pw.ancestors, pw.info) {
					childAnc := pushAncestor(pw.ancestors, pw.info)
					childPW := pw
					childPW.ancestors = childAnc
					fillTodo(&todo, dirPatterns, next, childPW, options)
				}
				if next == len(dirPatterns)-1 {
					results = append(results, GlobResult{Path: pw.path})
					continue
				}
				idx = next + 1
			} else if next == len(dirPatterns)-1 {
				continue
			} else {
				idx = next + 1
			}
		}

		name := filepath.Base(pw.path)
		if dirPatterns[idx].MatchesWith(name, options) {
			if idx == len(dirPatterns)-1 {
				if !requireDir || pw.isDirectory {
					results = append(results, GlobResult{Path: pw.path})
				}
			} else {
				fillTodo(&todo, dirPatterns, idx+1, pw, options)
			}
		}
	}
	return results, nil
}

func fillTodo(todo *[]todoEntry, patterns []*Pattern, idx int, pw pathWrapper, options MatchOptions) {
	add := func(nextPW pathWrapper) {
		if idx+1 == len(patterns) {
			*todo = append(*todo, todoEntry{ok: true, path: nextPW, idx: -1})
		} else {
			fillTodo(todo, patterns, idx+1, nextPW, options)
		}
	}

	pat := patterns[idx]
	curdir := pw.path == "."

	if !pat.hasMetachars {
		s := pat.AsStr()
		special := s == "." || s == ".."
		nextPath := s
		if !curdir {
			nextPath = joinGlobPath(pw.path, s)
		}
		// Match glob 0.3.4: an empty interior component after a directory (e.g. res//*.txt)
		// joins as "res/" and continues; after "**" it matches no file name (res/**//*.txt).
		// Keep ancestor chain only for cycle detection under recursive **; literal
		// traversal like a/b/../c is always allowed unless it hits a real cycle.
		nextPW := pathWrapperFromPath(nextPath, pw.ancestors)
		if (special && pw.isDirectory) || (!special && existsOrSymlink(nextPath)) {
			add(nextPW)
		}
		return
	}

	if !pw.isDirectory {
		return
	}

	entries, err := os.ReadDir(pw.path)
	if err != nil {
		*todo = append(*todo, todoEntry{
			ok:  false,
			err: &GlobError{Path: pw.path, Err: err},
		})
		return
	}

	type childItem struct {
		pw   pathWrapper
		name string
	}
	children := make([]childItem, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if options.RequireLiteralLeadingDot && strings.HasPrefix(name, ".") {
			continue
		}
		childPath := name
		if !curdir {
			childPath = joinGlobPath(pw.path, name)
		}
		children = append(children, childItem{
			pw:   pathWrapperFromDirEntry(childPath, e, pw.ancestors),
			name: name,
		})
	}
	// Push in reverse order so popping yields alphabetical order (matching glob 0.3.4).
	sort.Slice(children, func(i, j int) bool {
		return children[i].name > children[j].name
	})
	for _, c := range children {
		*todo = append(*todo, todoEntry{ok: true, path: c.pw, idx: idx})
	}

	// Match special "." and ".." entries only when pattern begins with literal '.'.
	if len(pat.tokens) > 0 && pat.tokens[0].kind == tokChar && pat.tokens[0].ch == '.' {
		for _, special := range []string{".", ".."} {
			if pat.MatchesWith(special, options) {
				nextPath := joinGlobPath(pw.path, special)
				add(pathWrapperFromPath(nextPath, pw.ancestors))
			}
		}
	}
}

func existsOrSymlink(path string) bool {
	if _, err := os.Stat(path); err == nil {
		return true
	}
	if _, err := os.Lstat(path); err == nil {
		return true
	}
	return false
}

func isGlobSep(b byte, isWindows bool) bool {
	if b == '/' {
		return true
	}
	return isWindows && b == '\\'
}

func joinGlobPath(base, elem string) string {
	if base == "" {
		return elem
	}
	sep := string(filepath.Separator)
	if strings.HasSuffix(base, sep) || (runtime.GOOS == "windows" && strings.HasSuffix(base, "/")) {
		return base + elem
	}
	return base + sep + elem
}

// splitTerminatorSep mirrors Rust str::split_terminator(path::is_separator):
// preserves interior empty segments (e.g. "res/**//*.txt" -> ["res", "**", "", "*.txt"])
// and drops only a trailing empty segment after a terminal separator.
func splitTerminatorSep(s string, isWindows bool) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if isGlobSep(s[i], isWindows) {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func splitGlobRoot(pattern string, isWindows bool) (root, rest string, verbatimUnsupported bool) {
	if !isWindows {
		i := 0
		for i < len(pattern) && pattern[i] == '/' {
			i++
		}
		if i > 0 {
			return "/", pattern[i:], false
		}
		return "", pattern, false
	}
	// Windows prefixes.
	s := pattern
	if strings.HasPrefix(s, `\\?\UNC\`) || strings.HasPrefix(s, `\\?\unc\`) {
		return "", "", true
	}
	if len(s) >= 6 && strings.HasPrefix(s, `\\?\`) && isASCIIAlphaByte(s[4]) && s[5] == ':' {
		i := 6
		for i < len(s) && isGlobSep(s[i], true) {
			i++
		}
		return s[:i], s[i:], false
	}
	if strings.HasPrefix(s, `\\?\`) || strings.HasPrefix(s, `\\.\`) {
		return "", "", true
	}
	if strings.HasPrefix(s, `\\`) {
		after := s[2:]
		idx1 := strings.IndexAny(after, `\/`)
		if idx1 >= 0 {
			afterShare := after[idx1+1:]
			idx2 := strings.IndexAny(afterShare, `\/`)
			if idx2 < 0 {
				return s, "", false
			}
			pEnd := 2 + idx1 + 1 + idx2
			i := pEnd
			for i < len(s) && isGlobSep(s[i], true) {
				i++
			}
			return s[:i], s[i:], false
		}
	}
	if len(s) >= 2 && isASCIIAlphaByte(s[0]) && s[1] == ':' {
		i := 2
		for i < len(s) && isGlobSep(s[i], true) {
			i++
		}
		return s[:i], s[i:], false
	}
	i := 0
	for i < len(s) && isGlobSep(s[i], true) {
		i++
	}
	if i > 0 {
		return s[:i], s[i:], false
	}
	return "", s, false
}

func isASCIIAlphaByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
