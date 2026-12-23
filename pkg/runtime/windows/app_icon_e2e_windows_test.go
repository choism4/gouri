//go:build windows

package windows

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

var e2eGetClassLongPtrW = e2eUser32.NewProc("GetClassLongPtrW")

const (
	e2eGCLPHIcon   = ^uintptr(13) // GCLP_HICON (-14)
	e2eGCLPHIconSm = ^uintptr(33) // GCLP_HICONSM (-34)
)

// Regression: the window class had no icon, so the title bar and taskbar showed
// the generic placeholder instead of the app icon (resource 32512, as tao loads it).
// The test binary embeds no icon resource, so the stock application icon must be
// used as the fallback.
func TestE2EWindowClassHasAppIcon(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "icon", "<!doctype html><title>icon</title>", core.WindowOptions{Width: 320, Height: 200})
	var large, small uintptr
	h.onMain(func() {
		large, _, _ = e2eGetClassLongPtrW.Call(w.HWND(), e2eGCLPHIcon)
		small, _, _ = e2eGetClassLongPtrW.Call(w.HWND(), e2eGCLPHIconSm)
	})
	if large == 0 || small == 0 {
		t.Fatalf("window class icons = (large %#x, small %#x), want both set", large, small)
	}
	if l, s := syswin32.LoadAppIcons(syswin32.GetModuleHandle()); l != large || s != small {
		t.Fatalf("class icons (%#x, %#x) differ from loadAppIcons (%#x, %#x)", large, small, l, s)
	}
}
