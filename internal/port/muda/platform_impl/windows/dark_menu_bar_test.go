// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"fmt"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/muda"
)

func address[T any](v *T) uintptr { return uintptr(unsafe.Pointer(v)) }

func TestDarkMenuBar(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	item := newItem(b, "&item")
	menu := newMenuOf(b, item)
	defer closeEach(menu, item)
	must(t, InitForHwndWithTheme(menu, w.number, muda.MenuThemeDark))
	s.take()

	dc := s.GetDC(w.number)
	defer s.ReleaseDC(0, dc)
	um := &UAHMENU{HMenu: s.GetMenu(w.number), HDC: dc}
	s.send(w, WM_UAHDRAWMENU, 0, address(um))
	s.expect("FillRect(8 30 632 51, brush1)")

	for _, c := range []struct {
		state      uint32
		background string
		color      string
		format     string
	}{
		{0, "brush1", "ffffff", "0x25"},
		{ODS_INACTIVE, "brush1", "ffffff", "0x25"},
		{ODS_HOTLIGHT, "brush2", "ffffff", "0x25"},
		{ODS_SELECTED | ODS_NOACCEL, "brush2", "ffffff", "0x100025"},
		{ODS_GRAYED, "brush1", "6d6d6d", "0x25"},
		{ODS_DISABLED | ODS_HOTLIGHT, "brush1", "6d6d6d", "0x25"},
	} {
		draw := &UAHDRAWMENUITEM{Um: *um, Dis: DRAWITEMSTRUCT{ItemState: c.state, RcItem: RECT{1, 2, 3, 4}}}
		s.send(w, WM_UAHDRAWMENUITEM, 0, address(draw))
		s.expect("FillRect(1 2 3 4, "+c.background+")", "SetBkMode(0)", "SetTextColor("+c.color+")", `DrawText("&item", 5, `+c.format+")")
	}
	draw := &UAHDRAWMENUITEM{Um: *um, Umi: UAHMENUITEM{IPosition: 9}}
	s.send(w, WM_UAHDRAWMENUITEM, 0, address(draw)) // no such item
	s.send(w, WM_UAHDRAWMENU, 0, 0)
	s.send(w, WM_UAHDRAWMENUITEM, 0, 0)
	s.expect()
	equalList(t, "messages that reached the window", w.take())

	// The line below the bar is drawn after Windows has drawn the rest.
	w.messages = func(uint32, uintptr, uintptr) uintptr { s.write("default"); return 5 }
	for _, msg := range []uint32{WM_NCPAINT, WM_NCACTIVATE} {
		equal(t, "result", s.send(w, msg, 1, 0), 5)
		s.expect("default", "FillRect(8 50 632 51, brush1)")
	}

	must(t, SetThemeForHwnd(menu, w.number, muda.MenuThemeLight))
	s.expect("SendMessage(window1, 0xc9, 0, 1)", "PostMessage(window1, 0x86, 0, 0)", "PostMessage(window1, 0x86, 1, 0)")
	front := s.newWindow()
	s.windows[0], s.windows[1] = front, w
	must(t, SetThemeForHwnd(menu, w.number, muda.MenuThemeAuto))
	s.expect("SendMessage(window1, 0xc9, 0, 2)", "PostMessage(window1, 0x86, 1, 0)", "PostMessage(window1, 0x86, 0, 0)")
	s.pump()
	s.expect("default", "default", "default", "default")
	for _, c := range []struct {
		dark, contrast bool
		want           []string
	}{
		{false, false, []string{"default"}},
		{true, false, []string{"default", "FillRect(8 50 632 51, brush1)"}},
		{true, true, []string{"default"}},
	} {
		s.dark, s.highContrast = c.dark, c.contrast
		s.send(w, WM_NCPAINT, 1, 0)
		s.expect(c.want...)
	}

	// The two messages of a window without a menu bar are none of the submenu's business.
	sub := newSub(b, "sub")
	defer sub.Close()
	s.take()
	s.dark, s.highContrast = true, false
	AttachMenuSubclassForHwnd(sub, front.number)
	s.send(front, WM_UAHDRAWMENU, 0, address(um))
	s.send(front, menuUpdateTheme, 0, 0)
	equalList(t, "messages that reached the window", front.take(), "0x91 0", "0xc9 0")
}

// Which menu bars are dark, for every theme and what the system says.
func TestWhoIsDark(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	w := s.newWindow()
	menu := newMenuOf(b)
	defer closeEach(menu)
	must(t, InitForHwnd(menu, w.number))
	m, _ := native(menu)
	for _, c := range []struct {
		theme              muda.MenuTheme
		dark, highContrast bool
		want               bool
	}{
		{muda.MenuThemeLight, true, false, false},
		{muda.MenuThemeLight, false, false, false},
		{muda.MenuThemeDark, false, false, true},
		{muda.MenuThemeDark, true, true, true},
		{muda.MenuThemeAuto, true, false, true},
		{muda.MenuThemeAuto, true, true, false},
		{muda.MenuThemeAuto, false, false, false},
	} {
		s.dark, s.highContrast = c.dark, c.highContrast
		must(t, SetThemeForHwnd(menu, w.number, c.theme))
		equal(t, fmt.Sprintf("%+v", c), m.shouldUseDark(w.number), c.want)
	}
	s.dark, s.notAllowed = true, true
	equal(t, "a window that may not be dark", m.shouldUseDark(w.number), false)
}

// The window can be destroyed while Windows draws its frame.
func TestDestroyedWhileDrawing(t *testing.T) {
	s := newFakeSys(t)
	s.dark = true
	w := s.newWindow()
	menu := newMenuOf(s.backend())
	defer closeEach(menu)
	must(t, InitForHwnd(menu, w.number))
	s.take()
	w.messages = func(msg uint32, _, _ uintptr) uintptr {
		if msg == WM_NCPAINT {
			s.destroyWindow(w.number)
		}
		return 0
	}
	s.send(w, WM_NCPAINT, 0, 0)
	s.expect()
}
