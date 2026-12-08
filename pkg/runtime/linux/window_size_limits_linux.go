//go:build linux

package linux

import (
	"errors"
	"fmt"
	"math"
	"sync"
)

const gdkHintMaxSize = 1 << 2

// gdkGeometry is GdkGeometry.
type gdkGeometry struct {
	minWidth, minHeight   int32
	maxWidth, maxHeight   int32
	baseWidth, baseHeight int32
	widthInc, heightInc   int32
	minAspect, maxAspect  float64
	winGravity            int32
	_                     int32
}

var (
	geometryHintsOnce         sync.Once
	gtkWindowSetGeometryHints func(window, geometryWidget uintptr, geometry *gdkGeometry, mask int32)
)

// maxSizeHints returns the GDK max size hint for a logical max size, where a
// non-positive axis means no limit (tao uses i32::MAX).
func maxSizeHints(logicalW, logicalH int32) gdkGeometry {
	g := gdkGeometry{maxWidth: math.MaxInt32, maxHeight: math.MaxInt32}
	if logicalW > 0 {
		g.maxWidth = logicalW
	}
	if logicalH > 0 {
		g.maxHeight = logicalH
	}
	return g
}

// SetMaxSize sets the maximum inner size in physical pixels (0 clears an
// axis) through GDK geometry hints, as tao does, and shrinks the window if it
// is larger.
func (w *Window) SetMaxSize(width, height int) error {
	if width < 0 || height < 0 {
		return fmt.Errorf("linux: max size must be non-negative (%d, %d)", width, height)
	}
	geometryHintsOnce.Do(func() {
		if r := w.libs.resolved; r != nil {
			bindOptional(&gtkWindowSetGeometryHints, r.GTK, "gtk_window_set_geometry_hints")
		}
	})
	if gtkWindowSetGeometryHints == nil {
		return errors.New("linux: gtk_window_set_geometry_hints is unavailable")
	}
	err := ErrWindowClosed
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		err = nil
		if width == 0 && height == 0 {
			gtkWindowSetGeometryHints(gtkWin, 0, nil, 0)
			return
		}
		scale := w.scaleOnMain(gtkWin)
		var lw, lh int32
		if width > 0 {
			lw = physicalToLogical(width, scale)
		}
		if height > 0 {
			lh = physicalToLogical(height, scale)
		}
		g := maxSizeHints(lw, lh)
		gtkWindowSetGeometryHints(gtkWin, 0, &g, gdkHintMaxSize)
		if w.libs.gtkWindowGetSize != nil && w.libs.gtkWindowResize != nil {
			var cw, ch int32
			w.libs.gtkWindowGetSize(gtkWin, &cw, &ch)
			if cw > g.maxWidth || ch > g.maxHeight {
				w.libs.gtkWindowResize(gtkWin, min(cw, g.maxWidth), min(ch, g.maxHeight))
			}
		}
	})
	return err
}

// SetWindowMaxSize implements plugin.WindowMaxSizeController.
func (a *App) SetWindowMaxSize(label string, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetMaxSize(width, height)
}
