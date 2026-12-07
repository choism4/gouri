//go:build !windows

package migrate

func isWindowsSession0() bool {
	return false
}
