// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The part of the scenario "states" that only Windows has, as the module win32 of probe/src/states.rs.

package main

import (
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

type rect struct{ left, top, right, bottom int32 }

// placement is WINDOWPLACEMENT.
type placement struct {
	length, flags, showCmd uint32
	minimized, maximized   [2]int32
	normal                 rect
}

func user32(name string, args ...uintptr) uintptr {
	r, _, _ := win32.User32DLL.NewProc(name).Call(args...)
	return r
}

func init() {
	const (
		wmClose, wmGetMinMaxInfo, wmSysCommand, wmDPIChanged = 0x0010, 0x0024, 0x0112, 0x02E0
		scMinimize, scMaximize, scRestore                    = 0xF020, 0xF030, 0xF120
		gwlStyle, gwlExStyle                                 = ^uintptr(15), ^uintptr(19)
	)
	nativeState = func(h uintptr) object {
		p, r, limits := &placement{}, &rect{}, &[10]int32{}
		p.length = uint32(unsafe.Sizeof(*p))
		win32.User32DLL.NewProc("GetWindowPlacement").Call(h, uintptr(unsafe.Pointer(p)))
		win32.User32DLL.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(r)))
		win32.User32DLL.NewProc("SendMessageW").Call(h, wmGetMinMaxInfo, 0, uintptr(unsafe.Pointer(limits)))
		return object{
			"style": uint32(user32("GetWindowLongW", h, gwlStyle)), "extended style": uint32(user32("GetWindowLongW", h, gwlExStyle)),
			"show": p.showCmd, "normal": []int32{p.normal.left, p.normal.top, p.normal.right, p.normal.bottom},
			"rect": []int32{r.left, r.top, r.right, r.bottom}, "track": limits[6:],
			"foreground": user32("GetForegroundWindow") == h,
		}
	}
	command := func(h, command uintptr) error { user32("PostMessageW", h, wmSysCommand, command, 0); return nil }
	// As Windows does it when the window comes to a monitor with another scale.
	scale := func(h, dpi, before uintptr) error {
		r := &rect{}
		win32.User32DLL.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(r)))
		r.right = r.left + (r.right-r.left)*int32(dpi)/int32(before)
		r.bottom = r.top + (r.bottom-r.top)*int32(dpi)/int32(before)
		win32.User32DLL.NewProc("SendMessageW").Call(h, wmDPIChanged, dpi|dpi<<16, uintptr(unsafe.Pointer(r)))
		return nil
	}
	systemStates = func(main, other uintptr) []state {
		return []state{
			{"maximize button", func() error { return command(main, scMaximize) }},
			{"restore button", func() error { return command(main, scRestore) }},
			{"minimize button", func() error { return command(main, scMinimize) }},
			{"restore from the taskbar", func() error { return command(main, scRestore) }},
			{"scale 1.5", func() error { return scale(other, 144, 96) }},
			{"scale 1", func() error { return scale(other, 96, 144) }},
		}
	}
	closeAsUser = func(h uintptr) error { user32("PostMessageW", h, wmClose, 0, 0); return nil }
}
