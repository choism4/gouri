//go:build linux

// SPDX-License-Identifier: Apache-2.0 OR MIT

package helpers

import "syscall"

// nfsSuperMagic matches libc::NFS_SUPER_MAGIC used in src/helpers/flock.rs:235.
const nfsSuperMagic = 0x6969

func isOnNFSMount(path string) bool {
	var buf syscall.Statfs_t
	if err := syscall.Statfs(path, &buf); err != nil {
		return false
	}
	return uint64(buf.Type) == nfsSuperMagic
}
