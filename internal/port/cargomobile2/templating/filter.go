// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/templating/filter.rs.
// Delegates .gitignore matching to internal/port/gitignore (ignore 0.4.33 /
// globset 0.4.20).

package templating

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"

	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/gitignore"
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

// pathMatcher abstracts *gitignore.Gitignore so unit tests can inject load or
// match errors without relying on invalid host filesystem state.
type pathMatcher interface {
	IsEmpty() bool
	NumIgnores() uint64
	MatchedPathOrAnyParentsChecked(path string, isDir bool) (gitignore.Match, error)
}

type gitignoreLoader func(gitignorePath string, windowsSeparators bool) (pathMatcher, []error)

func defaultGitignoreLoader(gitignorePath string, windowsSeparators bool) (pathMatcher, []error) {
	return gitignore.New(gitignorePath, windowsSeparators)
}

// Filter mirrors cargo_mobile2::templating::Filter.
type Filter struct {
	Kind        FilterKind
	RootDir     string
	unprotected pathMatcher
}

// NewFilter mirrors Filter::new.
func NewFilter(rootDir string, freshlyMinted, dotFirstInitExists bool) (*Filter, error) {
	return NewFilterForOS(rootDir, freshlyMinted, dotFirstInitExists, runtime.GOOS)
}

// NewFilterForOS mirrors Filter::new for an explicit GOOS, passing the host
// separator flag (`goos == "windows"`) to internal/port/gitignore.
func NewFilterForOS(rootDir string, freshlyMinted, dotFirstInitExists bool, goos string) (*Filter, error) {
	return newFilterWithLoader(rootDir, freshlyMinted, dotFirstInitExists, goos, defaultGitignoreLoader)
}

func newFilterWithLoader(rootDir string, freshlyMinted, dotFirstInitExists bool, goos string, load gitignoreLoader) (*Filter, error) {
	if freshlyMinted {
		slog.Info("config freshly minted, so we're assuming a brand new project; using `WildWest` filtering strategy")
		return &Filter{Kind: FilterWildWest, RootDir: rootDir}, nil
	}
	if dotFirstInitExists {
		slog.Info("`.first-init` exists, so we're assuming a brand new project; using `WildWest` filtering strategy")
		return &Filter{Kind: FilterWildWest, RootDir: rootDir}, nil
	}
	slog.Info("existing config loaded, so we're assuming an existing project; using `Protected` filtering strategy")
	giPath := filepath.Join(rootDir, ".gitignore")
	unprotected, errs := load(giPath, goos == "windows")
	if len(errs) > 0 {
		for _, err := range errs {
			slog.Error("error loading .gitignore; ignoring nothing so existing files stay protected", "path", giPath, "err", err)
		}
		return &Filter{Kind: FilterProtected, RootDir: rootDir, unprotected: nil}, nil
	}
	if unprotected == nil || unprotected.IsEmpty() {
		slog.Warn("no ignore entries were parsed; project generation will more or less be a no-op", "path", giPath)
	} else {
		slog.Info("ignore entries parsed from .gitignore", "count", unprotected.NumIgnores(), "path", giPath)
	}
	return &Filter{
		Kind:        FilterProtected,
		RootDir:     rootDir,
		unprotected: unprotected,
	}, nil
}

// Allow mirrors Filter::fun: WildWest allows every action; Protected allows
// only actions excluded from version control per ignore::Gitignore::matched_path_or_any_parents.
func (f *Filter) Allow(action bicycle.Action) bool {
	if f.Kind == FilterWildWest {
		return true
	}
	if f.unprotected == nil {
		return false
	}
	m, err := f.unprotected.MatchedPathOrAnyParentsChecked(action.Dest, action.IsCreateDirectory())
	if err != nil {
		return false
	}
	return m.IsIgnore()
}
