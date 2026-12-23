// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from heck 0.5.0, src/title.rs.

package heck

import "strings"

// ToTitleCase converts s to Title Case.
func ToTitleCase(s string) string {
	return transform(s, capitalize, func(b *strings.Builder) {
		b.WriteByte(' ')
	})
}
