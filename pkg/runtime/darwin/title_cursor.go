//go:build darwin && !ios

package darwin

import (
	"errors"
	"fmt"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

// Title returns the native NSWindow title (tao Window::title).
func (w *Window) Title() (string, error) {
	var title string
	err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		title = objc.GoString(nsWin.Send(objc.Sel("title")))
	})
	return title, err
}

// WindowTitle returns the native title of the window matching label.
func (a *App) WindowTitle(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	return w.Title()
}

// errNoPrimaryScreen is returned when AppKit reports no screens.
var errNoPrimaryScreen = errors.New("no primary screen")

// CursorPosition returns the pointer position in physical pixels with a top-left
// origin on the primary display, like tao's macOS cursor_position:
// +[NSEvent mouseLocation] flipped against the primary screen height and scaled
// by the primary screen's backing scale factor.
func (a *App) CursorPosition() (float64, float64, error) {
	var x, y float64
	err := errNoPrimaryScreen
	objc.DispatchMainSync(func() {
		h, scale, ok := primaryScreenHeightAndScaleOnMain()
		if !ok {
			return
		}
		pt := objc.SendPoint(pureobjc.ID(objc.Class("NSEvent")), objc.Sel("mouseLocation"))
		x, y = cursorToPhysical(pt.X, pt.Y, h, scale)
		err = nil
	})
	return x, y, err
}

// cursorToPhysical converts an AppKit global point (bottom-left origin, logical
// points) to physical pixels with a top-left origin on the primary screen.
func cursorToPhysical(px, py, primaryHeight, scale float64) (float64, float64) {
	if scale <= 0 {
		scale = 1
	}
	return px * scale, (primaryHeight - py) * scale
}

// primaryScreenHeightAndScaleOnMain returns the height (points) and backing scale
// factor of the primary screen (the one with the menu bar, CGMainDisplayID).
func primaryScreenHeightAndScaleOnMain() (height, scale float64, ok bool) {
	screens := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
	if screens == 0 || objc.SendUintptr(screens, objc.Sel("count")) == 0 {
		return 0, 0, false
	}
	primary := screens.Send(objc.Sel("objectAtIndex:"), uintptr(0))
	if primary == 0 {
		return 0, 0, false
	}
	scale = objc.SendFloat64(primary, objc.Sel("backingScaleFactor"))
	if scale <= 0 {
		scale = 1
	}
	return objc.SendRect(primary, objc.Sel("frame")).Size.Height, scale, true
}
