// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriutils

import "github.com/choism4/gouri/internal/executable"

func currentExe() (string, error) { return executable.Path() }
