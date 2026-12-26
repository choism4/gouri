// SPDX-License-Identifier: MIT

package rfd

import (
	"encoding/binary"
	"reflect"
	"slices"
	"testing"
	"unicode/utf16"
)

var allButtons = []struct {
	buttons MessageButtons
	answers []string // of the buttons in order
}{
	{MessageButtons{}, []string{"Ok"}},
	{MessageButtons{Kind: OkCancel}, []string{"Ok", "Cancel"}},
	{MessageButtons{Kind: YesNo}, []string{"Yes", "No"}},
	{MessageButtons{Kind: YesNoCancel}, []string{"Yes", "No", "Cancel"}},
	{ButtonOkCustom("a"), []string{"Custom(a)"}},
	{ButtonOkCancelCustom("a", "b"), []string{"Custom(a)", "Custom(b)"}},
	{ButtonYesNoCancelCustom("a", "b", "c"), []string{"Custom(a)", "Custom(b)", "Custom(c)"}},
}

func TestAnswersOfAnAlert(t *testing.T) {
	titles := [][]string{{"OK"}, {"OK", "Cancel"}, {"Yes", "No"}, {"Yes", "No", "Cancel"}, {"a"}, {"a", "b"}, {"a", "b", "c"}}
	for i, tc := range allButtons {
		if got := alertButtons(tc.buttons); !slices.Equal(got, titles[i]) {
			t.Errorf("%v: titles %v, want %v", tc.buttons, got, titles[i])
		}
		for n, want := range append(slices.Clone(tc.answers), "Cancel") {
			if got := alertResult(tc.buttons, n).String(); got != want {
				t.Errorf("%v: button %d answers %s, want %s", tc.buttons, n, got, want)
			}
		}
		// Escape and a window that closes answer with NSModalResponseCancel and NSModalResponseAbort.
		if got := alertResult(tc.buttons, -1000).Kind; got != ResultCancel {
			t.Errorf("%v: no button answers %v", tc.buttons, got)
		}
	}
	if got := userAlertButtons(MessageButtons{Kind: OkCancel}); got[0] != nil || got[1] == nil || *got[1] != "Cancel" || got[2] != nil {
		t.Errorf("titles of the alert of the system: %v", got)
	}
	if got := userAlertButtons(MessageButtons{Kind: OkCustom}); got[0] == nil || *got[0] != "" {
		t.Errorf("an empty title: %v", got)
	}
}

func TestAnswersOfGtk(t *testing.T) {
	want := map[ButtonsKind][]string{OkCustom: {"Ok"}, OkCancelCustom: {"Ok", "Cancel"}, YesNoCancelCustom: {"Yes", "No", "Cancel"}, YesNoCancel: {"Yes", "No", "Cancel"}}
	for _, tc := range allButtons {
		system, custom := gtkButtons(tc.buttons)
		if (system == gtkButtonsNone) != (len(custom) > 0) {
			t.Errorf("%v: buttons %d and %v", tc.buttons, system, custom)
		}
		for i, b := range custom {
			if got := gtkResult(b.response).String(); got != want[tc.buttons.Kind][i] {
				t.Errorf("%v: %q answers %s", tc.buttons, b.label, got)
			}
		}
	}
	if got := gtkResult(gtkResponseDeleteEvent).Kind; got != ResultCancel {
		t.Errorf("a closed dialog answers %v", got)
	}
}

type fakeDialogs struct {
	noTaskDialog    bool
	button, hresult int32
	style           uint32
	boxes, tasks    int
}

func (f *fakeDialogs) TaskDialogIndirect(*winMessageDialog) (int32, int32, bool) {
	if f.noTaskDialog {
		return 0, 0, false
	}
	f.tasks++
	return f.button, f.hresult, true
}

func (f *fakeDialogs) MessageBoxW(_ uintptr, _, _ []uint16, style uint32) int32 {
	f.boxes++
	f.style = style
	return f.button
}

func TestAnswersOfATaskDialog(t *testing.T) {
	ids := [][]int32{{idOk}, {idOk, idCancel}, {idYes, idNo}, {idYes, idNo, idCancel},
		{idCustomOk}, {idCustomOk, idCustomCancel}, {idCustomYes, idCustomNo, idCustomCancel}}
	common := []uint32{1, 9, 6, 14, 0, 0, 0}
	for i, tc := range allButtons {
		d := newWinMessageDialog(AsyncMessageDialog{buttons: tc.buttons})
		if d.systemButtons != common[i] {
			t.Errorf("%v: dwCommonButtons %d, want %d", tc.buttons, d.systemButtons, common[i])
		}
		for n, id := range ids[i] {
			if got := d.run(&fakeDialogs{button: id}).String(); got != tc.answers[n] {
				t.Errorf("%v: %d answers %s, want %s", tc.buttons, id, got, tc.answers[n])
			}
		}
		// Escape is IDCANCEL whatever the buttons are, as TDF_ALLOW_DIALOG_CANCELLATION is set.
		if got := d.run(&fakeDialogs{button: idCancel}).Kind; got != ResultCancel {
			t.Errorf("%v: Escape answers %v", tc.buttons, got)
		}
		if got := d.run(&fakeDialogs{button: idOk, hresult: -2147024809}).Kind; got != ResultCancel {
			t.Errorf("%v: a failure answers %v", tc.buttons, got)
		}
	}
}

func TestMessageBoxWithoutCommonControls(t *testing.T) {
	styles := []uint32{0x40, 0x41, 0x44, 0x43, 0x40, 0x41, 0x43}
	for i, tc := range allButtons {
		fake := &fakeDialogs{noTaskDialog: true, button: idNo}
		if got := newWinMessageDialog(AsyncMessageDialog{buttons: tc.buttons}).run(fake).Kind; got != ResultNo {
			t.Errorf("%v: IDNO answers %v", tc.buttons, got)
		}
		if fake.boxes != 1 || fake.style != styles[i] {
			t.Errorf("%v: %d boxes with style %#x, want %#x", tc.buttons, fake.boxes, fake.style, styles[i])
		}
	}
	for level, style := range map[MessageLevel]uint32{Warning: 0x30, Error: 0x10} {
		if got := newWinMessageDialog(AsyncMessageDialog{level: level}).style; got != style {
			t.Errorf("level %d: style %#x, want %#x", level, got, style)
		}
	}
}

func TestTaskDialogConfig(t *testing.T) {
	d := newWinMessageDialog(NewAsyncMessageDialog().SetTitle("title").SetDescription("text").SetLevel(Error).
		SetButtons(ButtonOkCancelCustom("a", "b")).SetParent(RawWindowHandle{HWND: 0x1122}))
	at := func(s []uint16) uintptr { // the address of a string is its first letter here
		if s[len(s)-1] != 0 {
			t.Errorf("%q does not end", utf16.Decode(s))
		}
		return uintptr(s[0])<<8 | uintptr(len(s))
	}
	le := binary.LittleEndian
	c := d.taskDialogConfig(8, at, 0x77)
	if len(c) != 160 || le.Uint32(c) != 160 {
		t.Fatalf("size %d, cbSize %d, want 160", len(c), le.Uint32(c))
	}
	got := []uint64{le.Uint64(c[4:]), uint64(le.Uint32(c[20:])), uint64(le.Uint32(c[24:])), le.Uint64(c[28:]),
		le.Uint64(c[36:]), le.Uint64(c[44:]), le.Uint64(c[52:]), uint64(le.Uint32(c[60:])), le.Uint64(c[64:])}
	if want := []uint64{0x1122, 0x01000008, 0, 't'<<8 | 6, 0xfffe, 0, 't'<<8 | 5, 2, 0x77}; !reflect.DeepEqual(got, want) {
		t.Errorf("fields %#x, want %#x", got, want)
	}
	if n := len(d.taskDialogConfig(4, at, 0)); n != 96 {
		t.Errorf("size with 32 bits %d, want 96", n)
	}
	b := d.taskDialogButtons(8, at)
	if len(b) != 24 || le.Uint32(b) != idCustomOk || le.Uint64(b[4:]) != 'a'<<8|2 || le.Uint32(b[12:]) != idCustomCancel || le.Uint64(b[16:]) != 'b'<<8|2 {
		t.Errorf("buttons % x", b)
	}
}

func TestWinFilters(t *testing.T) {
	got := winFilters([]Filter{{"Images", []string{"png", "jpg"}}, {"None", nil}})
	if want := [][2]string{{"Images", "*.png;*.jpg"}, {"None", ""}}; !slices.Equal(got, want) {
		t.Errorf("filters %q, want %q", got, want)
	}
	if got := winFilters(nil); !slices.Equal(got, [][2]string{{"All Files", "*.*"}}) {
		t.Errorf("no filters are %q", got)
	}
}

func TestFileDialogOptions(t *testing.T) {
	first := NewAsyncFileDialog(false).AddFilter("a", []string{"a"})
	second, third := first.AddFilter("b", nil), first.AddFilter("c", nil)
	if second.filters[1].Name != "b" || third.filters[1].Name != "c" {
		t.Errorf("dialogs share their filters: %v and %v", second.filters, third.filters)
	}
	if d := first.SetDirectory("x").SetDirectory(""); d.startingDirectory != nil {
		t.Errorf("an empty directory is kept: %q", *d.startingDirectory)
	}
}
