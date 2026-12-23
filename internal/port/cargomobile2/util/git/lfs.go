// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/git/lfs.rs.
// macOS brew auto-installation of git-lfs belongs to M3 (apple::deps); here it is
// retired/delegated via the caller's Runner check.

package git

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// LFSErrorKind tags LFSError.
type LFSErrorKind int

const (
	LFSErrCheckFailed LFSErrorKind = iota
	LFSErrInstallNeeded
	LFSErrInstallFailed
)

// LFSError mirrors cargo_mobile2::util::git::lfs::Error.
type LFSError struct {
	Kind LFSErrorKind
	Err  error
}

func (e *LFSError) Error() string {
	switch e.Kind {
	case LFSErrCheckFailed:
		return fmt.Sprintf("Failed to check if `git-lfs` is present: %v", e.Err)
	case LFSErrInstallNeeded:
		return "Git LFS isn't installed; please install it and try again"
	default:
		return fmt.Sprintf("Failed to run `git lfs install`: %v", e.Err)
	}
}

func (e *LFSError) Unwrap() error { return e.Err }

// EnsureLFSPresent mirrors cargo_mobile2::util::git::lfs::ensure_present using runner.
// Never invokes Homebrew or package installers.
func EnsureLFSPresent(runner util.Runner, goos string) error {
	if !util.CommandPresent(runner, "git-lfs", goos) {
		return &LFSError{Kind: LFSErrInstallNeeded}
	}
	if _, err := util.RunCommand(runner, util.Command{Program: "git", Args: []string{"lfs", "install"}, InheritStdio: true}); err != nil {
		return &LFSError{Kind: LFSErrInstallFailed, Err: err}
	}
	return nil
}
