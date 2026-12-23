// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/git/submodule.rs.

package git

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Unicode word characters matching Rust regex `\w`.
var submoduleNameRe = regexp.MustCompile(`(?P<name>[\p{L}\p{N}\p{M}\p{Pc}]+)\.git`)

// SubmoduleCauseKind tags SubmoduleError.
type SubmoduleCauseKind int

const (
	SubmoduleErrNameMissing SubmoduleCauseKind = iota
	SubmoduleErrLFSFailed
	SubmoduleErrIndexCheckFailed
	SubmoduleErrInitCheckFailed
	SubmoduleErrAddFailed
	SubmoduleErrInitFailed
	SubmoduleErrCheckoutFailed
)

// SubmoduleError mirrors cargo_mobile2::util::git::submodule::Error.
type SubmoduleError struct {
	Submodule Submodule
	Kind      SubmoduleCauseKind
	Commit    string
	Err       error
}

func (e *SubmoduleError) Error() string {
	name, _ := e.Submodule.Name()
	switch e.Kind {
	case SubmoduleErrNameMissing:
		return fmt.Sprintf("Failed to infer name for submodule at remote %q; please specify a name explicitly.", e.Submodule.Remote)
	case SubmoduleErrLFSFailed:
		return fmt.Sprintf("Failed to ensure presence of Git LFS for submodule %q: %v", name, e.Err)
	case SubmoduleErrIndexCheckFailed:
		return fmt.Sprintf("Failed to check \".gitmodules\" for submodule %q: %v", name, e.Err)
	case SubmoduleErrInitCheckFailed:
		return fmt.Sprintf("Failed to check \".git/config\" for submodule %q: %v", name, e.Err)
	case SubmoduleErrAddFailed:
		return fmt.Sprintf("Failed to add submodule %q with remote %q and path %q: %v", name, e.Submodule.Remote, e.Submodule.Path, e.Err)
	case SubmoduleErrInitFailed:
		return fmt.Sprintf("Failed to init submodule %q with remote %q and path %q: %v", name, e.Submodule.Remote, e.Submodule.Path, e.Err)
	default:
		return fmt.Sprintf("Failed to checkout commit %q from submodule %q with remote %q and path %q: %v", e.Commit, name, e.Submodule.Remote, e.Submodule.Path, e.Err)
	}
}

func (e *SubmoduleError) Unwrap() error { return e.Err }

// Submodule mirrors cargo_mobile2::util::git::submodule::Submodule.
type Submodule struct {
	ExplicitName *string
	Remote       string
	Path         string
	LFS          bool
}

// NewSubmodule mirrors Submodule::with_remote_and_path.
func NewSubmodule(remote, path string) Submodule {
	return Submodule{Remote: remote, Path: path}
}

// Name mirrors Submodule::name.
func (s Submodule) Name() (string, bool) {
	if s.ExplicitName != nil {
		return *s.ExplicitName, true
	}
	m := submoduleNameRe.FindStringSubmatch(s.Remote)
	if m == nil {
		return "", false
	}
	return m[1], true
}

func (s Submodule) inIndex(g Git, name string) (bool, error) {
	mods, err := g.Modules()
	if err != nil {
		return false, err
	}
	if mods == nil {
		return false, nil
	}
	return strings.Contains(*mods, fmt.Sprintf("[submodule %q]", name)), nil
}

func (s Submodule) initialized(g Git, name string) (bool, error) {
	cfg, err := g.Config()
	if err != nil {
		return false, err
	}
	if cfg == nil {
		return false, nil
	}
	return strings.Contains(*cfg, fmt.Sprintf("[submodule %q]", name)), nil
}

// Init mirrors Submodule::init.
func (s Submodule) Init(g Git, commit *string, goos string) error {
	name, ok := s.Name()
	if !ok {
		return &SubmoduleError{Submodule: s, Kind: SubmoduleErrNameMissing}
	}
	if s.LFS {
		if err := EnsureLFSPresent(g.Runner, goos); err != nil {
			return &SubmoduleError{Submodule: s, Kind: SubmoduleErrLFSFailed, Err: err}
		}
	}
	inIdx, err := s.inIndex(g, name)
	if err != nil {
		return &SubmoduleError{Submodule: s, Kind: SubmoduleErrIndexCheckFailed, Err: err}
	}
	initialized := false
	if !inIdx {
		if _, err := util.RunCommand(g.Runner, g.Command("submodule", "add", "--name", name, s.Remote, s.Path)); err != nil {
			return &SubmoduleError{Submodule: s, Kind: SubmoduleErrAddFailed, Err: err}
		}
	} else {
		initialized, err = s.initialized(g, name)
		if err != nil {
			return &SubmoduleError{Submodule: s, Kind: SubmoduleErrInitCheckFailed, Err: err}
		}
	}
	if !initialized {
		if _, err := util.RunCommand(g.Runner, g.Command("submodule", "update", "--init", "--recursive")); err != nil {
			return &SubmoduleError{Submodule: s, Kind: SubmoduleErrInitFailed, Err: err}
		}
	}
	if commit != nil {
		// Mirror Rust Path::join: an absolute s.Path replaces g.Root.
		subDir := util.PrefixPathForOS(g.Root, s.Path, goos)
		if _, err := util.RunCommand(g.Runner, New(subDir, g.Runner).Command("checkout", *commit)); err != nil {
			return &SubmoduleError{Submodule: s, Kind: SubmoduleErrCheckoutFailed, Commit: *commit, Err: err}
		}
	}
	return nil
}
