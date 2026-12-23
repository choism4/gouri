// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from heck 0.5.0, src/kebab.rs.

package heck

import "strings"

// ToKebabCase converts s to kebab-case.
func ToKebabCase(s string) string {
	return transform(s, lowercase, func(b *strings.Builder) {
		b.WriteByte('-')
	})
}
