// SPDX-License-Identifier: Apache-2.0 OR MIT
package mobilecli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri/mobile"
	"github.com/choism4/gouri/internal/port/tauribuild"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/android"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/wry"
)

// Cargo emits DEP_TAURI_ANDROID_LIBRARY_PATH from the installed crate.
// Materialize the same embedded library privately under the generated project.
func (p *project) androidSources(r *android.GetConfigResult) error {
	dir := r.Config.ProjectDir()
	generated := r.Env["WRY_ANDROID_KOTLIN_FILES_OUT_DIR"]
	if err := os.MkdirAll(generated, 0755); err != nil {
		return err
	}
	pkg, lib := p.app.AndroidIdentifierEscapeKotlinKeyword(), p.app.LibName()
	if _, err := wry.RenderAndroidKotlin(generated, pkg, lib, nil); err != nil {
		return err
	}
	if _, err := mobile.RenderAndroidCodegen(generated, pkg, lib); err != nil {
		return err
	}
	if _, err := mobile.RenderProguard(dir, p.app.Identifier()); err != nil {
		return err
	}
	dest := filepath.Join(dir, "tauri-android")
	sources, err := fs.Sub(mobile.AndroidFiles, "android")
	if err != nil {
		return err
	}
	err = fs.WalkDir(sources, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		file := filepath.Join(dest, filepath.FromSlash(name))
		if d.IsDir() {
			return os.MkdirAll(file, 0755)
		}
		b, err := fs.ReadFile(sources, name)
		if err != nil {
			return err
		}
		return tauriutils.WriteIfChanged(file, b)
	})
	if err != nil {
		return err
	}
	vars := []string{"DEP_TAURI_ANDROID_LIBRARY_PATH=" + dest}
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "DEP_TAURI_PLUGIN_") && strings.HasSuffix(key, "_ANDROID_LIBRARY_PATH") {
			vars = append(vars, kv)
		}
	}
	_, err = tauribuild.GenerateGradleFiles(dir, vars)
	return err
}
