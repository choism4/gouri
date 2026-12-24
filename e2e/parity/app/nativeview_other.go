//go:build (!darwin && !windows) || ios

package main

import "errors"

func placeNativeView(nativeHost, viewKey, nativeView) (string, error) {
	return "", errors.New("the parity app has a native view on macOS and Windows only")
}
