//go:build darwin && !ios

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/reveal_item_in_dir.rs, the module imp of macOS.

package tauripluginopener

import (
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

func revealItemsInDir(paths []string) error {
	var err error
	objc.AutoreleasePool(func() {
		urls := make([]pureobjc.ID, len(paths))
		for i, p := range paths {
			urls[i] = pureobjc.ID(objc.Class("NSURL")).Send(objc.Sel("fileURLWithPath:"), objc.NSString(p))
		}
		workspace := pureobjc.ID(objc.Class("NSWorkspace")).Send(objc.Sel("sharedWorkspace"))
		err = objc.Try(workspace, "activateFileViewerSelectingURLs:", objc.NSArray(urls...))
	})
	return err
}
