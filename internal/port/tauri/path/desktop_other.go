//go:build !windows

package path

func platformKnownFolder([16]byte) (string, bool) {
	return "", false
}
