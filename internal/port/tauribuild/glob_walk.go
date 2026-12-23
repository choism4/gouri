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
// Translated from glob 0.3.4 src/lib.rs (glob, glob_with, Paths::next,
// fill_todo, PathWrapper) for tauri-utils 2.10.4 resources.rs compatibility.

package tauribuild

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/port/glob"
	"github.com/choism4/gouri/internal/port/rustpath"
)

type globComponent struct {
	original     string
	compiled     *glob.Pattern
	isRecursive  bool
	hasMetachars bool
}

type globEntry struct {
	path  string
	isDir bool
}

type globTodoItem struct {
	entry globEntry
	idx   int // -1 represents Rust usize::MAX (already matched by fillTodo)
	err   error
}

func isHostSepByte(b byte) bool {
	if hostRustSystem() == rustpath.Windows {
		return b == '/' || b == '\\'
	}
	return b == '/'
}

// splitTerminatorHostSep mirrors Rust str::split_terminator(std::path::is_separator).
// It drops a trailing separator while preserving interior empty segments.
func splitTerminatorHostSep(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if isHostSepByte(s[i]) {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// fsJoin joins cwd and a relative path strictly for OS syscalls without calling
// filepath.Clean, preserving symlink-before-.. kernel resolution order.
func fsJoin(cwd, p string) string {
	sys := hostRustSystem()
	if cwd == "" || sys.IsAbsolute(p) || filepath.IsAbs(p) {
		return p
	}
	if p == "" {
		return ""
	}
	return sys.Join(cwd, p)
}

func globRootPrefix(pattern string) string {
	sys := hostRustSystem()
	it := sys.Components(pattern)
	rootLen := 0
	for {
		c, ok := it.Next()
		if !ok {
			break
		}
		if c.Kind != rustpath.PrefixComponent && c.Kind != rustpath.RootDir {
			break
		}
		// Advance past this component and any redundant separators following it.
		switch c.Kind {
		case rustpath.PrefixComponent:
			rootLen += len(c.Text)
		case rustpath.RootDir:
			if rootLen < len(pattern) && isHostSepByte(pattern[rootLen]) {
				rootLen++
			}
		}
	}
	for rootLen > 0 && rootLen < len(pattern) && isHostSepByte(pattern[rootLen]) {
		rootLen++
	}
	return pattern[:rootLen]
}

// globEntryFromPath mirrors glob::PathWrapper::from_path (follows symlinks).
func globEntryFromPath(cwd, p string) globEntry {
	info, err := os.Stat(fsJoin(cwd, p))
	return globEntry{path: p, isDir: err == nil && info.IsDir()}
}

func globEntryExistsOrSymlink(cwd, p string) bool {
	fp := fsJoin(cwd, p)
	if _, err := os.Stat(fp); err == nil {
		return true
	}
	_, err := os.Lstat(fp)
	return err == nil
}

// globWalk translates glob::glob(pattern) executed relative to cwd without
// calling os.Chdir. Options match glob::MatchOptions::new() with
// RequireLiteralSeparator: true.
func globWalk(cwd, pattern string) ([]string, error) {
	if _, err := glob.New(pattern); err != nil {
		return nil, err
	}
	sys := hostRustSystem()
	opts := glob.MatchOptions{
		CaseSensitive:           true,
		RequireLiteralSeparator: true,
	}

	root := globRootPrefix(pattern)
	scopePath := "."
	if root != "" {
		scopePath = root
	}
	scope := globEntryFromPath(cwd, scopePath)

	var rawParts []string
	if len(root) == len(pattern) {
		rawParts = []string{""}
	} else {
		rawParts = splitTerminatorHostSep(pattern[len(root):])
	}

	patterns := make([]globComponent, 0, len(rawParts))
	for _, part := range rawParts {
		compiled, err := glob.New(part)
		if err != nil {
			return nil, err
		}
		patterns = append(patterns, globComponent{
			original:     part,
			compiled:     compiled,
			isRecursive:  part == "**",
			hasMetachars: strings.ContainsAny(part, "*?["),
		})
	}

	requireDir := len(pattern) > 0 && isHostSepByte(pattern[len(pattern)-1])
	var todo []globTodoItem

	var fillTodo func(idx int, cur globEntry)
	joinLiteral := func(base, seg string) string {
		if base == "." {
			return seg
		}
		if seg == "" {
			return base
		}
		return sys.Join(base, seg)
	}
	add := func(idx int, next globEntry) {
		if idx+1 == len(patterns) {
			todo = append(todo, globTodoItem{entry: next, idx: -1})
		} else {
			fillTodo(idx+1, next)
		}
	}

	fillTodo = func(idx int, cur globEntry) {
		pat := patterns[idx]
		curdir := cur.path == "."
		if !pat.hasMetachars {
			s := pat.original
			special := s == "." || s == ".."
			var nextPath string
			if curdir {
				nextPath = s
			} else {
				nextPath = joinLiteral(cur.path, s)
			}
			next := globEntryFromPath(cwd, nextPath)
			if (special && cur.isDir) || (!special && globEntryExistsOrSymlink(cwd, nextPath)) {
				add(idx, next)
			}
			return
		}
		if !cur.isDir {
			return
		}
		entries, err := os.ReadDir(fsJoin(cwd, cur.path))
		if err != nil {
			todo = append(todo, globTodoItem{err: err})
			return
		}
		type child struct {
			name  string
			entry globEntry
		}
		children := make([]child, 0, len(entries))
		for _, de := range entries {
			name := de.Name()
			var cp string
			if curdir {
				cp = name
			} else {
				cp = joinLiteral(cur.path, name)
			}
			var isDir bool
			if de.Type()&os.ModeSymlink != 0 {
				info, serr := os.Stat(fsJoin(cwd, cp))
				isDir = serr == nil && info.IsDir()
			} else {
				isDir = de.IsDir()
			}
			children = append(children, child{name: name, entry: globEntry{path: cp, isDir: isDir}})
		}
		// Reverse sort so popping from the todo stack yields ascending alphabetical order.
		sort.Slice(children, func(i, j int) bool { return children[i].name > children[j].name })
		for _, ch := range children {
			todo = append(todo, globTodoItem{entry: ch.entry, idx: idx})
		}
		if strings.HasPrefix(pat.original, ".") {
			for _, special := range []string{".", ".."} {
				if pat.compiled.MatchesWith(special, opts) {
					add(idx, globEntryFromPath(cwd, joinLiteral(cur.path, special)))
				}
			}
		}
	}

	if len(patterns) > 0 {
		fillTodo(0, scope)
	}

	var results []string
	for len(todo) > 0 {
		item := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if item.err != nil {
			return nil, item.err
		}
		entry := item.entry
		idx := item.idx
		if idx == -1 {
			if requireDir && !entry.isDir {
				continue
			}
			results = append(results, entry.path)
			continue
		}
		if patterns[idx].isRecursive {
			next := idx
			for next+1 < len(patterns) && patterns[next+1].isRecursive {
				next++
			}
			if entry.isDir {
				fillTodo(next, entry)
				if next == len(patterns)-1 {
					results = append(results, entry.path)
					continue
				}
				idx = next + 1
			} else if next == len(patterns)-1 {
				continue
			} else {
				idx = next + 1
			}
		}
		name, ok := sys.FileName(entry.path)
		if !ok {
			continue
		}
		if patterns[idx].compiled.MatchesWith(name, opts) {
			if idx == len(patterns)-1 {
				if !requireDir || entry.isDir {
					results = append(results, entry.path)
				}
			} else {
				fillTodo(idx+1, entry)
			}
		}
	}
	return results, nil
}
