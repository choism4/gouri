// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/templating/mod.rs.

package templating

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/cargomobile2/util/git"
)

var brainiumPacks = []string{"brainstorm"}

// PlatformPackDir mirrors templating::platform_pack_dir.
func PlatformPackDir() (string, error) {
	dir, err := util.InstallDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "templates", "platforms"), nil
}

// AppPackDir mirrors templating::app_pack_dir.
func AppPackDir() (string, error) {
	dir, err := util.InstallDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "templates", "apps"), nil
}

// LookupErrorKind tags LookupError.
type LookupErrorKind int

const (
	LookupErrNoHomeDir LookupErrorKind = iota
	LookupErrMissingPack
	LookupErrFancyPackParseFailed
)

// LookupError mirrors cargo_mobile2::templating::LookupError.
type LookupError struct {
	Kind      LookupErrorKind
	Name      string
	TriedTOML string
	Tried     string
	Err       error
}

func (e *LookupError) Error() string {
	switch e.Kind {
	case LookupErrNoHomeDir:
		return e.Err.Error()
	case LookupErrMissingPack:
		return fmt.Sprintf("Didn't find %s template pack at %s or %s", e.Name, e.TriedTOML, e.Tried)
	default:
		return e.Err.Error()
	}
}

func (e *LookupError) Unwrap() error { return e.Err }

// PackKind tags Pack.
type PackKind int

const (
	PackSimple PackKind = iota
	PackFancy
)

// Pack mirrors cargo_mobile2::templating::Pack.
type Pack struct {
	Kind  PackKind
	Path  string
	Fancy *FancyPack
}

// Lookup mirrors Pack::lookup.
func Lookup(dir, name string) (Pack, error) {
	tomlPath := util.PrefixPath(dir, name+".toml")
	plainPath := util.PrefixPath(dir, name)
	var chosen string
	if _, err := os.Stat(tomlPath); err == nil {
		chosen = tomlPath
	} else if _, err := os.Stat(plainPath); err == nil {
		chosen = plainPath
	} else {
		return Pack{}, &LookupError{
			Kind:      LookupErrMissingPack,
			Name:      name,
			TriedTOML: tomlPath,
			Tried:     plainPath,
		}
	}
	if filepath.Ext(chosen) == ".toml" {
		fp, err := ParseFancyPack(chosen)
		if err != nil {
			return Pack{}, &LookupError{Kind: LookupErrFancyPackParseFailed, Err: err}
		}
		return Pack{Kind: PackFancy, Fancy: fp}, nil
	}
	return Pack{Kind: PackSimple, Path: chosen}, nil
}

// LookupPlatform mirrors Pack::lookup_platform.
func LookupPlatform(name string) (Pack, error) {
	dir, err := PlatformPackDir()
	if err != nil {
		return Pack{}, &LookupError{Kind: LookupErrNoHomeDir, Err: err}
	}
	return Lookup(dir, name)
}

// LookupApp mirrors Pack::lookup_app.
func LookupApp(name string) (Pack, error) {
	dir, err := AppPackDir()
	if err != nil {
		return Pack{}, &LookupError{Kind: LookupErrNoHomeDir, Err: err}
	}
	return Lookup(dir, name)
}

// ExpectLocal mirrors Pack::expect_local (returns error instead of panicking on Fancy).
func (p Pack) ExpectLocal() (string, error) {
	if p.Kind == PackSimple {
		return p.Path, nil
	}
	return "", fmt.Errorf("developer error: called ExpectLocal on a PackFancy")
}

// SubmodulePath mirrors Pack::submodule_path.
func (p Pack) SubmodulePath() (string, bool) {
	if p.Kind == PackFancy && p.Fancy != nil {
		return p.Fancy.SubmodulePath()
	}
	return "", false
}

// Resolve mirrors Pack::resolve.
func (p Pack) Resolve(g git.Git, submoduleCommit *string, goos string) ([]string, error) {
	if p.Kind == PackSimple {
		return []string{p.Path}, nil
	}
	return p.Fancy.Resolve(g, submoduleCommit, goos)
}

// ListErrorKind tags ListError.
type ListErrorKind int

const (
	ListErrNoHomeDir ListErrorKind = iota
	ListErrDirReadFailed
)

// ListError mirrors cargo_mobile2::templating::ListError.
type ListError struct {
	Kind ListErrorKind
	Dir  string
	Err  error
}

func (e *ListError) Error() string {
	switch e.Kind {
	case ListErrNoHomeDir:
		return e.Err.Error()
	default:
		return fmt.Sprintf("Failed to read directory %q: %v", e.Dir, e.Err)
	}
}

func (e *ListError) Unwrap() error { return e.Err }

func isBrainiumPack(name string) bool {
	for _, b := range brainiumPacks {
		if b == name {
			return true
		}
	}
	return false
}

// rustFileStem mirrors Rust std::path::Path::file_stem (keeps leading-dot names like ".name").
func rustFileStem(name string) string {
	if name == "" || name == "." || name == ".." {
		return ""
	}
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return name
	}
	return name[:dot]
}

// ListAppPacksIn mirrors cargo_mobile2::templating::list_app_packs for an explicit dir.
func ListAppPacksIn(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, &ListError{Kind: ListErrDirReadFailed, Dir: dir, Err: err}
	}
	packs := make([]string, 0, len(entries))
	for _, e := range entries {
		base := rustFileStem(e.Name())
		if base == "" || isBrainiumPack(base) {
			continue
		}
		packs = append(packs, base)
	}
	sort.Strings(packs)
	dedup := packs[:0]
	for _, p := range packs {
		if len(dedup) == 0 || dedup[len(dedup)-1] != p {
			dedup = append(dedup, p)
		}
	}
	return dedup, nil
}

// ListAppPacks mirrors cargo_mobile2::templating::list_app_packs.
func ListAppPacks() ([]string, error) {
	dir, err := AppPackDir()
	if err != nil {
		return nil, &ListError{Kind: ListErrNoHomeDir, Err: err}
	}
	return ListAppPacksIn(dir)
}
