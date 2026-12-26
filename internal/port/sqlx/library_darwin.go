// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build !ios

package sqlx

import "github.com/ebitengine/purego"

func openLibrary(path string) (uintptr, error) {
	if path == "" {
		path = "/usr/lib/libsqlite3.dylib"
	}
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
}

func symbol(library uintptr, name string) (uintptr, error) { return purego.Dlsym(library, name) }
