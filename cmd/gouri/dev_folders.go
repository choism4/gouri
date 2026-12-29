package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/gitignore"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// Tauri resolves both CLI and config folders against the backend directory
// and keeps running if an additional folder does not exist.
func resolveWatchFolders(dir string, folders []string, stderr io.Writer) []string {
	var roots []string
	seen := make(map[string]bool)
	for _, folder := range folders {
		if !filepath.IsAbs(folder) {
			folder = filepath.Join(dir, folder)
		}
		real, err := filepath.EvalSymlinks(folder)
		if err != nil {
			fmt.Fprintf(stderr, "gouri dev: additional watch folder %q not found, ignoring\n", folder)
			continue
		}
		if info, err := os.Stat(real); err == nil && info.IsDir() && !seen[real] {
			roots = append(roots, real)
			seen[real] = true
		}
	}
	return roots
}

func (w *devWatcher) snapshot() (map[string]fileStamp, error) {
	stamps := make(map[string]fileStamp)
	if err := w.scanFolder(w.root, false, stamps); err != nil {
		return nil, err
	}
	for _, dir := range w.additional {
		if err := w.scanFolder(dir, true, stamps); err != nil {
			return nil, err
		}
	}
	if _, linked := stamps[filepath.Join(w.root, migrate.ProjectLinkName)]; linked {
		files, err := migrate.LinkedInputFiles(w.root)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			info, err := os.Stat(file)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			stamps[file] = fileStamp{modUnixNano: info.ModTime().UnixNano(), size: info.Size()}
		}
	}
	return stamps, nil
}

// Use the existing gitignore implementation for .taurignore and
// TAURI_CLI_WATCHER_IGNORE_FILENAME, including nested ignore files.
func watchRules(dir string, additional bool) []*gitignore.Gitignore {
	names := []string{".taurignore", os.Getenv("TAURI_CLI_WATCHER_IGNORE_FILENAME")}
	if additional {
		names = append(names, ".gitignore")
	}
	var rules []*gitignore.Gitignore
	for _, name := range names {
		if name == "" || !filepath.IsLocal(name) || filepath.Base(name) != name {
			continue
		}
		file := filepath.Join(dir, name)
		if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() {
			continue
		}
		b := gitignore.NewBuilder(dir).WindowsSeparators(filepath.Separator == '\\')
		b.AddFile(file)
		if g, err := b.Build(); err == nil && !g.IsEmpty() {
			rules = append(rules, g)
		}
	}
	return rules
}

func (w *devWatcher) scanFolder(root string, additional bool, stamps map[string]fileStamp) error {
	rules := make(map[string][]*gitignore.Gitignore)
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if (path != root || additional) && errors.Is(walkErr, fs.ErrNotExist) {
				return nil // removed while walking
			}
			return walkErr
		}
		name := d.Name()
		if path != root {
			if additional && filepath.Dir(path) == root && strings.HasPrefix(name, ".") {
				return skipWatchEntry(d)
			}
			for _, rule := range rules[filepath.Dir(path)] {
				if rule.Matched(path, d.IsDir()).IsIgnore() {
					return skipWatchEntry(d)
				}
			}
		}
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || strings.HasPrefix(name, ".gouri-dist-sync-") ||
				w.ignore[filepath.Clean(path)] || (!additional && (path == w.servedDist || name == "build" || strings.HasSuffix(name, ".app"))) ||
				(additional && path != root && (name == "target" || name == "gen")) {
				return filepath.SkipDir
			}
			inherited := rules[filepath.Dir(path)]
			rules[path] = append(inherited[:len(inherited):len(inherited)], watchRules(path, additional)...)
			return nil
		}
		// A folder explicitly selected by the user also watches data files,
		// even when their extensions are unknown to the Go source watcher.
		if additional {
			if name == "Cargo.lock" || name == ".DS_Store" || name == core.CLIOverrideConfigFileName {
				return nil
			}
		} else if !isWatchedFile(path) {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		stamps[path] = fileStamp{modUnixNano: info.ModTime().UnixNano(), size: info.Size()}
		return nil
	})
}

func skipWatchEntry(d fs.DirEntry) error {
	if d.IsDir() {
		return filepath.SkipDir
	}
	return nil
}
