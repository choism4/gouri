package migrate

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed compat_assets/*
var compatAssetsFS embed.FS

// ExtractCompatShim writes all embedded @gouri-apps/tauri-compat runtime and
// TypeScript declaration files into destDir and returns the written paths.
func ExtractCompatShim(destDir string) ([]string, error) {
	trimmed := strings.TrimSpace(destDir)
	if trimmed == "" {
		return nil, fmt.Errorf("compat destination directory must not be empty")
	}

	if err := os.MkdirAll(trimmed, 0o755); err != nil {
		return nil, fmt.Errorf("create compat dir %q: %w", trimmed, err)
	}

	entries, err := fs.ReadDir(compatAssetsFS, "compat_assets")
	if err != nil {
		return nil, fmt.Errorf("read embedded compat assets: %w", err)
	}

	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	written := make([]string, 0, len(names))
	for _, name := range names {
		data, err := fs.ReadFile(compatAssetsFS, "compat_assets/"+name)
		if err != nil {
			return nil, fmt.Errorf("read embedded compat asset %q: %w", name, err)
		}
		outPath := filepath.Join(trimmed, name)
		if err := os.WriteFile(outPath, data, 0o644); err != nil {
			return nil, fmt.Errorf("write compat asset %q: %w", outPath, err)
		}
		written = append(written, outPath)
	}

	return written, nil
}
