// SPDX-License-Identifier: Apache-2.0 OR MIT
package helpers

import "syscall"

func hostVersion() string { v, _ := syscall.Sysctl("kern.osproductversion"); return v }
