// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// From muda 0.20.0 src/platform_impl/gtk/mnemonic.rs.
package gtk

import "strings"

func ToGTK(s string) string   { return convert(s, '&', '_') }
func FromGTK(s string) string { return convert(s, '_', '&') }
func convert(s string, src, dst byte) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case dst:
			out.WriteByte(dst)
			out.WriteByte(dst)
		case src:
			if i+1 < len(s) && s[i+1] == src {
				i++
				out.WriteByte(src)
			} else {
				out.WriteByte(dst)
			}
		default:
			out.WriteByte(s[i])
		}
	}
	return out.String()
}
