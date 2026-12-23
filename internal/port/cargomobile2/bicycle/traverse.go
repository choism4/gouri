// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/bicycle/traverse.rs.
// Directory traversal sorts entries for deterministic output across platforms.

package bicycle

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultTemplateExt mirrors bicycle::DEFAULT_TEMPLATE_EXT.
const DefaultTemplateExt = "hbs"

// ActionKind tags an Action.
type ActionKind int

const (
	ActionCreateDirectory ActionKind = iota
	ActionCopyFile
	ActionWriteTemplate
)

// Action mirrors cargo_mobile2::bicycle::Action.
type Action struct {
	Kind ActionKind
	Src  string
	Dest string
}

func (a Action) IsCreateDirectory() bool { return a.Kind == ActionCreateDirectory }
func (a Action) IsCopyFile() bool        { return a.Kind == ActionCopyFile }
func (a Action) IsWriteTemplate() bool   { return a.Kind == ActionWriteTemplate }

// PathTransform transforms a destination path string (e.g. Bicycle.TransformPath).
type PathTransform func(path string) (string, error)

// NoTransform mirrors bicycle::no_transform.
func NoTransform(path string) (string, error) { return path, nil }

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

// rustExt mirrors Rust std::path::Path::extension (returns "" for ".hbs").
func rustExt(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return ""
	}
	return name[dot+1:]
}

func appendPath(base, other string, stripExt bool) string {
	tail := filepath.Base(other)
	if stripExt {
		tail = rustFileStem(tail)
	}
	return filepath.Join(base, tail)
}

func fileAction(src, dest string, transform PathTransform, templateExt string) (Action, error) {
	isTemplate := templateExt != "" && rustExt(filepath.Base(src)) == templateExt
	if isTemplate {
		d, err := transform(appendPath(dest, src, true))
		if err != nil {
			return Action{}, err
		}
		return Action{Kind: ActionWriteTemplate, Src: src, Dest: d}, nil
	}
	d, err := transform(appendPath(dest, src, false))
	if err != nil {
		return Action{}, err
	}
	return Action{Kind: ActionCopyFile, Src: src, Dest: d}, nil
}

// TraversalErrorKind tags TraversalError.
type TraversalErrorKind int

const (
	TraversalErrDirectoryRead TraversalErrorKind = iota
	TraversalErrEntryRead
	TraversalErrPathTransform
)

// TraversalError mirrors cargo_mobile2::bicycle::TraversalError.
type TraversalError struct {
	Kind TraversalErrorKind
	Path string
	Err  error
}

func (e *TraversalError) Error() string {
	switch e.Kind {
	case TraversalErrDirectoryRead:
		return fmt.Sprintf("Failed to read directory at %q: %v", e.Path, e.Err)
	case TraversalErrEntryRead:
		return fmt.Sprintf("Failed to read directory entry in %q: %v", e.Path, e.Err)
	default:
		return fmt.Sprintf("Failed to transform path at %q: %v", e.Path, e.Err)
	}
}

func (e *TraversalError) Unwrap() error { return e.Err }

// Traverse mirrors cargo_mobile2::bicycle::traverse with deterministic entry ordering.
func Traverse(src, dest string, transform PathTransform, templateExt string) ([]Action, error) {
	if transform == nil {
		transform = NoTransform
	}
	var front []Action
	var back []Action
	if err := traverseDir(src, dest, transform, templateExt, &front, &back); err != nil {
		return nil, err
	}
	// Match Rust VecDeque push_front for directories (reversed order) + push_back for files.
	out := make([]Action, 0, len(front)+len(back))
	for i := len(front) - 1; i >= 0; i-- {
		out = append(out, front[i])
	}
	out = append(out, back...)
	return out, nil
}

func traverseDir(src, dest string, transform PathTransform, templateExt string, front, back *[]Action) error {
	info, err := os.Stat(src)
	if err != nil {
		return &TraversalError{Kind: TraversalErrDirectoryRead, Path: src, Err: err}
	}
	if !info.IsDir() {
		act, err := fileAction(src, dest, transform, templateExt)
		if err != nil {
			return &TraversalError{Kind: TraversalErrPathTransform, Path: dest, Err: err}
		}
		*back = append(*back, act)
		return nil
	}
	d, err := transform(dest)
	if err != nil {
		return &TraversalError{Kind: TraversalErrPathTransform, Path: dest, Err: err}
	}
	*front = append(*front, Action{Kind: ActionCreateDirectory, Dest: d})
	entries, err := os.ReadDir(src)
	if err != nil {
		return &TraversalError{Kind: TraversalErrDirectoryRead, Path: src, Err: err}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		p := filepath.Join(src, entry.Name())
		// Use os.Stat (not entry.IsDir()) to follow symlinks to directories, matching Rust path.is_dir().
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			if err := traverseDir(p, appendPath(dest, p, false), transform, templateExt, front, back); err != nil {
				return err
			}
		} else {
			act, err := fileAction(p, dest, transform, templateExt)
			if err != nil {
				return &TraversalError{Kind: TraversalErrPathTransform, Path: p, Err: err}
			}
			*back = append(*back, act)
		}
	}
	return nil
}
