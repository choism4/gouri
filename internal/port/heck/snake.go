// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from heck 0.5.0, src/snake.rs.

package heck

import "strings"

// ToSnakeCase converts s to snake_case.
func ToSnakeCase(s string) string {
	return transform(s, lowercase, func(b *strings.Builder) {
		b.WriteByte('_')
	})
}

// ToSnekCase is an alias for ToSnakeCase.
func ToSnekCase(s string) string {
	return ToSnakeCase(s)
}
