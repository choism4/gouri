package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func resolvePathWithSymlinks(path string) (string, error) {
	return resolveFSPath(path, true)
}

// Resolve components in lookup order. Cleaning a link's contents before
// walking them would give ".." the wrong parent after another link.
func resolveFSPath(path string, followFinal bool) (string, error) {
	if !filepath.IsAbs(path) || !validFSPath(path) {
		return "", os.ErrInvalid
	}
	root, rest := splitFSRoot(path)
	current := root
	links := 0
	for len(rest) > 0 {
		var part string
		part, rest, _ = strings.Cut(rest, string(filepath.Separator))
		switch part {
		case "", ".":
			continue
		case "..":
			current = filepath.Dir(current)
			continue
		}
		next := filepath.Join(current, part)
		info, err := os.Lstat(next)
		if errors.Is(err, os.ErrNotExist) {
			// Only a genuinely absent component starts an unexamined suffix.
			if hasParentDirComponent(rest) {
				return "", os.ErrInvalid
			}
			return filepath.Join(next, rest), nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 && (followFinal || rest != "") {
			links++
			if links > 40 {
				return "", errors.New("too many symbolic links")
			}
			target, err := os.Readlink(next)
			if err != nil {
				return "", err
			}
			if target == "" || !validFSPath(target) {
				return "", os.ErrInvalid
			}
			if filepath.IsAbs(target) {
				current, target = splitFSRoot(target)
			} else if filepath.VolumeName(target) != "" || os.IsPathSeparator(target[0]) {
				return "", os.ErrInvalid
			}
			if rest != "" {
				target += string(filepath.Separator) + rest
			}
			rest = target
			continue
		}
		if rest != "" && !info.IsDir() {
			return "", errors.New("path component is not a directory")
		}
		current, err = diskPath(next)
		if err != nil {
			return "", err
		}
	}
	return current, nil
}

func splitFSRoot(path string) (string, string) {
	path = filepath.FromSlash(path)
	n := len(filepath.VolumeName(path))
	return path[:n] + string(filepath.Separator), strings.TrimLeft(path[n:], string(filepath.Separator))
}
