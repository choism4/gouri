// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Embedded templates from cargo-mobile2 0.22.5, templates/{apps,platforms}.

package templates

import (
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

// Templates embeds all 79 cargo-mobile2 app and platform templates (including dotfiles).
//
//go:embed all:apps all:platforms
var Templates embed.FS

// Install extracts all embedded app and platform templates into destDir (the
// directory containing templates/{apps,platforms}, typically <install_dir>/templates),
// restoring the executable bit on gradlew (which go:embed does not preserve).
func Install(destDir string) error {
	return fs.WalkDir(Templates, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == "." {
			return nil
		}
		target := filepath.Join(destDir, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := Templates.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if path.Base(p) == "gradlew" {
			mode = 0o755
		}
		if err := os.WriteFile(target, data, mode); err != nil {
			return err
		}
		if mode == 0o755 {
			return os.Chmod(target, 0o755)
		}
		return nil
	})
}
