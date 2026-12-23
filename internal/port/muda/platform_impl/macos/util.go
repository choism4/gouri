// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/macos/util.rs.

package macos

import "strings"

// AppName is app_name.
func (b *Backend) AppName() (name string, ok bool) {
	b.kit.pool(func() {
		app := b.kit.send(b.kit.class("NSRunningApplication"), "currentApplication")
		name, ok = b.kit.goString(b.kit.send(app, "localizedName"))
	})
	return name, ok
}

// stripMnemonic strips single & characters. && is an escaped &.
func stripMnemonic(s string) string {
	var stripped strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '&' {
			stripped.WriteByte(s[i])
		} else if i+1 < len(s) && s[i+1] == '&' {
			i++
			stripped.WriteByte('&')
		}
	}
	return stripped.String()
}
