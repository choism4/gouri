package desktopdialog

import (
	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/windialog"
)

func rfdParent(window uintptr) *rfd.RawWindowHandle {
	if window == 0 {
		window = windialog.DialogOwnerWindow()
	}
	return &rfd.RawWindowHandle{HWND: window}
}
