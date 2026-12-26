// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build !android

package sqlx

import "github.com/ebitengine/purego"

// WebKitGTK is linked with this library, so it is there wherever an application of Tauri runs.
func openLibrary(path string) (uintptr, error) {
	if path == "" {
		path = "libsqlite3.so.0"
	}
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
}

func symbol(library uintptr, name string) (uintptr, error) { return purego.Dlsym(library, name) }
