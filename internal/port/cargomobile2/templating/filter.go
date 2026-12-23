// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/templating/filter.rs.
// Implements .gitignore matching for the Protected strategy without adding an
// external gitignore dependency.

package templating

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
)

// FilterError mirrors cargo_mobile2::templating::FilterError.
type FilterError struct {
	Path string
	Err  error
}

func (e *FilterError) Error() string {
	return fmt.Sprintf("App root directory %q couldn't be checked for emptiness: %v", e.Path, e.Err)
}

func (e *FilterError) Unwrap() error { return e.Err }

// FilterKind tags Filter.
type FilterKind int

const (
	FilterWildWest FilterKind = iota
	FilterProtected
)

type gitignoreRule struct {
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
}

// Filter mirrors cargo_mobile2::templating::Filter.
type Filter struct {
	Kind    FilterKind
	RootDir string
	rules   []gitignoreRule
}

// NewFilter mirrors Filter::new.
func NewFilter(rootDir string, freshlyMinted, dotFirstInitExists bool) (*Filter, error) {
	if freshlyMinted || dotFirstInitExists {
		return &Filter{Kind: FilterWildWest, RootDir: rootDir}, nil
	}
	giPath := filepath.Join(rootDir, ".gitignore")
	var rules []gitignoreRule
	if data, err := os.ReadFile(giPath); err == nil {
		rules = parseGitignore(string(data))
	}
	return &Filter{
		Kind:    FilterProtected,
		RootDir: rootDir,
		rules:   rules,
	}, nil
}

// Allow mirrors Filter::fun: WildWest allows every action; Protected allows
// only actions whose destination (or any parent directory) matches a .gitignore
// ignore rule.
func (f *Filter) Allow(action bicycle.Action) bool {
	if f.Kind == FilterWildWest {
		return true
	}
	rel, err := filepath.Rel(f.RootDir, action.Dest)
	if err != nil {
		return false
	}
	relSlash := filepath.ToSlash(rel)
	if relSlash == "." || strings.HasPrefix(relSlash, "../") {
		return false
	}
	return f.matchPathOrParents(relSlash, action.IsCreateDirectory())
}

func (f *Filter) matchPathOrParents(relSlash string, isDir bool) bool {
	parts := strings.Split(relSlash, "/")
	for i := 1; i <= len(parts); i++ {
		prefix := strings.Join(parts[:i], "/")
		dir := isDir || i < len(parts)
		if matched, ignored := f.matchSingle(prefix, dir); matched {
			if ignored {
				return true
			}
			// Negated match on this path only overrides rules for this path.
			if i == len(parts) {
				return false
			}
		}
	}
	return false
}

func (f *Filter) matchSingle(relSlash string, isDir bool) (matched bool, ignored bool) {
	base := path.Base(relSlash)
	for _, r := range f.rules {
		if r.dirOnly && !isDir {
			continue
		}
		var ok bool
		if r.anchored {
			ok = matchGlob(r.pattern, relSlash)
		} else {
			ok = matchGlob(r.pattern, base)
		}
		if ok {
			matched = true
			ignored = !r.negated
		}
	}
	return matched, ignored
}

func parseGitignore(content string) []gitignoreRule {
	var rules []gitignoreRule
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r := gitignoreRule{}
		if strings.HasPrefix(line, "!") {
			r.negated = true
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			r.dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		if strings.HasPrefix(line, "/") {
			r.anchored = true
			line = strings.TrimPrefix(line, "/")
		} else if strings.Contains(line, "/") {
			r.anchored = true
		}
		if line == "" {
			continue
		}
		r.pattern = line
		rules = append(rules, r)
	}
	return rules
}

func matchGlob(pattern, name string) bool {
	if strings.Contains(pattern, "**") {
		parts := strings.Split(pattern, "**")
		if len(parts) == 2 {
			pre := strings.TrimSuffix(parts[0], "/")
			suf := strings.TrimPrefix(parts[1], "/")
			if pre != "" && !strings.HasPrefix(name, pre) {
				return false
			}
			if suf == "" {
				return true
			}
			return strings.HasSuffix(name, suf) || matchGlob(suf, path.Base(name))
		}
	}
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}
