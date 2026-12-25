//go:build !darwin

// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriutils

import "os"

func currentExe() (string, error) { return os.Executable() }
