package scenes

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/pkg/ipc"
)

// clickFirst clicks the first item of the first menu.
func clickFirst(w *desktopapp.Window) error {
	call := func(name string, args ...uintptr) uintptr {
		r, _, _ := win32.User32DLL.NewProc(name).Call(args...)
		return r
	}
	sub := call("GetSubMenu", call("GetMenu", w.HWND()), 0)
	if sub == 0 {
		return errors.New("the window has no menu")
	}
	call("PostMessageW", w.HWND(), 0x0111 /* WM_COMMAND */, call("GetMenuItemID", sub, 0)&0xffff, 0)
	return nil
}

const smokeBinary, smokeWant = "", ""

func withBinaries(*ipc.BinaryRegistry) []desktopapp.Option { return nil }
