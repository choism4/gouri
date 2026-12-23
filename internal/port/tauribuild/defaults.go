// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/port/glob"
	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/toml"
)

const globalAPIScriptPathKey = "GLOBAL_API_SCRIPT_PATH"

// GlobalAPIScriptFileListPath matches tauri_utils::plugin::GLOBAL_API_SCRIPT_FILE_LIST_PATH.
const GlobalAPIScriptFileListPath = "__global-api-script.js"

func hostRustSystem() rustpath.System {
	if runtime.GOOS == "windows" {
		return rustpath.Windows
	}
	return rustpath.Unix
}

// rustSystemFor selects Unix or Windows semantics based on path style when testing
// cross-OS strings, falling back to the host OS system.
func rustSystemFor(p string) rustpath.System {
	if strings.Contains(p, `\`) && !strings.Contains(p, "/") {
		return rustpath.Windows
	}
	if strings.Contains(p, "/") && !strings.Contains(p, `\`) {
		return rustpath.Unix
	}
	return hostRustSystem()
}

// rustJoin joins base and tail using internal/port/rustpath semantics so an
// absolute tail replaces base instead of being doubled.
func rustJoin(base, tail string) string {
	sys := hostRustSystem()
	if tail != "" && rustSystemFor(tail).IsAbsolute(tail) {
		return tail
	}
	if base != "" && !strings.Contains(base, "/") && strings.Contains(base, `\`) {
		sys = rustpath.Windows
	}
	return sys.Join(base, tail)
}

// defaultJSONCodec adapts internal/port/serdejson and tauriutils.DecodeConfigValue.
type defaultJSONCodec struct{}

func (defaultJSONCodec) ParseValue(raw string) (any, error) {
	v, err := serdejson.Parse([]byte(raw))
	if err != nil {
		return nil, err
	}
	return serdejson.Generic(v), nil
}

func (defaultJSONCodec) DecodeConfig(val any) (tauriutils.Config, error) {
	return tauriutils.DecodeConfigValue(val)
}

func (defaultJSONCodec) Marshal(v any) (string, error) {
	return serdejson.Marshal(v)
}

// defaultTOMLParser adapts internal/port/toml to acl.TOMLParser by decoding
// parsed TOML tables through JSON so acl json tags and custom unmarshalers apply.
type defaultTOMLParser struct{}

func (defaultTOMLParser) ParseTOML(data []byte, dst any) error {
	tbl, err := toml.Parse(string(data))
	if err != nil {
		return err
	}
	s, err := serdejson.Marshal(tomlValueToAny(tbl))
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(s), dst)
}

func tomlValueToAny(v toml.Value) any {
	switch x := v.(type) {
	case toml.StringValue:
		return string(x)
	case toml.IntegerValue:
		return int64(x)
	case toml.FloatValue:
		return float64(x)
	case toml.BooleanValue:
		return bool(x)
	case toml.DatetimeValue:
		return toml.Datetime(x).String()
	case *toml.ArrayValue:
		out := make([]any, len(x.Items))
		for i, item := range x.Items {
			out[i] = tomlValueToAny(item)
		}
		return out
	case *toml.Table:
		out := make(map[string]any, x.Len())
		for _, e := range x.Entries() {
			out[e.Key] = tomlValueToAny(e.Value)
		}
		return out
	default:
		return nil
	}
}

// defaultGlobPathFinder matches filesystem paths using internal/port/glob with
// glob::glob semantics (CaseSensitive: true, RequireLiteralSeparator: true),
// resolving relative patterns against cwd rather than process CWD.
type defaultGlobPathFinder struct {
	cwd string
}

func (f defaultGlobPathFinder) GlobPaths(pattern string) ([]string, error) {
	pat := pattern
	isAbs := hostRustSystem().IsAbsolute(pattern) || filepath.IsAbs(pattern)
	if !isAbs && f.cwd != "" {
		pat = rustJoin(f.cwd, pattern)
	}
	// Collapse redundant "/./" segments (e.g. "<cwd>/./capabilities/**/*") so
	// glob.MatchesWith aligns with filepath.WalkDir's cleaned paths.
	patSlash := path.Clean(filepath.ToSlash(pat))

	walkRoot := f.cwd
	if walkRoot == "" {
		walkRoot = "."
	}
	if idx := strings.IndexAny(patSlash, "*?["); idx >= 0 {
		prefix := patSlash[:idx]
		if slash := strings.LastIndexByte(prefix, '/'); slash >= 0 {
			walkRoot = filepath.FromSlash(prefix[:slash+1])
		}
	} else {
		walkRoot = filepath.FromSlash(patSlash)
	}
	if _, err := os.Stat(walkRoot); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	compiled, err := glob.New(patSlash)
	if err != nil {
		return nil, err
	}
	opts := glob.MatchOptions{
		CaseSensitive:           true,
		RequireLiteralSeparator: true,
	}
	var matches []string
	err = filepath.WalkDir(walkRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if compiled.MatchesWith(filepath.ToSlash(path), opts) {
			matches = append(matches, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	return matches, nil
}

// resourceRelpath translates tauri_utils::resources::resource_relpath
// (tauri-utils 2.10.4 src/resources.rs:17-29) using internal/port/rustpath.
func resourceRelpath(p string) string {
	sys := rustSystemFor(p)
	it := sys.Components(p)
	var out string
	for {
		c, ok := it.Next()
		if !ok {
			break
		}
		switch c.Kind {
		case rustpath.PrefixComponent, rustpath.CurDir:
		case rustpath.RootDir:
			out = sys.Join(out, "_root_")
		case rustpath.ParentDir:
			out = sys.Join(out, "_up_")
		case rustpath.Normal:
			out = sys.Join(out, c.Text)
		}
	}
	return out
}

// normalizeRustPath translates tauri_utils::resources::normalize
// (tauri-utils 2.10.4 src/resources.rs:31-42) using internal/port/rustpath.
func normalizeRustPath(p string) string {
	sys := rustSystemFor(p)
	it := sys.Components(p)
	var out string
	for {
		c, ok := it.Next()
		if !ok {
			break
		}
		switch c.Kind {
		case rustpath.PrefixComponent, rustpath.RootDir:
			out = sys.Join(out, c.Text)
		case rustpath.CurDir:
		case rustpath.ParentDir:
			out = sys.Join(out, "..")
		case rustpath.Normal:
			out = sys.Join(out, c.Text)
		}
	}
	return out
}

// defaultResourceResolver implements tauri_utils::resources::{external_binaries, ResourcePaths}
// (tauri-utils 2.10.4 src/resources.rs:45-305).
type defaultResourceResolver struct {
	cwd string
}

func (r defaultResourceResolver) ExternalBinaries(paths []string, targetTriple string, target tauriutils.Target) []string {
	out := make([]string, len(paths))
	ext := ""
	if target == tauriutils.TargetWindows {
		ext = ".exe"
	}
	for i, p := range paths {
		out[i] = p + "-" + targetTriple + ext
	}
	return out
}

func (r defaultResourceResolver) ResolvePaths(patterns []string, allowWalk bool) (ResolvedResources, error) {
	var res ResolvedResources
	for _, pat := range patterns {
		if err := r.resolveOne(pat, "", false, allowWalk, &res); err != nil {
			return ResolvedResources{}, err
		}
	}
	return res, nil
}

func (r defaultResourceResolver) ResolveMap(mapping map[string]string, allowWalk bool) (ResolvedResources, error) {
	keys := make([]string, 0, len(mapping))
	for k := range mapping {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var res ResolvedResources
	for _, src := range keys {
		if err := r.resolveOne(src, mapping[src], true, allowWalk, &res); err != nil {
			return ResolvedResources{}, err
		}
	}
	return res, nil
}

func (r defaultResourceResolver) resolveOne(pattern, dest string, hasDest, allowWalk bool, out *ResolvedResources) error {
	var destRel string
	if hasDest {
		destRel = resourceRelpath(dest)
	}
	sys := rustSystemFor(pattern)

	if strings.Contains(pattern, "*") {
		// Watch the fixed directory prefix before the first wildcard component.
		var base string
		it := sys.Components(pattern)
		for {
			c, ok := it.Next()
			if !ok {
				break
			}
			if strings.Contains(c.Text, "*") {
				break
			}
			base = sys.Join(base, c.Text)
		}
		if base == "" {
			base = "."
		}
		out.RerunIfChanged = append(out.RerunIfChanged, base)

		finder := defaultGlobPathFinder{cwd: r.cwd}
		matches, err := finder.GlobPaths(pattern)
		if err != nil {
			return err
		}
		// Match ResourcePathsIter::next_pattern: keep non-directory matches and
		// error with GlobPathNotFound if none exist.
		matchedCount := 0
		isAbsPat := hostRustSystem().IsAbsolute(pattern) || filepath.IsAbs(pattern)
		for _, m := range matches {
			info, err := os.Stat(m)
			if err != nil {
				return err
			}
			if info.IsDir() {
				continue
			}
			matchedCount++
			entryPath := m
			if !isAbsPat && r.cwd != "" {
				if rel, err := filepath.Rel(r.cwd, m); err == nil {
					entryPath = rel
				}
			}
			entryNorm := normalizeRustPath(entryPath)
			var target string
			if hasDest {
				baseName, _ := rustSystemFor(entryNorm).FileName(entryNorm)
				target = rustJoin(destRel, baseName)
			} else {
				target = resourceRelpath(entryNorm)
			}
			out.Entries = append(out.Entries, ResourceEntry{SourcePath: entryNorm, TargetPath: target})
		}
		if matchedCount == 0 {
			return fmt.Errorf("glob path not found: %s", pattern)
		}
		return nil
	}

	normPat := normalizeRustPath(pattern)
	out.RerunIfChanged = append(out.RerunIfChanged, normPat)
	full := normPat
	if r.cwd != "" && !hostRustSystem().IsAbsolute(normPat) && !filepath.IsAbs(normPat) {
		full = rustJoin(r.cwd, normPat)
	}
	info, err := os.Stat(full)
	if err != nil {
		return fmt.Errorf("resource path %q doesn't exist: %w", normPat, err)
	}
	if info.IsDir() {
		if !allowWalk {
			return fmt.Errorf("not allowed to walk directory %q", normPat)
		}
		return filepath.WalkDir(full, func(walkPath string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(full, walkPath)
			if err != nil {
				return err
			}
			entryNorm := normalizeRustPath(rustJoin(normPat, rel))
			var target string
			if hasDest {
				target = rustJoin(destRel, rel)
			} else {
				target = resourceRelpath(entryNorm)
			}
			out.Entries = append(out.Entries, ResourceEntry{SourcePath: entryNorm, TargetPath: target})
			return nil
		})
	}

	var target string
	if hasDest {
		if destRel == "" {
			// Match tauri-utils src/resources.rs:226-237: empty dest keeps basename.
			baseName, _ := rustSystemFor(normPat).FileName(normPat)
			target = baseName
		} else {
			target = destRel
		}
	} else {
		target = resourceRelpath(normPat)
	}
	out.Entries = append(out.Entries, ResourceEntry{SourcePath: normPat, TargetPath: target})
	return nil
}

// collectGlobalAPIScripts collects DEP_TAURI_GLOBAL_API_SCRIPT_PATH (inserted first)
// and all other DEP_*_GLOBAL_API_SCRIPT_PATH values (sorted by env key for determinism).
// Matches tauri_utils::plugin::save_global_api_scripts_paths.
func collectGlobalAPIScripts(env Env) []string {
	var tauriScript string
	hasTauri := false
	type kvPair struct {
		key string
		val string
	}
	var others []kvPair
	tauriKey := "DEP_TAURI_" + globalAPIScriptPathKey
	for _, entry := range env.ListEnv() {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if k == tauriKey {
			tauriScript = v
			hasTauri = true
		} else if strings.HasPrefix(k, "DEP_") && strings.HasSuffix(k, globalAPIScriptPathKey) {
			others = append(others, kvPair{key: k, val: v})
		}
	}
	sort.Slice(others, func(i, j int) bool { return others[i].key < others[j].key })

	scripts := make([]string, 0, len(others)+1)
	if hasTauri {
		scripts = append(scripts, tauriScript)
	}
	for _, o := range others {
		scripts = append(scripts, o.val)
	}
	return scripts
}

func defaultSaveGlobalAPIScriptsPaths(outDir, writeRoot string, scripts []string, codec JSONCodec) error {
	if scripts == nil {
		scripts = []string{}
	}
	path, err := safeJoinUnder(writeRoot, rustJoin(outDir, GlobalAPIScriptFileListPath))
	if err != nil {
		return err
	}
	encoded, err := codec.Marshal(scripts)
	if err != nil {
		return fmt.Errorf("failed to serialize global API script paths: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("failed to write global API script: %w", err)
	}
	if err := tauriutils.WriteIfChanged(path, []byte(encoded)); err != nil {
		return fmt.Errorf("failed to write global API script: %w", err)
	}
	return nil
}

// copyFileIfChanged copies from to to (strictly inside writeRoot), preserving
// regular file permission bits (including 0755 executable bits) and skipping
// the write when the destination already has identical bytes and mode.
func copyFileIfChanged(from, to, writeRoot string) error {
	srcInfo, err := os.Stat(from)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%q does not exist", from)
		}
		return err
	}
	if !srcInfo.Mode().IsRegular() {
		return fmt.Errorf("%q is not a file", from)
	}
	safeTo, err := ensureWithinRoot(writeRoot, to)
	if err != nil {
		return err
	}
	srcMode := srcInfo.Mode().Perm()
	srcData, err := os.ReadFile(from)
	if err != nil {
		return err
	}

	if dstInfo, err := os.Stat(safeTo); err == nil && dstInfo.Mode().IsRegular() {
		if dstData, readErr := os.ReadFile(safeTo); readErr == nil && bytes.Equal(dstData, srcData) {
			if dstInfo.Mode().Perm() == srcMode {
				return nil
			}
			return os.Chmod(safeTo, srcMode)
		}
	}

	if err := os.MkdirAll(filepath.Dir(safeTo), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(safeTo, srcData, srcMode); err != nil {
		return err
	}
	return os.Chmod(safeTo, srcMode)
}

// copyDirIfChanged syncs directory from into to (strictly inside writeRoot)
// without deleting unchanged files or stripping executable permissions.
func copyDirIfChanged(from, to, writeRoot string) error {
	safeTo, err := ensureWithinRoot(writeRoot, to)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(safeTo, 0o755); err != nil {
		return err
	}

	seen := make(map[string]struct{})
	err = filepath.WalkDir(from, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if rel != "." {
			seen[rel] = struct{}{}
		}
		destPath := filepath.Join(safeTo, rel)
		if _, err := ensureWithinRoot(writeRoot, destPath); err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if curTarget, err := os.Readlink(destPath); err == nil && curTarget == linkTarget {
				return nil
			}
			_ = os.Remove(destPath)
			return os.Symlink(linkTarget, destPath)
		}
		if d.IsDir() {
			return os.MkdirAll(destPath, 0o755)
		}
		return copyFileIfChanged(path, destPath, writeRoot)
	})
	if err != nil {
		return err
	}

	// Remove stale entries inside safeTo that no longer exist in from.
	var toRemove []string
	_ = filepath.WalkDir(safeTo, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == safeTo {
			return nil
		}
		rel, err := filepath.Rel(safeTo, path)
		if err != nil {
			return nil
		}
		if _, ok := seen[rel]; !ok {
			toRemove = append(toRemove, path)
			if d.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	for _, p := range toRemove {
		if _, err := ensureWithinRoot(writeRoot, p); err == nil {
			_ = os.RemoveAll(p)
		}
	}
	return nil
}

// copyFileIfChangedRaw is used only for internal copies where writeRoot was already verified.
func copyFileIfChangedRaw(from, to, writeRoot string) error {
	return copyFileIfChanged(from, to, writeRoot)
}

func validateSafeSegment(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return errors.New("invalid path segment: " + name)
	}
	return nil
}
