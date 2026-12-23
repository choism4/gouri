// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in tauri-runtime: char::is_alphanumeric of the Rust standard library. The unicode package of
// Go knows another version of Unicode, so the answers are in a table that the program in
// testdata/recorder wrote.

package tauriruntime

import "sort"

func isRustAlphanumeric(r rune) bool {
	i := sort.Search(len(alphanumericRanges), func(i int) bool { return alphanumericRanges[i][1] >= r })
	return i < len(alphanumericRanges) && r >= alphanumericRanges[i][0]
}
