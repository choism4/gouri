// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/reveal_item_in_dir.rs.

package tauripluginopener

// RevealItemInDir mirrors reveal_item_in_dir.
func RevealItemInDir(p string) error { return RevealItemsInDir([]string{p}) }

// RevealItemsInDir mirrors reveal_items_in_dir.
func RevealItemsInDir(paths []string) error {
	canon := make([]string, 0, len(paths))
	for _, p := range paths {
		c, err := canonicalize(p)
		if err != nil {
			return err
		}
		canon = append(canon, c)
	}
	return revealItemsInDir(canon)
}
