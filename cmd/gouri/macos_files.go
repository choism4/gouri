package main

import (
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// Tauri's bundle.macOS.files uses destination -> source. A leading slash
// still names a path under Contents. This runs before the app is signed.
func bundleMacOSFiles(appDir, contents string, cfg core.Config, claims outputClaims) ([]string, error) {
	if cfg.Bundle.MacOS == nil || len(cfg.Bundle.MacOS.Files) == 0 {
		return nil, nil
	}
	resolved, err := filepath.EvalSymlinks(contents)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(resolved)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	files := cfg.Bundle.MacOS.Files
	var bundled []string
	for _, target := range slices.Sorted(maps.Keys(files)) {
		dst := filepath.Clean(filepath.FromSlash(strings.TrimLeft(target, "/")))
		if !filepath.IsLocal(dst) || dst == "." {
			return nil, fmt.Errorf("bundle.macOS.files destination %q must be inside Contents", target)
		}
		if files[target] == "" {
			return nil, fmt.Errorf("bundle.macOS.files source for %q is empty", target)
		}
		src := filepath.FromSlash(files[target])
		if !filepath.IsAbs(src) {
			src = filepath.Join(appDir, src)
		}
		src, err := filepath.EvalSymlinks(src)
		if err != nil {
			return nil, fmt.Errorf("bundle.macOS.files %q: %w", target, err)
		}
		if rel, err := filepath.Rel(src, resolved); err == nil && filepath.IsLocal(rel) {
			return nil, fmt.Errorf("bundle.macOS.files source %q contains the output", src)
		}

		owner := fmt.Sprintf("bundle.macOS.files %q", target)
		err = filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			sub, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}
			name := filepath.Join(dst, sub)
			if entry.IsDir() {
				return root.MkdirAll(name, 0755)
			}
			if err := claims.claim(filepath.Join(contents, name), owner); err != nil {
				return err
			}
			if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
				return err
			}
			if entry.Type()&os.ModeSymlink != 0 {
				link, err := os.Readlink(path)
				if err != nil {
					return err
				}
				if old, err := root.Readlink(name); err == nil && old == link {
					return nil
				}
				return root.Symlink(link, name)
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("%q is not a regular file", path)
			}
			return copyMacOSFile(root, path, name)
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", owner, err)
		}
		bundled = append(bundled, filepath.Join(contents, dst))
	}
	return bundled, nil
}

// Replace a previous build's file only once the complete new file is ready.
// Resolve the destination through the bundle root.
func copyMacOSFile(root *os.Root, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.CreateTemp(root.Name(), ".gouri-copy-*")
	if err != nil {
		return err
	}
	tmp := filepath.Base(out.Name())
	defer root.Remove(tmp)
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(info.Mode().Perm())
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(tmp, dst)
}
