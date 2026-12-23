//go:build !darwin || ios

package macos

// native is nil where there is no AppKit; tests put a fake in its place.
func native() appkit { return nil }
