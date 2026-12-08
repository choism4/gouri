//go:build windows || (!unix && !windows)

package runtime

// RaiseFileDescriptorLimit is a no-op on platforms without POSIX RLIMIT_NOFILE.
func RaiseFileDescriptorLimit(target uint64) error {
	_ = target
	return nil
}
