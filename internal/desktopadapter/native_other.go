//go:build ios || android || (!darwin && !windows && !linux)

package desktopadapter

// SystemNative is empty where there is no desktop.
func SystemNative() Native { return Native{} }
