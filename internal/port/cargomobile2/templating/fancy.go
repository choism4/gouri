// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/templating/fancy.rs.
// Uses internal/port/toml (toml 1.0.6+spec-1.1.0).

package templating

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/cargomobile2/util/git"
	"github.com/choism4/gouri/internal/port/toml"
)

// FancyPackParseErrorKind tags FancyPackParseError.
type FancyPackParseErrorKind int

const (
	FancyParseReadFailed FancyPackParseErrorKind = iota
	FancyParseInvalidTOML
	FancyParseNoHomeDir
	FancyParseBaseFailed
)

// FancyPackParseError mirrors cargo_mobile2::templating::FancyPackParseError.
type FancyPackParseError struct {
	Kind FancyPackParseErrorKind
	Path string
	Err  error
}

func (e *FancyPackParseError) Error() string {
	switch e.Kind {
	case FancyParseReadFailed:
		return fmt.Sprintf("Failed to read remote template pack spec %s: %v", e.Path, e.Err)
	case FancyParseInvalidTOML:
		return fmt.Sprintf("Failed to parse remote template pack spec %s: %v", e.Path, e.Err)
	case FancyParseNoHomeDir:
		return e.Err.Error()
	default:
		return fmt.Sprintf("Failed to lookup base template pack: %v", e.Err)
	}
}

func (e *FancyPackParseError) Unwrap() error { return e.Err }

// FancyPackResolveErrorKind tags FancyPackResolveError.
type FancyPackResolveErrorKind int

const (
	FancyResolveSubmoduleFailed FancyPackResolveErrorKind = iota
	FancyResolvePackNotFound
)

// FancyPackResolveError mirrors cargo_mobile2::templating::FancyPackResolveError.
type FancyPackResolveError struct {
	Kind FancyPackResolveErrorKind
	Path string
	Err  error
}

func (e *FancyPackResolveError) Error() string {
	if e.Kind == FancyResolveSubmoduleFailed {
		return fmt.Sprintf("Failed to initialize submodule: %v", e.Err)
	}
	return fmt.Sprintf("Template pack wasn't found at %s", e.Path)
}

func (e *FancyPackResolveError) Unwrap() error { return e.Err }

// FancyPack mirrors cargo_mobile2::templating::FancyPack.
type FancyPack struct {
	Path      string
	Base      *Pack
	Submodule *git.Submodule
}

type rawSubmoduleTOML struct {
	Name   *string `toml:"name"`
	Remote string  `toml:"remote"`
	Path   string  `toml:"path"`
	LFS    bool    `toml:"lfs,default"`
}

type rawFancyPackTOML struct {
	Path      string            `toml:"path"`
	Base      *string           `toml:"base"`
	Submodule *rawSubmoduleTOML `toml:"submodule"`
}

// ParseFancyPack mirrors FancyPack::parse.
func ParseFancyPack(path string) (*FancyPack, error) {
	home, _ := util.HomeDir()
	return ParseFancyPackWithHome(path, home)
}

// ParseFancyPackWithHome parses a FancyPack TOML spec using internal/port/toml
// and an explicit home dir.
func ParseFancyPackWithHome(path, home string) (*FancyPack, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &FancyPackParseError{Kind: FancyParseReadFailed, Path: path, Err: err}
	}
	var raw rawFancyPackTOML
	if err := toml.Unmarshal(string(data), &raw); err != nil {
		return nil, &FancyPackParseError{Kind: FancyParseInvalidTOML, Path: path, Err: err}
	}
	var sub *git.Submodule
	if raw.Submodule != nil {
		sub = &git.Submodule{
			ExplicitName: raw.Submodule.Name,
			Remote:       raw.Submodule.Remote,
			Path:         raw.Submodule.Path,
			LFS:          raw.Submodule.LFS,
		}
	}
	joined := raw.Path
	if dir := filepath.Dir(path); dir != "." {
		joined = util.PrefixPath(dir, raw.Path)
	}
	realPath, err := util.ExpandHome(joined, home)
	if err != nil {
		return nil, &FancyPackParseError{Kind: FancyParseNoHomeDir, Err: err}
	}
	var basePack *Pack
	if raw.Base != nil {
		bp, err := Lookup(filepath.Dir(path), *raw.Base)
		if err != nil {
			return nil, &FancyPackParseError{Kind: FancyParseBaseFailed, Err: err}
		}
		basePack = &bp
	}
	return &FancyPack{
		Path:      realPath,
		Base:      basePack,
		Submodule: sub,
	}, nil
}

// SubmodulePath mirrors FancyPack::submodule_path.
func (f *FancyPack) SubmodulePath() (string, bool) {
	if f.Submodule == nil {
		return "", false
	}
	return f.Submodule.Path, true
}

// Resolve mirrors FancyPack::resolve.
func (f *FancyPack) Resolve(g git.Git, submoduleCommit *string, goos string) ([]string, error) {
	if f.Submodule != nil {
		if err := f.Submodule.Init(g, submoduleCommit, goos); err != nil {
			return nil, &FancyPackResolveError{Kind: FancyResolveSubmoduleFailed, Err: err}
		}
	}
	if _, err := os.Stat(f.Path); err != nil {
		return nil, &FancyPackResolveError{Kind: FancyResolvePackNotFound, Path: f.Path}
	}
	var paths []string
	if f.Base != nil {
		var subCommit *string
		bSub, bOK := f.Base.SubmodulePath()
		fSub, fOK := f.SubmodulePath()
		if bOK == fOK && bSub == fSub {
			subCommit = submoduleCommit
		}
		bp, err := f.Base.Resolve(g, subCommit, goos)
		if err != nil {
			return nil, err
		}
		paths = append(paths, bp...)
	}
	paths = append(paths, f.Path)
	return paths, nil
}
