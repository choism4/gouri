// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from heck 0.5.0, src/lower_camel.rs.

package heck

import "strings"

// ToLowerCamelCase converts a command argument name as tauri-macros does.
func ToLowerCamelCase(s string) string {
	return transform(s, func(word string, b *strings.Builder) {
		if b.Len() == 0 {
			lowercase(word, b)
		} else {
			capitalize(word, b)
		}
	}, func(*strings.Builder) {})
}
