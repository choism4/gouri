//go:build gouri_port

package plugin

import (
	"github.com/choism4/gouri/internal/port/rfd"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

func rfdParent(window uintptr) *rfd.RawWindowHandle {
	if window == 0 {
		window = winrt.DialogOwnerWindow()
	}
	return &rfd.RawWindowHandle{HWND: window}
}
