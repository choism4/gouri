//go:build darwin

package darwin

import (
	"fmt"
	"math"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

// contentMaxSizeAxis converts one physical max size axis to AppKit points;
// 0 means no limit, which tao expresses as f32::MAX.
func contentMaxSizeAxis(physical int, scale float64) float64 {
	if physical <= 0 {
		return math.MaxFloat32
	}
	if scale <= 0 {
		scale = 1
	}
	return float64(physical) / scale
}

// SetMaxSize sets the maximum inner size in physical pixels (0 clears an
// axis) and shrinks the window if it is larger, keeping its top-left corner,
// like tao's set_max_inner_size.
func (w *Window) SetMaxSize(width, height int) error {
	if width < 0 || height < 0 {
		return fmt.Errorf("darwin: max size must be non-negative (%d, %d)", width, height)
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		scale := windowScaleOnMain(nsWin)
		frame := objc.SendRect(nsWin, objc.Sel("frame"))
		content := objc.SendRectWithRect(nsWin, objc.Sel("contentRectForFrameRect:"), frame)
		maxW := contentMaxSizeAxis(width, scale) + frame.Size.Width - content.Size.Width
		maxH := contentMaxSizeAxis(height, scale) + frame.Size.Height - content.Size.Height
		nsWin.Send(objc.Sel("setMaxSize:"), objc.NSMakeSize(maxW, maxH))
		next, resize := frame, false
		if next.Size.Width > maxW {
			next.Size.Width, resize = maxW, true
		}
		if next.Size.Height > maxH {
			// Cocoa's origin is bottom-left; keep the top edge in place.
			next.Origin.Y += next.Size.Height - maxH
			next.Size.Height, resize = maxH, true
		}
		if resize {
			nsWin.Send(objc.Sel("setFrame:display:"), next, false)
		}
	})
}

// SetWindowMaxSize implements plugin.WindowMaxSizeController.
func (a *App) SetWindowMaxSize(label string, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetMaxSize(width, height)
}
