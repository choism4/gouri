package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// outputClaims records which part of the build wrote each file of a bundle, so a resource
// or sidecar that would land on a file the build already produced (the executable, a
// bundled DLL or library, the .desktop entry, the icon) is an error instead of a silent
// overwrite. Paths compare case-insensitively: Windows and default macOS volumes are.
type outputClaims map[string]outputClaim

type outputClaim struct {
	path  string
	owner string
}

func claimKey(path string) string { return strings.ToLower(filepath.Clean(path)) }

// claim registers path for owner, failing when another owner already wrote it.
func (c outputClaims) claim(path, owner string) error {
	if c == nil {
		return nil
	}
	k := claimKey(path)
	if prev, ok := c[k]; ok && prev.owner != owner {
		return fmt.Errorf("%s would overwrite %s, written by %s; choose a different destination", owner, path, prev.owner)
	}
	c[k] = outputClaim{path: filepath.Clean(path), owner: owner}
	return nil
}

func (c outputClaims) claimAll(paths []string, owner string) error {
	for _, p := range paths {
		if err := c.claim(p, owner); err != nil {
			return err
		}
	}
	return nil
}

// claimCopy registers every file that copying src (a file or directory tree) to dst will
// create.
func (c outputClaims) claimCopy(src, dst, owner string) error {
	if c == nil {
		return nil
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return c.claim(dst, owner)
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		return c.claim(filepath.Join(dst, rel), owner)
	})
}

// files returns every claimed path, sorted: the exact set of files the build wrote, which
// installers package instead of whatever else sits in the output directory.
func (c outputClaims) files() []string {
	out := make([]string, 0, len(c))
	for _, v := range c {
		out = append(out, v.path)
	}
	sort.Strings(out)
	return out
}
