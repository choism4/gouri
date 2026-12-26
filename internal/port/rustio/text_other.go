//go:build !windows

package rustio

import (
	"errors"
	"runtime"
	"strings"
	"syscall"
)

const nulText = "file name contained an unexpected NUL byte"

const connectionReset = syscall.ECONNRESET

// lookupError has the text of gai_strerror. All that is not a missing name counts as one to try again.
func lookupError(notFound bool) error {
	why := "Temporary failure in name resolution"
	if notFound && (runtime.GOOS == "darwin" || runtime.GOOS == "ios") {
		why = "nodename nor servname provided, or not known"
	} else if notFound {
		why = "Name or service not known"
	}
	return errors.New("failed to lookup address information: " + why)
}

func text(e syscall.Errno) string {
	s := e.Error()
	return strings.ToUpper(s[:1]) + s[1:]
}
