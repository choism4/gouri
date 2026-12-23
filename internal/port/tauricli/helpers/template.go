// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/helpers/template.rs.

package helpers

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/handlebars"
)

// JsonMap mirrors crate::helpers::template::JsonMap.
// It uses handlebars.ObjectValue so insertion order is deterministic and matches
// serde_json's `preserve_order` feature.
type JsonMap struct {
	inner *handlebars.ObjectValue
}

// NewJsonMap returns an empty JsonMap.
func NewJsonMap() *JsonMap {
	return &JsonMap{inner: handlebars.NewObjectValue()}
}

// Insert mirrors JsonMap::insert.
func (m *JsonMap) Insert(name string, value any) {
	m.inner.Set(name, handlebars.ToJSON(value))
}

// Inner mirrors JsonMap::inner.
func (m *JsonMap) Inner() *handlebars.ObjectValue {
	return m.inner
}

// OutFileGenerator mirrors the closure passed to render_with_generator.
// Returning (nil, nil) leaves an existing file untouched.
type OutFileGenerator func(relPath string) (io.WriteCloser, error)

// Render mirrors crate::helpers::template::render.
func Render(hbs *handlebars.Registry, data any, fsys fs.FS, rootDir, outDir string) error {
	createdDirs := make(map[string]struct{})
	return RenderWithGenerator(hbs, data, fsys, rootDir, outDir, func(filePath string) (io.WriteCloser, error) {
		full := filepath.Join(outDir, filepath.FromSlash(filePath))
		parent := filepath.Dir(full)
		if _, ok := createdDirs[parent]; !ok {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return nil, err
			}
			createdDirs[parent] = struct{}{}
		}
		return os.Create(full)
	})
}

// RenderWithGenerator mirrors crate::helpers::template::render_with_generator.
// Files and subdirectories are visited in sorted lexicographical order for
// deterministic output (matching include_dir's sorted entries).
func RenderWithGenerator(
	hbs *handlebars.Registry,
	data any,
	fsys fs.FS,
	dir string,
	outDir string,
	outFileGenerator OutFileGenerator,
) error {
	_ = outDir
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return fmt.Errorf("failed to read template dir %q: %w", dir, err)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	var files []fs.DirEntry
	var subdirs []fs.DirEntry
	for _, e := range entries {
		if e.IsDir() {
			subdirs = append(subdirs, e)
		} else {
			files = append(files, e)
		}
	}

	for _, f := range files {
		srcPath := path.Join(dir, f.Name())
		filePath := f.Name()
		if dir != "." && dir != "" {
			filePath = path.Join(dir, f.Name())
		}
		// Cargo ignores /templates folders containing Cargo.toml, so upstream
		// renames `.toml` templates to `.crate-manifest`.
		if path.Ext(filePath) == ".crate-manifest" {
			filePath = strings.TrimSuffix(filePath, ".crate-manifest") + ".toml"
		}

		outFile, err := outFileGenerator(filePath)
		if err != nil {
			return fmt.Errorf("failed to generate output file %s: %w", filePath, err)
		}
		if outFile != nil {
			contents, err := fs.ReadFile(fsys, srcPath)
			if err != nil {
				_ = outFile.Close()
				return fmt.Errorf("failed to read template %s: %w", srcPath, err)
			}
			var renderErr error
			if utf8.Valid(contents) {
				renderErr = hbs.RenderTemplateToWrite(string(contents), data, outFile)
			} else {
				_, renderErr = outFile.Write(contents)
			}
			closeErr := outFile.Close()
			if renderErr != nil {
				return fmt.Errorf("failed to render template %s: %w", srcPath, renderErr)
			}
			if closeErr != nil {
				return fmt.Errorf("failed to close output file %s: %w", filePath, closeErr)
			}
		}
	}

	for _, d := range subdirs {
		subPath := d.Name()
		if dir != "." && dir != "" {
			subPath = path.Join(dir, d.Name())
		}
		if err := RenderWithGenerator(hbs, data, fsys, subPath, outDir, outFileGenerator); err != nil {
			return err
		}
	}
	return nil
}
