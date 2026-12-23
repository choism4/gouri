// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/resources.rs.
// Uses internal/port/glob (glob 0.3.4) for pattern matching during directory walks.

package tauriutils

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/port/glob"
)

// Error types matching tauri-utils 2.10.4 src/lib.rs Display strings.
type ResourcePathNotFoundError struct{ Path string }

func (e *ResourcePathNotFoundError) Error() string {
	return fmt.Sprintf("resource path `%s` doesn't exist", e.Path)
}

type GlobPathNotFoundError struct{ Pattern string }

func (e *GlobPathNotFoundError) Error() string {
	return fmt.Sprintf("glob pattern %s path not found or didn't match any files.", e.Pattern)
}

type NotAllowedToWalkDirError struct{ Path string }

func (e *NotAllowedToWalkDirError) Error() string {
	return fmt.Sprintf("could not walk directory `%s`, try changing `allow_walk` to true on the `ResourcePaths` constructor.", e.Path)
}

// Resource holds a resolved source path and bundle target path.
type Resource struct {
	Path   string
	Target string
}

// splitComponents mimics Rust Path::components() on Unix (and basic Windows drive prefixes).
func splitComponents(p string, isWindows bool) (prefix string, hasRoot bool, parts []string) {
	if isWindows {
		if len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' {
			prefix = p[:2]
			p = p[2:]
		}
		p = strings.ReplaceAll(p, "\\", "/")
	}
	if strings.HasPrefix(p, "/") {
		hasRoot = true
		p = strings.TrimLeft(p, "/")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." {
			continue
		}
		parts = append(parts, seg)
	}
	return prefix, hasRoot, parts
}

// ResourceRelPath mirrors tauri_utils::resources::resource_relpath.
func ResourceRelPath(path string) string {
	return resourceRelPathForOS(path, runtime.GOOS == "windows")
}

func resourceRelPathForOS(path string, isWindows bool) string {
	_, hasRoot, parts := splitComponents(path, isWindows)
	var dest []string
	if hasRoot {
		dest = append(dest, "_root_")
	}
	for _, seg := range parts {
		if seg == ".." {
			dest = append(dest, "_up_")
		} else {
			dest = append(dest, seg)
		}
	}
	return filepath.Join(dest...)
}

func normalizePath(path string) string {
	prefix, hasRoot, parts := splitComponents(path, runtime.GOOS == "windows")
	if !hasRoot && prefix == "" && len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(prefix)
	if hasRoot {
		b.WriteByte(filepath.Separator)
	}
	for i, seg := range parts {
		if i > 0 {
			b.WriteByte(filepath.Separator)
		}
		b.WriteString(seg)
	}
	return b.String()
}

// ExternalBinaries mirrors tauri_utils::resources::external_binaries.
func ExternalBinaries(externalBinaries []string, targetTriple string, isWindows bool) []string {
	ext := ""
	if isWindows {
		ext = ".exe"
	}
	out := make([]string, len(externalBinaries))
	for i, p := range externalBinaries {
		out[i] = fmt.Sprintf("%s-%s%s", p, targetTriple, ext)
	}
	return out
}

type patternEntry struct {
	pattern string
	hasDest bool
	dest    string
}

// ResourcePaths iterates resource source paths and targets matching ResourcePaths.
type ResourcePaths struct {
	entries        []patternEntry
	isMap          bool
	allowWalk      bool
	idx            int
	currentDest    string
	hasCurrentDest bool
	currentMode    int // 0=none, 1=walk, 2=glob
	currentPattern string
	queue          []string
	rerunIfChanged []string
	done           bool
}

// NewResourcePaths mirrors ResourcePaths::new.
func NewResourcePaths(patterns []string, allowWalk bool) *ResourcePaths {
	entries := make([]patternEntry, len(patterns))
	for i, p := range patterns {
		entries[i] = patternEntry{pattern: p}
	}
	return &ResourcePaths{entries: entries, allowWalk: allowWalk}
}

// NewResourcePathsFromMap mirrors ResourcePaths::from_map.
// Keys are sorted for deterministic iteration order (Rust HashMap order is unspecified).
func NewResourcePathsFromMap(patterns map[string]string, allowWalk bool) *ResourcePaths {
	keys := make([]string, 0, len(patterns))
	for k := range patterns {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	entries := make([]patternEntry, len(keys))
	for i, k := range keys {
		entries[i] = patternEntry{pattern: k, hasDest: true, dest: patterns[k]}
	}
	return &ResourcePaths{entries: entries, isMap: true, allowWalk: allowWalk}
}

// RerunIfChanged returns walked/globbed paths discovered during iteration.
func (r *ResourcePaths) RerunIfChanged() []string {
	return r.rerunIfChanged
}

// Collect gathers all resources and errors in iteration order.
func (r *ResourcePaths) Collect() ([]Resource, []error) {
	var res []Resource
	var errs []error
	for {
		item, err, ok := r.Next()
		if !ok {
			break
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		res = append(res, item)
	}
	return res, errs
}

// Next yields the next Resource or error, or ok=false when exhausted.
func (r *ResourcePaths) Next() (Resource, error, bool) {
	for {
		if r.currentMode != 0 {
			res, err, ok := r.nextCurrent()
			if ok {
				return res, err, true
			}
			r.currentMode = 0
			r.queue = nil
		}
		if r.idx >= len(r.entries) {
			r.done = true
			return Resource{}, nil, false
		}
		e := r.entries[r.idx]
		r.idx++
		r.hasCurrentDest = e.hasDest
		if e.hasDest {
			r.currentDest = ResourceRelPath(e.dest)
		} else {
			r.currentDest = ""
		}

		if strings.Contains(e.pattern, "*") {
			base := fixedGlobPrefix(e.pattern)
			r.rerunIfChanged = append(r.rerunIfChanged, base)
			matches, err := globWalkPaths(e.pattern)
			if err != nil {
				return Resource{}, err, true
			}
			r.currentMode = 2
			r.queue = matches
			res, err, ok := r.nextCurrent()
			if ok {
				return res, err, true
			}
			r.currentMode = 0
			r.queue = nil
			return Resource{}, &GlobPathNotFoundError{Pattern: e.pattern}, true
		}

		p := normalizePath(e.pattern)
		r.rerunIfChanged = append(r.rerunIfChanged, p)
		info, err := os.Stat(p)
		if err == nil && info.IsDir() {
			if !r.allowWalk {
				return Resource{}, &NotAllowedToWalkDirError{Path: p}, true
			}
			items, werr := walkDirNoFollow(p)
			if werr != nil {
				return Resource{}, werr, true
			}
			r.currentMode = 1
			if r.isMap {
				r.currentPattern = p
			} else {
				r.currentPattern = ""
			}
			r.queue = items
			// If empty directory, continue to next pattern.
			continue
		}
		res, rerr := r.resourceFromPath(p)
		return res, rerr, true
	}
}

func (r *ResourcePaths) nextCurrent() (Resource, error, bool) {
	for len(r.queue) > 0 {
		entry := r.queue[0]
		r.queue = r.queue[1:]
		info, err := os.Stat(entry)
		if err != nil {
			// File vanished while walking: match resource_from_path behavior.
			return Resource{}, &ResourcePathNotFoundError{Path: normalizePath(entry)}, true
		}
		if info.IsDir() {
			continue
		}
		res, rerr := r.resourceFromPath(normalizePath(entry))
		return res, rerr, true
	}
	return Resource{}, nil, false
}

func (r *ResourcePaths) resourceFromPath(path string) (Resource, error) {
	if _, err := os.Stat(path); err != nil {
		return Resource{}, &ResourcePathNotFoundError{Path: path}
	}
	var target string
	if r.hasCurrentDest {
		switch r.currentMode {
		case 1: // Walk
			if r.currentPattern != "" {
				if rel, err := filepath.Rel(r.currentPattern, path); err == nil && !strings.HasPrefix(rel, "..") {
					target = filepath.Join(r.currentDest, rel)
				} else {
					target = filepath.Join(r.currentDest, path)
				}
			} else {
				target = filepath.Join(r.currentDest, path)
			}
		case 2: // Glob
			target = filepath.Join(r.currentDest, filepath.Base(path))
		default:
			if r.currentDest == "" {
				target = filepath.Base(path)
			} else {
				target = r.currentDest
			}
		}
	} else {
		target = ResourceRelPath(path)
	}
	return Resource{Path: path, Target: target}, nil
}

func fixedGlobPrefix(pattern string) string {
	prefix, hasRoot, parts := splitComponents(pattern, runtime.GOOS == "windows")
	var kept []string
	for _, seg := range parts {
		if strings.Contains(seg, "*") {
			break
		}
		kept = append(kept, seg)
	}
	if prefix == "" && !hasRoot && len(kept) == 0 {
		return "."
	}
	var b strings.Builder
	b.WriteString(prefix)
	if hasRoot {
		b.WriteByte(filepath.Separator)
	}
	for i, seg := range kept {
		if i > 0 {
			b.WriteByte(filepath.Separator)
		}
		b.WriteString(seg)
	}
	return b.String()
}

// walkDirNoFollow walks root without following directory symlinks (avoiding cycles),
// matching walkdir::WalkDir::new(root) default follow_links(false).
func walkDirNoFollow(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	return out, err
}

// globWalkPaths expands pattern using internal/port/glob (glob 0.3.4) matching semantics
// without following directory symlinks (preventing symlink cycles).
func globWalkPaths(pattern string) ([]string, error) {
	compiled, err := glob.New(pattern)
	if err != nil {
		return nil, err
	}
	opts := glob.MatchOptions{
		CaseSensitive:            true,
		RequireLiteralSeparator:  false,
		RequireLiteralLeadingDot: false,
	}
	base := fixedGlobPrefix(pattern)
	if _, err := os.Stat(base); err != nil {
		return nil, nil
	}
	var matches []string
	err = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == base && base == "." {
			return nil
		}
		cand := p
		if base == "." {
			cand = strings.TrimPrefix(cand, "./")
		}
		if compiled.MatchesWith(cand, opts) {
			matches = append(matches, cand)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	return matches, nil
}
