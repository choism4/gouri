//go:build solaris

// SPDX-License-Identifier: Apache-2.0 OR MIT

package helpers

import "os"

// Solaris lacks flock(2), matching src/helpers/flock.rs:289-293.
func flockOp(*os.File, int) error {
	return nil
}
