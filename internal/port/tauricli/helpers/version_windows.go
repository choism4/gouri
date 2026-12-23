// SPDX-License-Identifier: Apache-2.0 OR MIT
package helpers

import (
	"fmt"
	"syscall"
)

func hostVersion() string {
	v, err := syscall.GetVersion()
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", byte(v), byte(v>>8), v>>16)
}
