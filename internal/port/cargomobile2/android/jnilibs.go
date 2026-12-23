// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/jnilibs.rs.

package android

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// RemoveBrokenLinksErrorKind tags RemoveBrokenLinksError.
type RemoveBrokenLinksErrorKind int

const (
	RemoveBrokenLinksErrReadDir RemoveBrokenLinksErrorKind = iota
	RemoveBrokenLinksErrEntry
	RemoveBrokenLinksErrRemove
)

// RemoveBrokenLinksError mirrors cargo_mobile2::android::jnilibs::RemoveBrokenLinksError.
type RemoveBrokenLinksError struct {
	Kind RemoveBrokenLinksErrorKind
	Dir  string
	Path string
	Err  error
}

func (e *RemoveBrokenLinksError) Error() string {
	switch e.Kind {
	case RemoveBrokenLinksErrReadDir:
		return fmt.Sprintf("Failed to list contents of jniLibs directory %q: %v", e.Dir, e.Err)
	case RemoveBrokenLinksErrEntry:
		return fmt.Sprintf("Failed to get entry in jniLibs directory %q: %v", e.Dir, e.Err)
	default:
		return fmt.Sprintf("Failed to remove broken symlink %q: %v", e.Path, e.Err)
	}
}

func (e *RemoveBrokenLinksError) Unwrap() error { return e.Err }

func (e *RemoveBrokenLinksError) Report() util.Report {
	switch e.Kind {
	case RemoveBrokenLinksErrReadDir:
		return util.ReportError(fmt.Sprintf("Failed to list contents of jniLibs directory %q", e.Dir), e.Err)
	case RemoveBrokenLinksErrEntry:
		return util.ReportError(fmt.Sprintf("Failed to get entry in jniLibs directory %q", e.Dir), e.Err)
	default:
		return util.ReportError(fmt.Sprintf("Failed to remove broken symlink %q", e.Path), e.Err)
	}
}

// SymlinkLibErrorKind tags SymlinkLibError.
type SymlinkLibErrorKind int

const (
	SymlinkLibErrSourceMissing SymlinkLibErrorKind = iota
	SymlinkLibErrSymlinkFailed
)

// SymlinkLibError mirrors cargo_mobile2::android::jnilibs::SymlinkLibError.
type SymlinkLibError struct {
	Kind   SymlinkLibErrorKind
	Source string
	Err    error
}

func (e *SymlinkLibError) Error() string {
	if e.Kind == SymlinkLibErrSourceMissing {
		return fmt.Sprintf("The symlink source is %s, but nothing exists there", e.Source)
	}
	return e.Err.Error()
}

func (e *SymlinkLibError) Unwrap() error { return e.Err }

func (e *SymlinkLibError) Report() util.Report {
	return util.ReportError("Failed to symlink lib", e)
}

// JniLibsPath mirrors cargo_mobile2::android::jnilibs::path.
func JniLibsPath(cfg *Config, target Target) string {
	return util.PrefixPath(cfg.ProjectDir(), fmt.Sprintf("app/src/main/jniLibs/%s", target.ABI))
}

// JniLibs mirrors cargo_mobile2::android::jnilibs::JniLibs.
type JniLibs struct {
	path string
}

// NewJniLibs mirrors JniLibs::create.
func NewJniLibs(cfg *Config, target Target) (*JniLibs, error) {
	p := JniLibsPath(cfg, target)
	if err := os.MkdirAll(p, 0o755); err != nil {
		return nil, err
	}
	return &JniLibs{path: p}, nil
}

// Path returns the jniLibs ABI directory path.
func (j *JniLibs) Path() string { return j.path }

// RemoveBrokenLinks mirrors JniLibs::remove_broken_links.
func RemoveBrokenLinks(cfg *Config) error {
	for _, target := range All() {
		abiDir := JniLibsPath(cfg, target)
		info, err := os.Stat(abiDir)
		if err != nil || !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(abiDir)
		if err != nil {
			return &RemoveBrokenLinksError{Kind: RemoveBrokenLinksErrReadDir, Dir: abiDir, Err: err}
		}
		for _, entry := range entries {
			entryPath := filepath.Join(abiDir, entry.Name())
			linkTarget, err := os.Readlink(entryPath)
			if err != nil {
				continue
			}
			slog.Info("cargo-mobile2: symlink found", "entry", entryPath, "target", linkTarget)
			checkTarget := linkTarget
			if !filepath.IsAbs(checkTarget) {
				checkTarget = filepath.Join(abiDir, linkTarget)
			}
			if _, err := os.Stat(checkTarget); err != nil && os.IsNotExist(err) {
				slog.Info("cargo-mobile2: deleting broken symlink", "entry", entryPath, "target", linkTarget)
				if err := os.Remove(entryPath); err != nil {
					return &RemoveBrokenLinksError{Kind: RemoveBrokenLinksErrRemove, Path: linkTarget, Err: err}
				}
			}
		}
	}
	return nil
}

// SymlinkLib mirrors JniLibs::symlink_lib using runner (no shell quoting).
func (j *JniLibs) SymlinkLib(runner util.Runner, src string) error {
	return j.SymlinkLibAs(runner, src, filepath.Base(src))
}

// SymlinkLibAs symlinks src into jniLibs/<abi>/<name> (so Android finds lib<name>.so).
func (j *JniLibs) SymlinkLibAs(runner util.Runner, src, name string) error {
	slog.Info("cargo-mobile2: symlinking lib", "src", src, "dir", j.path, "name", name)
	info, err := os.Stat(src)
	if err != nil || !info.Mode().IsRegular() {
		return &SymlinkLibError{Kind: SymlinkLibErrSourceMissing, Source: src}
	}
	dest := filepath.Join(j.path, name)
	if err := util.ForceSymlink(runner, src, dest, util.TargetFile); err != nil {
		return &SymlinkLibError{Kind: SymlinkLibErrSymlinkFailed, Err: err}
	}
	return nil
}
