// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/git/repo.rs.
// Passes explicit argv slices to util.Runner (never splitting URLs/paths on spaces).

package git

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// RepoErrorKind tags RepoError.
type RepoErrorKind int

const (
	RepoErrNoHomeDir RepoErrorKind = iota
	RepoErrFetchFailed
	RepoErrRevParseLocalFailed
	RepoErrRevParseRemoteFailed
	RepoErrLogFailed
	RepoErrParentDirCreationFailed
	RepoErrCloneFailed
	RepoErrResetFailed
	RepoErrCleanFailed
)

// RepoError mirrors cargo_mobile2::util::git::repo::Error.
type RepoError struct {
	Kind RepoErrorKind
	Path string
	Err  error
}

func (e *RepoError) Error() string {
	switch e.Kind {
	case RepoErrNoHomeDir:
		return e.Err.Error()
	case RepoErrFetchFailed:
		return fmt.Sprintf("Failed to fetch repo: %v", e.Err)
	case RepoErrRevParseLocalFailed:
		return fmt.Sprintf("Failed to get checkout revision: %v", e.Err)
	case RepoErrRevParseRemoteFailed:
		return fmt.Sprintf("Failed to get upstream revision: %v", e.Err)
	case RepoErrLogFailed:
		return fmt.Sprintf("Failed to get commit log: %v", e.Err)
	case RepoErrParentDirCreationFailed:
		return fmt.Sprintf("Failed to create parent directory %q: %v", e.Path, e.Err)
	case RepoErrCloneFailed:
		return fmt.Sprintf("Failed to clone repo: %v", e.Err)
	case RepoErrResetFailed:
		return fmt.Sprintf("Failed to reset repo: %v", e.Err)
	default:
		return fmt.Sprintf("Failed to clean repo: %v", e.Err)
	}
}

func (e *RepoError) Unwrap() error { return e.Err }

// RepoStatus mirrors cargo_mobile2::util::git::repo::Status.
type RepoStatus int

const (
	RepoStale RepoStatus = iota
	RepoFresh
)

func (s RepoStatus) IsStale() bool { return s == RepoStale }
func (s RepoStatus) IsFresh() bool { return s == RepoFresh }

// Repo mirrors cargo_mobile2::util::git::repo::Repo.
type Repo struct {
	Path   string
	Runner util.Runner
}

// RepoFromPath mirrors Repo::from_path.
func RepoFromPath(path string, runner util.Runner) Repo {
	return Repo{Path: path, Runner: runner}
}

// RepoInCheckoutsDir mirrors Repo::checkouts_dir.
func RepoInCheckoutsDir(checkout string, runner util.Runner) (Repo, error) {
	dir, err := util.CheckoutsDir()
	if err != nil {
		return Repo{}, &RepoError{Kind: RepoErrNoHomeDir, Err: err}
	}
	return RepoFromPath(filepath.Join(dir, checkout), runner), nil
}

// Git mirrors Repo::git.
func (r Repo) Git() Git { return New(r.Path, r.Runner) }

// Status mirrors Repo::status.
func (r Repo) Status() (RepoStatus, error) {
	info, err := os.Stat(r.Path)
	if err != nil || !info.IsDir() {
		return RepoStale, nil
	}
	g := r.Git()
	if _, err := util.RunCommand(r.Runner, g.Command("fetch", "origin")); err != nil {
		return RepoStale, &RepoError{Kind: RepoErrFetchFailed, Err: err}
	}
	local, err := util.RunCommand(r.Runner, g.Command("rev-parse", "HEAD"))
	if err != nil {
		return RepoStale, &RepoError{Kind: RepoErrRevParseLocalFailed, Err: err}
	}
	remote, err := util.RunCommand(r.Runner, g.Command("rev-parse", "@{u}"))
	if err != nil {
		return RepoStale, &RepoError{Kind: RepoErrRevParseRemoteFailed, Err: err}
	}
	if !bytes.Equal(local.Stdout, remote.Stdout) {
		return RepoStale, nil
	}
	return RepoFresh, nil
}

// LatestSubject mirrors Repo::latest_subject.
func (r Repo) LatestSubject() (string, error) {
	out, err := util.RunCommand(r.Runner, r.Git().Command("log", "-1", "--pretty=%s"))
	if err != nil {
		return "", &RepoError{Kind: RepoErrLogFailed, Err: err}
	}
	return strings.TrimSpace(string(out.Stdout)), nil
}

// LatestHash mirrors Repo::latest_hash.
func (r Repo) LatestHash() (string, error) {
	out, err := util.RunCommand(r.Runner, r.Git().Command("log", "-1", "--pretty=%H"))
	if err != nil {
		return "", &RepoError{Kind: RepoErrLogFailed, Err: err}
	}
	return strings.TrimSpace(string(out.Stdout)), nil
}

// Update mirrors Repo::update using explicit argv slices (safe for spaces in URL/path).
func (r Repo) Update(url, branch string) error {
	slog.Info("Updating repo...", "path", r.Path, "url", url)
	if info, err := os.Stat(r.Path); err != nil || !info.IsDir() {
		parent := filepath.Dir(r.Path)
		if pinfo, perr := os.Stat(parent); perr != nil || !pinfo.IsDir() {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return &RepoError{Kind: RepoErrParentDirCreationFailed, Path: parent, Err: err}
			}
		}
		if _, err := util.RunCommand(r.Runner, New(parent, r.Runner).Command("clone", "--depth", "1", "--single-branch", url, r.Path)); err != nil {
			return &RepoError{Kind: RepoErrCloneFailed, Err: err}
		}
		return nil
	}
	g := r.Git()
	if _, err := util.RunCommand(r.Runner, g.Command("fetch", "--depth", "1")); err != nil {
		return &RepoError{Kind: RepoErrFetchFailed, Err: err}
	}
	if _, err := util.RunCommand(r.Runner, g.Command("reset", "--hard", "origin/"+branch)); err != nil {
		return &RepoError{Kind: RepoErrResetFailed, Err: err}
	}
	if _, err := util.RunCommand(r.Runner, g.Command("clean", "-dfx", "--exclude", "/target")); err != nil {
		return &RepoError{Kind: RepoErrCleanFailed, Err: err}
	}
	return nil
}
