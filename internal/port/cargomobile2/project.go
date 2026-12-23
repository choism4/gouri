// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/project.rs.

package cargomobile2

import (
	"fmt"
	"log/slog"

	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/templating"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/cargomobile2/util/git"
)

// ProjectErrorKind tags ProjectError.
type ProjectErrorKind int

const (
	ProjectErrGitInit ProjectErrorKind = iota
	ProjectErrTemplatePackResolve
	ProjectErrProcessing
)

// ProjectError mirrors cargo_mobile2::project::Error.
type ProjectError struct {
	Kind ProjectErrorKind
	Src  string
	Dest string
	Err  error
}

func (e *ProjectError) Error() string {
	switch e.Kind {
	case ProjectErrGitInit:
		return fmt.Sprintf("Failed to initialize git: %v", e.Err)
	case ProjectErrTemplatePackResolve:
		return fmt.Sprintf("Failed to resolve template pack: %v", e.Err)
	default:
		return fmt.Sprintf("Base project template processing from src %q to dest %q failed: %v", e.Src, e.Dest, e.Err)
	}
}

func (e *ProjectError) Unwrap() error { return e.Err }

func (e *ProjectError) Report() util.Report {
	switch e.Kind {
	case ProjectErrGitInit:
		return util.ReportError("Failed to initialize git", e.Err)
	case ProjectErrTemplatePackResolve:
		return util.ReportError("Failed to resolve template pack", e.Err)
	default:
		return util.ReportError(
			fmt.Sprintf("Base project template processing from src %q to dest %q failed", e.Src, e.Dest),
			e.Err,
		)
	}
}

// GenProject mirrors cargo_mobile2::project::gen.
func GenProject(
	rootDir string,
	pack templating.Pack,
	bike *bicycle.Bicycle,
	filter *templating.Filter,
	runner util.Runner,
	submoduleCommit *string,
	goos string,
) error {
	g := git.New(rootDir, runner)
	if err := g.Init(); err != nil {
		return &ProjectError{Kind: ProjectErrGitInit, Err: err}
	}
	chain, err := pack.Resolve(g, submoduleCommit, goos)
	if err != nil {
		return &ProjectError{Kind: ProjectErrTemplatePackResolve, Err: err}
	}
	for _, p := range chain {
		slog.Info("Generating base project...", "src", p, "dest", rootDir)
		if err := bike.FilterAndProcess(p, rootDir, nil, filter.Allow); err != nil {
			return &ProjectError{Kind: ProjectErrProcessing, Src: p, Dest: rootDir, Err: err}
		}
	}
	return nil
}
