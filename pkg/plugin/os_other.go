//go:build !darwin

package plugin

import "runtime"

func detectOSVersion() string {
	return runtime.GOOS
}
