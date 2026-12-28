//go:build linux && !android

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/reveal_item_in_dir.rs, the module imp of Linux.

package tauripluginopener

import (
	"errors"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/dbus"
	"github.com/choism4/gouri/internal/port/open"
	"github.com/choism4/gouri/internal/port/url"
)

// revealItemsInDir differs where no file manager is on the bus. Upstream asks the portal then, but with the names of
// its service and its interface exchanged, so that it always fails. This opens the folder of the first path.
func revealItemsInDir(paths []string) error {
	err := revealWithFileManager1(paths)
	if err == nil || len(paths) == 0 {
		return err
	}
	if e := open.ThatDetached(filepath.Dir(paths[0])); e != nil {
		return errors.Join(err, e)
	}
	return nil
}

func revealWithFileManager1(paths []string) error {
	connection, err := dbus.Session(nil)
	if err != nil {
		return err
	}
	defer connection.Close()
	uris := make([]string, len(paths))
	for i, p := range paths {
		// Url::from_file_path encodes each Unix path component separately.
		uris[i] = "file://" + url.UTF8PercentEncode(p, url.SpecialPathSegmentSet.Remove('/'))
	}
	const name = "org.freedesktop.FileManager1"
	_, err = connection.Call(name, "/org/freedesktop/FileManager1", name, "ShowItems", uris, "")
	return err
}
