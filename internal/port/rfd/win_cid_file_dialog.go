// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/backend/win_cid/file_dialog/dialog_ffi.rs.

package rfd

import "strings"

// winFilters are the names and the patterns that add_filters makes.
func winFilters(filters []Filter) [][2]string {
	if len(filters) == 0 {
		return [][2]string{{"All Files", "*.*"}}
	}
	out := make([][2]string, 0, len(filters))
	for _, f := range filters {
		var patterns strings.Builder
		for i, ext := range f.Extensions {
			if i > 0 {
				patterns.WriteByte(';')
			}
			patterns.WriteString("*." + ext)
		}
		out = append(out, [2]string{f.Name, patterns.String()})
	}
	return out
}
