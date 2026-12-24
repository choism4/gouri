// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/reveal_item_in_dir.rs.
// Note: Go uses OS commands (open -R / explorer.exe /select, / xdg-open)
// rather than AppKit ObjC, Win32 ILCreateFromPathW, or zbus D-Bus bindings.

package tauripluginopener

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

// RevealItemInDir mirrors reveal_item_in_dir.
func RevealItemInDir(p string) error {
	canon, err := filepath.EvalSymlinks(p)
	if err != nil {
		return err
	}
	canon, err = filepath.Abs(canon)
	if err != nil {
		return err
	}
	return revealItemsInDir([]string{canon})
}

// RevealItemsInDir mirrors reveal_items_in_dir.
func RevealItemsInDir(paths []string) error {
	canon := make([]string, 0, len(paths))
	for _, p := range paths {
		c, err := filepath.EvalSymlinks(p)
		if err != nil {
			return err
		}
		c, err = filepath.Abs(c)
		if err != nil {
			return err
		}
		canon = append(canon, c)
	}
	return revealItemsInDir(canon)
}

func revealItemsInDir(paths []string) error {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return errUnsupportedPlatform()
	}
	if len(paths) == 0 {
		return nil
	}
	switch runtime.GOOS {
	case "darwin":
		args := append([]string{"-R", "--"}, paths...)
		return exec.Command("/usr/bin/open", args...).Run()
	case "windows":
		for _, p := range paths {
			parent := filepath.Dir(p)
			if parent == p {
				return errNoParent(p)
			}
			_ = exec.Command("explorer.exe", "/select,"+p).Start()
		}
		return nil
	default:
		parent := filepath.Dir(paths[0])
		return exec.Command("xdg-open", parent).Start()
	}
}
