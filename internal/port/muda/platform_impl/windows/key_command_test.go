// SPDX-License-Identifier: Apache-2.0 OR MIT

package windows

import (
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
)

func TestKeyCommand(t *testing.T) {
	s := newFakeSys(t)
	b := s.backend()
	key := func(text string) *muda.Accelerator {
		a, err := muda.ParseAcceleratorFor(text, muda.TargetOSWindows)
		must(t, err)
		return &a
	}
	keyed := func(id, accelerator string) *muda.MenuItem {
		return muda.NewMenuItemWithID(b, muda.NewMenuId(id), id, true, key(accelerator))
	}
	var edit []muda.IsMenuItem
	for _, create := range []func(muda.PlatformBackend, muda.TargetOS, int, *string) *muda.PredefinedMenuItem{
		muda.NewCopy, muda.NewCut, muda.NewPaste, muda.NewSelectAll, muda.NewUndo, muda.NewRedo, muda.NewCloseWindow,
	} {
		item := create(b, muda.TargetOSWindows, 3, nil)
		defer item.Close()
		edit = append(edit, item)
	}
	save, again, off, copies := keyed("save", "Ctrl+Shift+S"), keyed("again", "Ctrl+Shift+S"), keyed("off", "Alt+O"), keyed("copies", "Ctrl+C")
	inner := newSub(b, "inner", save, off)
	menu := newMenuOf(b, append(edit, inner, again)...)
	other := newMenuOf(b, copies)
	defer closeEach(menu, other, inner, save, again, off, copies)
	must(t, off.SetEnabled(false))

	want := func(menu *muda.Menu, vk uint16, ctrl, shift, alt bool, id string) {
		t.Helper()
		command, ok := KeyCommand(menu, vk, ctrl, shift, alt)
		if ok != (id != "") {
			t.Errorf("%c: %d %v, want %q", vk, command, ok, id)
		}
		if ok {
			w := s.newWindow()
			if !RunCommand(menu, w.number, command) {
				t.Error(id, "did not run")
			}
			if id != "a predefined item" {
				equalList(t, "events", events(), id)
			}
		}
	}
	want(menu, 'S', true, true, false, "save") // the older one, and one event
	want(menu, 'S', true, false, false, "")
	want(menu, 'S', true, true, true, "")
	want(menu, 'O', false, false, true, "") // disabled
	for _, vk := range []uint16{'C', 'X', 'V', 'A', 'Z', 'Y'} {
		if len(s.keys(menu)) == 0 {
			t.Error("no keys")
		}
		want(menu, vk, true, false, false, "") // choosing it presses the key again
	}
	want(menu, VK_F4, false, false, true, "a predefined item")
	want(other, 'C', true, false, false, "copies")
	must(t, off.SetEnabled(true))
	want(menu, 'O', false, false, true, "off")

	if RunCommand(menu, s.newWindow().number, 1) {
		t.Error("an unknown command")
	}
	closed := newMenuOf(b)
	closed.Close()
	if _, ok := KeyCommand(closed, 'S', true, true, false); ok || RunCommand(closed, s.newWindow().number, 1000) {
		t.Error("a closed menu")
	}
}
