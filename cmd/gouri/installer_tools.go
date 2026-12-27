package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/scopedfile"
	"github.com/choism4/gouri/pkg/core"
)

// tauri-cli supplies the Cargo target directory to tauri-bundler when
// bundle.useLocalToolsDir is set. The path is independent of build profile
// and architecture. Keep environment overrides out of generated configs.
func installerToolsDir(appDir, output string, b core.BundleConfig) (string, error) {
	join := func(base, p string) string {
		p = filepath.FromSlash(p)
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(base, p)
	}
	local := ""
	if b.UseLocalToolsDir {
		target := os.Getenv("CARGO_TARGET_DIR")
		if target == "" {
			target = os.Getenv("CARGO_BUILD_TARGET_DIR")
		}
		if target == "" {
			target = b.ToolsTargetDir
		}
		if target == "" {
			target = "target"
		}
		local = join(join(appDir, b.ToolsBaseDir), target)
	}
	cache, _ := os.UserCacheDir()
	system := ""
	if runtime.GOOS == "windows" && runtime.GOARCH != "386" {
		if root := os.Getenv("SystemRoot"); root != "" {
			system = filepath.Join(root, "System32")
		}
	}
	return selectToolsDirectory(local, cache, output, system)
}

// tauri-bundler windows/util.rs select_tools_directory. WOW64 may
// redirect accesses by 32-bit installer tools under the system directory.
func selectToolsDirectory(local, cache, output, system string) (string, error) {
	redirected := func(dir string) bool {
		if system == "" || dir == "" {
			return false
		}
		rel, err := filepath.Rel(strings.ToLower(filepath.Clean(system)), strings.ToLower(filepath.Clean(dir)))
		return err == nil && filepath.IsLocal(rel)
	}
	var root string
	switch {
	case local != "":
		root = filepath.Join(local, ".tauri")
	case cache != "" && !redirected(cache):
		root = filepath.Join(cache, "tauri")
	default:
		root = filepath.Join(output, ".tauri")
	}
	if redirected(root) {
		return "", fmt.Errorf("bundler tools directory %q is inside the Windows system directory", root)
	}
	return root, nil
}

// Installer compilers for two architectures can be running concurrently.
// Publish only complete downloads, never a partially written installer.
func saveInstallerTool(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return scopedfile.WriteAtomic(path, data, 0644)
}
