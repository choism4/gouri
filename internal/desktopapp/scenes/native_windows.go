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

// resizeByHand chooses Size in the system menu, which starts the loop that the mouse starts, and presses Escape.
func resizeByHand(_ *desktopapp.App, w *desktopapp.Window) error {
	post := win32.User32DLL.NewProc("PostMessageW")
	for _, m := range [][3]uintptr{{0x0112 /* WM_SYSCOMMAND */, 0xF000 /* SC_SIZE */, 0}, {0x0100 /* WM_KEYDOWN */, 0x1B /* VK_ESCAPE */, 1}} {
		if ok, _, err := post.Call(w.HWND(), m[0], m[1], m[2]); ok == 0 {
			return err
		}
	}
	return nil
}

const smokeBinary, smokeWant = "", ""

func withBinaries(*ipc.BinaryRegistry) []desktopapp.Option { return nil }
