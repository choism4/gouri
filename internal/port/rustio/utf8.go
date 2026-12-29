// Copyright (c) 2020 LaunchBadge, LLC
// SPDX-License-Identifier: MIT OR Apache-2.0

package rustio

import (
	"fmt"
	"unicode/utf8"
)

// CheckUTF8 has the text of the Utf8Error of Rust.
func CheckUTF8(b []byte) error {
	for i := 0; i < len(b); {
		_, size := utf8.DecodeRune(b[i:])
		if size > 1 || b[i] < utf8.RuneSelf {
			i += size
			continue
		}
		rest := b[i:]
		if !utf8.FullRune(rest) {
			return fmt.Errorf("incomplete utf-8 byte sequence from index %d", i)
		}
		wrong := 1
		for wrong < len(rest) && !utf8.FullRune(rest[:wrong+1]) {
			wrong++
		}
		return fmt.Errorf("invalid utf-8 sequence of %d bytes from index %d", wrong, i)
	}
	return nil
}
