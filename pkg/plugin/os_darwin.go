//go:build darwin

package plugin

import (
	"strings"
	"syscall"
)

func detectOSVersion() string {
	if v, err := syscall.Sysctl("kern.osproductversion"); err == nil && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if v, err := syscall.Sysctl("kern.osrelease"); err == nil && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return "unknown"
}
