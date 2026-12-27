package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

type debRelation struct {
	key    string
	values []string
}

func debRelations(deb core.DebConfig) []debRelation {
	return []debRelation{
		{"Depends", deb.Depends}, {"Recommends", deb.Recommends}, {"Provides", deb.Provides},
		{"Conflicts", deb.Conflicts}, {"Replaces", deb.Replaces},
	}
}

func debConfig(cfg core.Config) core.DebConfig {
	if cfg.Bundle.Linux != nil && cfg.Bundle.Linux.Deb != nil {
		return *cfg.Bundle.Linux.Deb
	}
	return core.DebConfig{}
}

// A leading slash denotes the root of the installed package.
func debFileTarget(key string) (string, error) { return linuxFileTarget(key, "deb") }

func linuxFileTarget(key, format string) (string, error) {
	rel := path.Clean(strings.TrimLeft(filepath.ToSlash(key), "/"))
	if rel == "." || !fs.ValidPath(rel) || strings.ContainsAny(rel, "\\\r\n\x00") {
		return "", fmt.Errorf("bundle.linux.%s.files key %q is not a path inside the package", format, key)
	}
	return rel, nil
}

func debFileSource(dir, name string) string {
	src := filepath.FromSlash(name)
	if !filepath.IsAbs(src) {
		src = filepath.Join(dir, src)
	}
	return src
}

// Debian's changelog is part of the tree used by the AppImage as well.
// Additional .deb files and maintainer scripts are specific to the .deb.
func debInstallTree(dir string, cfg core.Config, app builtApp, withFiles bool) ([]linuxTreeFile, error) {
	deb := debConfig(cfg)
	files, err := linuxInstallTree(dir, cfg, app, deb.DesktopTemplate)
	if err != nil {
		return nil, err
	}
	if deb.Changelog != "" {
		data, err := debChangelog(debFileSource(dir, deb.Changelog))
		if err != nil {
			return nil, fmt.Errorf("bundle.linux.deb.changelog: %w", err)
		}
		files = append(files, linuxTreeFile{rel: "usr/share/doc/" + cfg.ProductName + "/changelog.gz", data: data, mode: 0o644})
	}
	if !withFiles || len(deb.Files) == 0 {
		return files, nil
	}
	return linuxCustomFiles(files, dir, deb.Files, "deb")
}

func linuxCustomFiles(files []linuxTreeFile, dir string, extra map[string]string, format string) ([]linuxTreeFile, error) {
	prefix := "bundle.linux." + format + ".files"
	for _, key := range slices.Sorted(maps.Keys(extra)) {
		dest, err := linuxFileTarget(key, format)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(extra[key]) == "" {
			return nil, fmt.Errorf(prefix+" source for %q is empty", key)
		}
		src := debFileSource(dir, extra[key])
		err = filepath.WalkDir(src, func(p string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(src, p)
			if err != nil {
				return err
			}
			target, err := linuxFileTarget(path.Join(dest, filepath.ToSlash(rel)), format)
			if err != nil {
				return err
			}
			if entry.IsDir() {
				files = append(files, linuxTreeFile{rel: target, dir: true})
				return nil
			}
			info, err := os.Stat(p)
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%s is not a regular file", p)
			}
			mode := int64(0o644)
			if info.Mode()&0o111 != 0 {
				mode = 0o755
			}
			files = append(files, linuxTreeFile{rel: target, src: p, mode: mode})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf(prefix+" %q: %w", key, err)
		}
	}
	slices.SortFunc(files, func(a, b linuxTreeFile) int { return strings.Compare(a.rel, b.rel) })
	// Refuse ambiguous archives, including a file also used as a directory.
	regular := map[string]bool{}
	for _, file := range files {
		for p := file.rel; p != "." && p != "/"; p = path.Dir(p) {
			if isFile, seen := regular[p]; isFile || (seen && p == file.rel && !file.dir) {
				return nil, fmt.Errorf(prefix+" would install a second file at /%s", p)
			}
		}
		regular[file.rel] = !file.dir
	}
	return files, nil
}

func debChangelog(src string) ([]byte, error) {
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var b bytes.Buffer
	w, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(w, f); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func debScripts(dir string, deb core.DebConfig) ([]linuxTreeFile, error) {
	var files []linuxTreeFile
	for _, s := range []struct{ key, name, src string }{
		{"preInstallScript", "preinst", deb.PreInstallScript},
		{"postInstallScript", "postinst", deb.PostInstallScript},
		{"preRemoveScript", "prerm", deb.PreRemoveScript},
		{"postRemoveScript", "postrm", deb.PostRemoveScript},
	} {
		if s.src == "" {
			continue
		}
		src := debFileSource(dir, s.src)
		info, err := os.Stat(src)
		if err != nil {
			return nil, fmt.Errorf("bundle.linux.deb.%s: %w", s.key, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("bundle.linux.deb.%s: %s is not a regular file", s.key, src)
		}
		files = append(files, linuxTreeFile{rel: s.name, src: src, mode: 0o755})
	}
	return files, nil
}
