// Package cargotarget maps Go builds to the Rust targets used by Tauri.
package cargotarget

import "fmt"

// DesktopTriple is shared by build hooks, external binaries and dependency selection.
func DesktopTriple(goos, goarch string) (string, error) {
	arch := map[string]string{
		"amd64":   "x86_64",
		"arm64":   "aarch64",
		"386":     "i686",
		"riscv64": "riscv64gc",
	}[goarch]
	switch goos {
	case "darwin":
		if arch == "x86_64" || arch == "aarch64" {
			return arch + "-apple-darwin", nil
		}
	case "windows":
		if arch == "x86_64" || arch == "aarch64" || arch == "i686" {
			return arch + "-pc-windows-msvc", nil
		}
	case "linux":
		if goarch == "arm" {
			return "armv7-unknown-linux-gnueabihf", nil
		}
		if arch != "" {
			return arch + "-unknown-linux-gnu", nil
		}
	}
	return "", fmt.Errorf("no Rust target triple for %s/%s", goos, goarch)
}
