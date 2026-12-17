//go:build android

package android

import "github.com/choism4/gouri/pkg/core"

// NewApp constructs the Android core.App. It mirrors the shape of
// pkg/runtime.NewApp so the factory can wire it in once the linux-implies-
// android build-tag overlap is resolved (see mobile/android/README.md):
// today GOOS=android also selects pkg/runtime's new_linux.go, so this
// package is used directly by the app's main package instead.
func NewApp(opts ...Option) (core.App, error) {
	return NewHost(opts...), nil
}
