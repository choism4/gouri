//go:build !windows

// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginlog

import "os"

func appendTo(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o666)
}
