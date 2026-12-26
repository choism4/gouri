package rustio

import (
	"fmt"
	"strings"
	"syscall"
)

const nulText = "strings passed to WinAPI cannot contain NULs"

// text is in the language of the person. That of package syscall is English.
func text(e syscall.Errno) string {
	const fromSystem, ignoreInserts = 0x1000, 0x200
	buffer := make([]uint16, 2048)
	n, err := syscall.FormatMessage(fromSystem|ignoreInserts, 0, uint32(e), 0, buffer, nil)
	if err != nil {
		if errno, ok := err.(syscall.Errno); ok {
			return fmt.Sprintf("OS Error %d (FormatMessageW() returned error %d)", uint(e), uint(errno))
		}
		return e.Error()
	}
	return strings.TrimRight(syscall.UTF16ToString(buffer[:n]), " \r\n\t")
}
