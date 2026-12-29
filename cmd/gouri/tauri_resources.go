package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/glob"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

// Use Tauri's ResourcePaths at build time, after hooks can generate files.
// The process working directory is shared, so resolve sources against the
// project's directory without changing it.
func bundleTauriResources(appDir string, bundle core.BundleConfig, root string, claims outputClaims) ([]string, error) {
	var bundled []string
	for _, entry := range bundle.Resources {
		raw := filepath.FromSlash(entry.Source)
		if tauriutils.ResourceRelPath(raw) == "" {
			return nil, &tauriutils.ResourcePathNotFoundError{Path: ""}
		}
		source, base := raw, resourceGlobBase(raw)
		isGlob := strings.Contains(raw, "*")
		if !filepath.IsAbs(source) {
			// The project directory is literal even if its name contains glob metacharacters.
			base = filepath.Join(appDir, base)
			dir := appDir
			if isGlob {
				dir = glob.Escape(dir)
			}
			source = strings.TrimSuffix(dir, string(filepath.Separator)) + string(filepath.Separator) + raw
		}
		target := filepath.FromSlash(entry.Dest)
		keep := isGlob && (entry.Dest == "" || bundle.PreserveResourceGlobPaths)
		if entry.Dest == "" {
			target = raw
			if isGlob {
				target = resourceGlobBase(raw)
			}
		}
		paths := tauriutils.NewResourcePathsFromMap(map[string]string{source: target}, true)
		for {
			r, err, ok := paths.Next()
			if !ok {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("bundle.resources %q: %w", entry.Source, err)
			}
			if keep {
				rel, err := filepath.Rel(base, r.Path)
				if err != nil || !filepath.IsLocal(rel) {
					return nil, fmt.Errorf("invalid resource match %q for %q", r.Path, entry.Source)
				}
				r.Target = filepath.Join(tauriutils.ResourceRelPath(target), rel)
			}
			if !filepath.IsLocal(r.Target) || r.Target == "." {
				return nil, fmt.Errorf("invalid bundle resource destination %q", r.Target)
			}
			dst := filepath.Join(root, r.Target)
			if err := claims.claim(dst, fmt.Sprintf("bundle.resources %q", entry.Source)); err != nil {
				return nil, err
			}
			if err := copyTauriResource(r.Path, dst); err != nil {
				return nil, fmt.Errorf("copy resource %q -> %q: %w", r.Path, dst, err)
			}
			bundled = append(bundled, dst)
		}
	}
	return bundled, nil
}

func resourceGlobBase(pattern string) string {
	if i := strings.IndexAny(pattern, "*?["); i >= 0 {
		pattern = pattern[:i]
	}
	dir, _ := filepath.Split(pattern)
	if dir == "" {
		return "."
	}
	return dir
}

// Tauri's bundler copies file contents even if a source is a symlink.
// Its target can live outside the selected resource tree.
func copyTauriResource(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file", src)
	}
	if prev, err := os.Lstat(dst); err == nil {
		if !prev.Mode().IsRegular() {
			return fmt.Errorf("destination %q is not a regular file", dst)
		}
		if os.SameFile(info, prev) {
			return nil
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return copyRegularFile(src, dst)
}
