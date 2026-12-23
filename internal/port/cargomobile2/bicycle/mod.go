// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/bicycle/mod.rs.

package bicycle

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
)

// EscapeFn mirrors cargo_mobile2::bicycle::EscapeFn.
type EscapeFn func(raw string) string

// ProcessingErrorKind tags ProcessingError.
type ProcessingErrorKind int

const (
	ProcErrTraversal ProcessingErrorKind = iota
	ProcErrDirectoryCreation
	ProcErrFileCopy
	ProcErrTemplateRead
	ProcErrTemplateRender
	ProcErrTemplateWrite
)

// ProcessingError mirrors cargo_mobile2::bicycle::ProcessingError.
type ProcessingError struct {
	Kind ProcessingErrorKind
	Src  string
	Dest string
	Err  error
}

func (e *ProcessingError) Error() string {
	switch e.Kind {
	case ProcErrTraversal:
		return fmt.Sprintf("Failed to traverse templates at %q: %v", e.Src, e.Err)
	case ProcErrDirectoryCreation:
		return fmt.Sprintf("Failed to create directory at %q: %v", e.Dest, e.Err)
	case ProcErrFileCopy:
		return fmt.Sprintf("Failed to copy file %q to %q: %v", e.Src, e.Dest, e.Err)
	case ProcErrTemplateRead:
		return fmt.Sprintf("Failed to read template at %q: %v", e.Src, e.Err)
	case ProcErrTemplateRender:
		return fmt.Sprintf("Failed to render template at %q: %v", e.Src, e.Err)
	default:
		return fmt.Sprintf("Failed to write template from %q to %q: %v", e.Src, e.Dest, e.Err)
	}
}

func (e *ProcessingError) Unwrap() error { return e.Err }

// Bicycle mirrors cargo_mobile2::bicycle::Bicycle.
type Bicycle struct {
	hbs      *handlebars.Registry
	baseData *JsonMap
}

// New mirrors Bicycle::new (strict mode enabled; escapeFn nil means NoEscape).
func New(escapeFn EscapeFn, helpers map[string]handlebars.HelperFunc, baseData *JsonMap) *Bicycle {
	hbs := handlebars.New()
	hbs.SetStrictMode(true)
	if escapeFn == nil {
		hbs.RegisterEscapeFn(handlebars.NoEscape)
	} else {
		hbs.RegisterEscapeFn(handlebars.EscapeFunc(escapeFn))
	}
	for name, fn := range helpers {
		hbs.RegisterHelper(name, fn)
	}
	if baseData == nil {
		baseData = NewJsonMap()
	}
	return &Bicycle{hbs: hbs, baseData: baseData}
}

// Render mirrors Bicycle::render.
func (b *Bicycle) Render(tmpl string, insertData func(*JsonMap)) (string, error) {
	data := b.baseData.Clone()
	if insertData != nil {
		insertData(data)
	}
	out, err := b.hbs.RenderTemplate(tmpl, data.Inner())
	if err != nil {
		return "", fmt.Errorf("Failed to render template: %w", err)
	}
	return out, nil
}

// ProcessAction mirrors Bicycle::process_action.
func (b *Bicycle) ProcessAction(action Action, insertData func(*JsonMap)) error {
	switch action.Kind {
	case ActionCreateDirectory:
		if err := os.MkdirAll(action.Dest, 0o755); err != nil {
			return &ProcessingError{Kind: ProcErrDirectoryCreation, Dest: action.Dest, Err: err}
		}
	case ActionCopyFile:
		if err := copyFilePreserveMode(action.Src, action.Dest); err != nil {
			return &ProcessingError{Kind: ProcErrFileCopy, Src: action.Src, Dest: action.Dest, Err: err}
		}
	case ActionWriteTemplate:
		raw, err := os.ReadFile(action.Src)
		if err != nil {
			return &ProcessingError{Kind: ProcErrTemplateRead, Src: action.Src, Err: err}
		}
		if !utf8.Valid(raw) {
			return &ProcessingError{Kind: ProcErrTemplateRead, Src: action.Src, Err: fmt.Errorf("stream did not contain valid UTF-8")}
		}
		rendered, err := b.Render(string(raw), insertData)
		if err != nil {
			return &ProcessingError{Kind: ProcErrTemplateRender, Src: action.Src, Err: err}
		}
		if err := os.WriteFile(action.Dest, []byte(rendered), 0o644); err != nil {
			return &ProcessingError{Kind: ProcErrTemplateWrite, Src: action.Src, Dest: action.Dest, Err: err}
		}
	}
	return nil
}

func copyFilePreserveMode(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	perm := info.Mode().Perm()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, perm)
}

// ProcessActions mirrors Bicycle::process_actions.
func (b *Bicycle) ProcessActions(actions []Action, insertData func(*JsonMap)) error {
	for _, a := range actions {
		if err := b.ProcessAction(a, insertData); err != nil {
			return err
		}
	}
	return nil
}

// Process mirrors Bicycle::process.
func (b *Bicycle) Process(src, dest string, insertData func(*JsonMap)) error {
	return b.FilterAndProcess(src, dest, insertData, func(Action) bool { return true })
}

// FilterAndProcess mirrors Bicycle::filter_and_process.
func (b *Bicycle) FilterAndProcess(src, dest string, insertData func(*JsonMap), filter func(Action) bool) error {
	actions, err := Traverse(src, dest, func(p string) (string, error) {
		return b.TransformPath(p, insertData)
	}, DefaultTemplateExt)
	if err != nil {
		return &ProcessingError{Kind: ProcErrTraversal, Src: src, Err: err}
	}
	filtered := make([]Action, 0, len(actions))
	for _, a := range actions {
		if filter == nil || filter(a) {
			filtered = append(filtered, a)
		}
	}
	return b.ProcessActions(filtered, insertData)
}

// TransformPath mirrors Bicycle::transform_path.
// On Windows it normalizes backslashes to forward slashes before rendering so
// separators do not look like handlebars escapes, then restores verbatim prefix.
// On Unix backslashes are left untouched; `..` and empty results are preserved.
func (b *Bicycle) TransformPath(path string, insertData func(*JsonMap)) (string, error) {
	return b.TransformPathForOS(path, insertData, runtime.GOOS)
}

// TransformPathForOS mirrors Bicycle::transform_path for an explicit GOOS.
func (b *Bicycle) TransformPathForOS(path string, insertData func(*JsonMap), goos string) (string, error) {
	isWin := goos == "windows"
	work := util.RustPathToForwardSlashesForOS(path, goos)
	if !strings.Contains(work, "{{") {
		return path, nil
	}
	rendered, err := b.Render(work, insertData)
	if err != nil {
		return "", err
	}
	if isWin {
		rendered = strings.ReplaceAll(rendered, `/`, `\`)
		// Mirror Rust Component::Prefix Disk handling: prefix `\\?\` when root is a disk prefix.
		if len(rendered) >= 3 && ((rendered[0] >= 'A' && rendered[0] <= 'Z') || (rendered[0] >= 'a' && rendered[0] <= 'z')) && rendered[1] == ':' && rendered[2] == '\\' {
			return `\\?\` + normalizeRustPathComponents(rendered, true), nil
		}
	}
	return normalizeRustPathComponents(rendered, isWin), nil
}

// normalizeRustPathComponents mirrors Rust PathBuf::from(s).components().collect():
// collapses redundant separators, drops interior "." components, and trims trailing
// separators while preserving leading "/", "..", and empty "".
func normalizeRustPathComponents(p string, isWin bool) string {
	if p == "" {
		return ""
	}
	sep := "/"
	isSep := func(b byte) bool { return b == '/' }
	if isWin {
		sep = `\`
		isSep = func(b byte) bool { return b == '/' || b == '\\' }
	}
	hasRoot := isSep(p[0])
	i := 0
	for i < len(p) && isSep(p[i]) {
		i++
	}
	var parts []string
	first := !hasRoot
	for i < len(p) {
		start := i
		for i < len(p) && !isSep(p[i]) {
			i++
		}
		seg := p[start:i]
		for i < len(p) && isSep(p[i]) {
			i++
		}
		if seg == "." {
			if first {
				parts = append(parts, seg)
				first = false
			}
			continue
		}
		if seg != "" {
			parts = append(parts, seg)
			first = false
		}
	}
	if hasRoot {
		if len(parts) == 0 {
			return sep
		}
		return sep + strings.Join(parts, sep)
	}
	return strings.Join(parts, sep)
}
