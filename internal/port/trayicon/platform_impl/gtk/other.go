//go:build !linux || android

// SPDX-License-Identifier: Apache-2.0 OR MIT
package gtk

import "os"

// No AppIndicator loader on these hosts. Used only by the portable fakes.
func safeDirectory(os.FileInfo) bool { return true }
