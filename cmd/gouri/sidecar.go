package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// bundleExternalBins copies Tauri-style sidecars (bundle.externalBin) into destDir. Like the
// Tauri bundler, each entry names a file without its target suffix: the source is
// "<entry>-<rust-target-triple>" (+ ".exe" on Windows) and the bundled file is
// "<basename(entry)>" (+ ".exe"), so tauri-plugin-shell style sidecar lookups next to the
// main executable keep working. A missing per-target binary is an error, as in tauri build.
func bundleExternalBins(appDir string, cfg core.Config, destDir, mainBinary, goos, goarch string, claims outputClaims) ([]string, error) {
	if len(cfg.Bundle.ExternalBin) == 0 {
		return nil, nil
	}
	triple, err := goTargetTriple(goos, goarch)
	if err != nil {
		return nil, err
	}
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	seen := map[string]string{}
	var bundled []string
	for _, entry := range cfg.Bundle.ExternalBin {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		base := filepath.FromSlash(entry)
		if !filepath.IsAbs(base) {
			base = filepath.Join(appDir, base)
		}
		src := base + "-" + triple + ext
		info, err := os.Stat(src)
		if err != nil {
			return nil, fmt.Errorf("externalBin %q: %s not found; Tauri-style sidecars need one binary per target named <path>-<target-triple>%s", entry, src, ext)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("externalBin %q: %s is not a regular file", entry, src)
		}
		name := filepath.Base(base) + ext
		if strings.EqualFold(name, mainBinary) {
			return nil, fmt.Errorf("externalBin %q would overwrite the app executable %q", entry, mainBinary)
		}
		if prev, dup := seen[strings.ToLower(name)]; dup {
			return nil, fmt.Errorf("externalBin %q and %q both bundle as %q", prev, entry, name)
		}
		seen[strings.ToLower(name)] = entry
		dst := filepath.Join(destDir, name)
		if err := claims.claim(dst, fmt.Sprintf("externalBin %q", entry)); err != nil {
			return nil, err
		}
		if err := copyRegularFile(src, dst); err != nil {
			return nil, fmt.Errorf("copy externalBin %q: %w", entry, err)
		}
		if err := os.Chmod(dst, 0o755); err != nil {
			return nil, fmt.Errorf("chmod externalBin %q: %w", dst, err)
		}
		bundled = append(bundled, dst)
	}
	return bundled, nil
}
