//go:build unix && !solaris

// SPDX-License-Identifier: Apache-2.0 OR MIT

package helpers

import (
	"os"
	"syscall"
)

func flockOp(f *os.File, how int) error {
	for {
		err := syscall.Flock(int(f.Fd()), how)
		if err == syscall.EINTR {
			continue
		}
		return err
	}
}
