package desktopadapter

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
	"testing"
)

type nativeCOMReference uintptr

func (p nativeCOMReference) BorrowedPointer() uintptr { return uintptr(p) }

func TestWebview2Borrow(t *testing.T) {
	view := tauri.PlatformWebview{Inner: tauriruntimewry.WebviewWindows{Controller: nativeCOMReference(17), Environment: nativeCOMReference(23)}}
	if got := platformWebview(view); got != (PlatformWebview{Controller: 17, Environment: 23}) {
		t.Fatal(got)
	}
	if got := platformWebview(tauri.PlatformWebview{Inner: tauriruntimewry.WebviewWindows{}}); got != (PlatformWebview{}) {
		t.Fatal(got)
	}
}
