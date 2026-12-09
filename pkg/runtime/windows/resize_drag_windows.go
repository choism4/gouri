//go:build windows

package windows

import (
	"fmt"
	"unsafe"
)

// StartResizeDragging starts the system's modal resize loop from a border,
// as tao does: release the capture and post WM_NCLBUTTONDOWN with the
// border's hit-test code at the cursor. It is posted, like StartDragging,
// so the loop does not run inside the WebView2 message callback.
func (a *App) StartResizeDragging(label, direction string) error {
	ht, ok := ResizeHitTest(direction)
	if !ok {
		return fmt.Errorf("windows: unknown resize direction %q", direction)
	}
	_, hwnd, err := a.liveCursorWindow(label)
	if err != nil {
		return err
	}
	a.dispatchMainSync(func() {
		var pt POINT
		if ok, _, callErr := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
			err = fmt.Errorf("windows: GetCursorPos: %v", callErr)
			return
		}
		_, _, _ = procReleaseCapture.Call()
		if ok, _, callErr := procPostMessageW.Call(hwnd, WM_NCLBUTTONDOWN, ht, MakePointsLParam(pt.X, pt.Y)); ok == 0 {
			err = fmt.Errorf("windows: PostMessage(WM_NCLBUTTONDOWN): %v", callErr)
		}
	})
	return err
}
