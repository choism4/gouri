// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/windows/dark_menu_bar.rs.
//
// Upstream made that file from
// https://github.com/hrydgard/ppsspp/blob/master/Windows/W32Util/UAHMenuBar.cpp and
// https://github.com/ysc3839/win32-darkmode/blob/master/win32-darkmode/DarkMode.h.

package windows

import (
	"sync"
	"unsafe"
)

const (
	WM_UAHDRAWMENU     = 0x0091
	WM_UAHDRAWMENUITEM = 0x0092
)

// UAHMENU and the types below are what the theme of Windows sends with these messages. They are not
// documented.
type UAHMENU struct {
	HMenu   HMENU
	HDC     HDC
	DwFlags uint32
}

type UAHMENUITEMMETRICS0 struct{ Cx, Cy uint32 }

type UAHMENUITEMMETRICS struct {
	RgsizeBar   [2]UAHMENUITEMMETRICS0
	RgsizePopup [4]UAHMENUITEMMETRICS0
}

type UAHMENUPOPUPMETRICS struct {
	Rgcx             [4]uint32
	FUpdateMaxWidths uint32
}

type UAHMENUITEM struct {
	IPosition uint32
	Umim      UAHMENUITEMMETRICS
	Umpm      UAHMENUPOPUPMETRICS
}

type UAHDRAWMENUITEM struct {
	Dis DRAWITEMSTRUCT
	Um  UAHMENU
	Umi UAHMENUITEM
}

// brushes has the two brushes. Upstream makes them once for each thread and deletes them when the
// thread ends. Threads may share a brush, so here they are made once and kept for the process.
var brushes struct {
	sync.Mutex
	made map[brushKey]HBRUSH
}

type brushKey struct {
	sys   Sys
	color uint32
}

// getOrSet is Win32Brush::get_or_set. A brush that could not be made is tried again.
func getOrSet(sys Sys, color uint32) HBRUSH {
	brushes.Lock()
	defer brushes.Unlock()
	key := brushKey{sys, color}
	if brushes.made[key] == 0 {
		if brushes.made == nil {
			brushes.made = map[brushKey]HBRUSH{}
		}
		brushes.made[key] = sys.CreateSolidBrush(color)
	}
	return brushes.made[key]
}

func backgroundBrush(sys Sys) HBRUSH         { return getOrSet(sys, 2829099) }
func selectedBackgroundBrush(sys Sys) HBRUSH { return getOrSet(sys, 4276545) }

// at reads a structure that the message points to. The message owns it.
func at[T any](lparam uintptr) *T { return (*T)(*(*unsafe.Pointer)(unsafe.Pointer(&lparam))) }

// draw draws the part of a dark menu bar that msg is about. hwnd is the window that is handling msg.
func draw(sys Sys, hwnd HWND, msg uint32, lparam uintptr) {
	switch msg {
	case WM_NCACTIVATE, WM_NCPAINT:
		// Draw over the white line below the menu bar.
		// See https://github.com/notepad-plus-plus/notepad-plus-plus/pull/9985.
		mbi := MENUBARINFO{CbSize: uint32(unsafe.Sizeof(MENUBARINFO{}))}
		sys.GetMenuBarInfo(hwnd, OBJID_MENU, 0, &mbi)
		var client RECT
		sys.GetClientRect(hwnd, &client)
		sys.MapWindowPoints(hwnd, 0, &client)
		var window RECT
		sys.GetWindowRect(hwnd, &window)
		client.offset(-window.Left, -window.Top)

		line := client
		line.Bottom = line.Top
		line.Top--
		hdc := sys.GetWindowDC(hwnd)
		sys.FillRect(hdc, &line, backgroundBrush(sys))
		sys.ReleaseDC(hwnd, hdc)

	case WM_UAHDRAWMENU:
		menu := at[UAHMENU](lparam)
		if menu == nil {
			return
		}
		mbi := MENUBARINFO{CbSize: uint32(unsafe.Sizeof(MENUBARINFO{}))}
		sys.GetMenuBarInfo(hwnd, OBJID_MENU, 0, &mbi)
		var window RECT
		sys.GetWindowRect(hwnd, &window)
		rc := mbi.RcBar // in screen coordinates
		rc.offset(-window.Left, -window.Top)
		rc.Top--
		sys.FillRect(menu.HDC, &rc, backgroundBrush(sys))

	case WM_UAHDRAWMENUITEM:
		item := at[UAHDRAWMENUITEM](lparam)
		if item == nil {
			return
		}
		label, count, ok := menuItemString(sys, item.Um.HMenu, item.Umi.IPosition, true)
		if !ok {
			return
		}

		flags := uint32(DT_CENTER | DT_SINGLELINE | DT_VCENTER)
		textState, backgroundState := 0, 0
		state := item.Dis.ItemState
		if state&ODS_INACTIVE|state&ODS_DEFAULT != 0 {
			textState, backgroundState = MPI_NORMAL, MPI_NORMAL
		}
		if state&ODS_HOTLIGHT != 0 {
			textState, backgroundState = MPI_HOT, MPI_HOT
		}
		if state&ODS_SELECTED != 0 {
			textState, backgroundState = MPI_HOT, MPI_HOT
		}
		if state&ODS_GRAYED != 0 || state&ODS_DISABLED != 0 {
			textState, backgroundState = MPI_DISABLED, MPI_DISABLED
		}
		if state&ODS_NOACCEL != 0 {
			flags |= DT_HIDEPREFIX
		}

		brush := backgroundBrush
		if backgroundState == MPI_HOT {
			brush = selectedBackgroundBrush
		}
		sys.FillRect(item.Um.HDC, &item.Dis.RcItem, brush(sys))

		const textColor, disabledTextColor = 16777215, 7171437
		color := uint32(textColor)
		if textState == MPI_DISABLED {
			color = disabledTextColor
		}
		sys.SetBkMode(item.Um.HDC, 0)
		sys.SetTextColor(item.Um.HDC, color)
		sys.DrawTextW(item.Um.HDC, label, int32(count), &item.Dis.RcItem, flags)
	}
}

func shouldUseDarkMode(sys Sys, hwnd HWND) bool {
	return sys.ShouldAppsUseDarkMode() && !isHighContrast(sys) && sys.IsDarkModeAllowedForWindow(hwnd)
}

// isHighContrast passes the size of the structure to the function, but not in cbSize, as upstream.
func isHighContrast(sys Sys) bool {
	const highContrastOn = 1
	var hc HIGHCONTRASTA
	return sys.SystemParametersInfoA(uint32(unsafe.Sizeof(hc)), &hc) && hc.DwFlags&highContrastOn != 0
}
