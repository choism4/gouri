//go:build gouri_port && !android

package plugin

import "github.com/choism4/gouri/internal/port/rfd"

// rfdParent is nothing: rfd has no use for a window with GTK.
func rfdParent(uintptr) *rfd.RawWindowHandle { return nil }
