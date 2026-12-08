//go:build unix

package runtime

import (
	"fmt"
	"syscall"
)

// RaiseFileDescriptorLimit raises RLIMIT_NOFILE soft limit to at least target
// (capped at the OS hard limit) so WebKitGTK/WKWebView subprocesses and local asset
// file serving do not exhaust open file descriptors.
func RaiseFileDescriptorLimit(target uint64) error {
	if target == 0 {
		return nil
	}
	var lim syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &lim); err != nil {
		return fmt.Errorf("runtime: getrlimit RLIMIT_NOFILE: %w", err)
	}
	if lim.Cur >= target {
		return nil
	}
	next := target
	if lim.Max > 0 && next > lim.Max {
		next = lim.Max
	}
	if next <= lim.Cur {
		return nil
	}
	lim.Cur = next
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &lim); err != nil {
		return fmt.Errorf("runtime: setrlimit RLIMIT_NOFILE (%d): %w", next, err)
	}
	return nil
}
