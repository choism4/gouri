// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"runtime"
	"slices"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
	syswin "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Observe Muda's private menuUpdateTheme messages and forward every call to Win32.
type themeMessages struct {
	windows.Sys
	window windows.HWND
	seen   []muda.MenuTheme
}

func (s *themeMessages) SendMessageW(hwnd windows.HWND, msg uint32, wparam, lparam uintptr) uintptr {
	const menuUpdateTheme = 201
	if hwnd == s.window && msg == menuUpdateTheme {
		s.seen = append(s.seen, muda.MenuTheme(lparam))
	}
	return s.Sys.SendMessageW(hwnd, msg, wparam, lparam)
}

func TestNativeAppMenuTheme(t *testing.T) {
	guitest.Require(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class := syswin.UTF16Ptr("STATIC")
	hwnd, _, err := syswin.ProcCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 100, 100, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer syswin.ProcDestroyWindow.Call(hwnd)

	app, w, dispatch, _, _ := newTestWindowEnv(t, "main")
	dispatch.handle = fakeWin32Handle{hwnd: hwnd}
	messages := &themeMessages{Sys: windows.System, window: windows.HWND(hwnd)}
	system := windowsMenus{windows.NewBackend(messages, func(f func()) { f() })}
	native, err := muda.NewMenuWithID(system, muda.NewMenuId("test-theme"))
	if err != nil {
		t.Fatal(err)
	}
	menu := &Menu{}
	initMenuHandle(&menu.menuHandle, app, system, native)
	defer menu.Close()
	if _, err := w.SetMenu(menu); err != nil {
		t.Fatal(err)
	}
	defer func() {
		old, err := w.RemoveMenu()
		if err != nil {
			t.Error(err)
		}
		closeMenu(old)
	}()
	for _, theme := range []tauriutils.Theme{tauriutils.ThemeLight, tauriutils.ThemeDark} {
		app.SetTheme(&theme)
	}
	app.SetTheme(nil)
	want := []muda.MenuTheme{muda.MenuThemeLight, muda.MenuThemeDark, muda.MenuThemeAuto}
	if !slices.Equal(messages.seen, want) {
		t.Fatalf("native menu themes %v, want %v", messages.seen, want)
	}
}
