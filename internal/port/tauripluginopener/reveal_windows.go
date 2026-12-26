// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/reveal_item_in_dir.rs, the module imp of Windows, and
// src/windows_shell_path.rs.

package tauripluginopener

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/choism4/gouri/internal/port/open"
	"github.com/choism4/gouri/internal/port/rustpath"
)

func canonicalize(p string) (string, error) {
	full, err := absolute(rustpath.Windows.Simplified(p))
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(full); err != nil {
		return "", errors.New("path doesn't exist")
	}
	return full, nil
}

// absolute does not resolve links.
func absolute(p string) (string, error) {
	switch {
	case p == "":
		return "", errors.New("cannot make an empty path absolute")
	case strings.HasPrefix(p, `\\?\`):
		if strings.IndexByte(p, 0) >= 0 {
			return "", errors.New("strings passed to WinAPI cannot contain NULs")
		}
		return p, nil
	case len(p) == 2 && filepath.VolumeName(p) == p:
		return p, nil // GetFullPathNameW would return the current directory of the drive
	}
	full, err := syscall.FullPath(p)
	if err != nil {
		return "", open.IOError(err)
	}
	return full, nil
}

// shellParentPath is shell_parent_path: the parent of C:\ is "", and that of \\server\share is \\server.
func shellParentPath(p string) (string, bool) {
	volume := filepath.VolumeName(p)
	if strings.Trim(p[len(volume):], `\/`) != "" {
		if parent := filepath.Dir(p); parent != "." {
			return parent, true
		}
		return "", true
	}
	switch {
	case strings.HasPrefix(volume, `\\?\`) || strings.HasPrefix(volume, `\\.\`) || volume == "":
		return "", false
	case strings.HasPrefix(volume, `\\`):
		host, _, _ := strings.Cut(volume[2:], `\`)
		return `\\` + host, true
	}
	return "", true
}

func revealItemsInDir(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	var parents []string
	grouped := map[string][]string{}
	for _, p := range paths {
		parent, ok := shellParentPath(p)
		if !ok {
			return errNoParent(p)
		}
		if grouped[parent] == nil {
			parents = append(parents, parent)
		}
		grouped[parent] = append(grouped[parent], p)
	}
	return open.InApartment(func() error {
		for _, parent := range parents {
			if err := revealIn(parent, grouped[parent]); err != nil {
				return err
			}
		}
		return nil
	})
}

func revealIn(parent string, paths []string) error {
	list := func(p string) (open.ItemIDList, error) {
		l, err := open.NewItemIDList(p)
		if err != nil {
			return 0, &Error{Msg: fmt.Sprintf("Failed to convert path '%s' to ITEMIDLIST", p), Cause: err}
		}
		return l, nil
	}
	folder, err := list(parent)
	if err != nil {
		return err
	}
	defer folder.Free()
	items := make([]open.ItemIDList, 0, len(paths))
	for _, p := range paths {
		item, err := list(p)
		if err != nil {
			return err
		}
		defer item.Free()
		items = append(items, item)
	}
	// Upstream says nothing about any other error, and that this one comes although the file is there on some systems.
	if err := open.SelectItems(folder, items); errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		stat, err := os.Stat(paths[0])
		return open.ExecuteItem(parent, err == nil && stat.IsDir())
	}
	return nil
}
