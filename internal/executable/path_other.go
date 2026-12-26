// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build !darwin || ios

package executable

import "os"

// purego needs cgo on iOS.
func path() (string, error) { return os.Executable() }
