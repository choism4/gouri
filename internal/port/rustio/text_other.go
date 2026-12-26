//go:build !windows

package rustio

import (
	"strings"
	"syscall"
)

const nulText = "file name contained an unexpected NUL byte"

func text(e syscall.Errno) string {
	s := e.Error()
	return strings.ToUpper(s[:1]) + s[1:]
}
