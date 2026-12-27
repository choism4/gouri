package migrate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Tauri resolves JSON paths relative to src-tauri. Only consult files inside
// the source project, never paths relative to the migrating process.
func (c translateContext) versionFromJSON(name string) (string, error) {
	root, err := os.OpenRoot(c.projectRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	target := filepath.FromSlash(name)
	if !filepath.IsAbs(target) {
		target = filepath.Join(c.srcTauriDir, target)
	}
	rel, err := filepath.Rel(c.projectRoot, target)
	if err != nil {
		return "", err
	}
	data, err := root.ReadFile(rel)
	if err != nil {
		return "", err
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return "", err
	}
	version, err := tauriutils.ParseSemver(pkg.Version)
	if err != nil {
		return "", fmt.Errorf("%s must contain a semver version: %w", name, err)
	}
	return version, nil
}

// Without a configured version, tauri-codegen uses CARGO_PKG_VERSION.
// Leave workspace inheritance and unavailable manifests to the warned fallback.
func cargoPackageVersion(dir string) string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	defer root.Close()
	data, err := root.ReadFile("Cargo.toml")
	if err != nil {
		return ""
	}
	value, err := tauriutils.ParseTOMLValue(string(data), "Cargo.toml")
	if err != nil {
		return ""
	}
	manifest, _ := value.(map[string]any)
	pkg, _ := manifest["package"].(map[string]any)
	v, _ := pkg["version"].(string)
	version, _ := tauriutils.ParseSemver(v)
	return version
}
