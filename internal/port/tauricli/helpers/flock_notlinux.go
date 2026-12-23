//go:build !linux

// SPDX-License-Identifier: Apache-2.0 OR MIT

package helpers

func isOnNFSMount(string) bool {
	return false
}
