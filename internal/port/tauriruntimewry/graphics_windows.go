// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/softbuffer"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
)

func (systemWindows) SetOverlayIcon(w *tao.Window, i *tao.Icon) {
	logWindow("set_overlay_icon", windows.NativeTaskbar().SetOverlayIcon(winWindow(w), i))
}
func (w windowsWindow) SetProgressBar(p tao.ProgressBarState) {
	logWindow("set_progress_bar", windows.NativeTaskbar().SetProgressBar(w.Window, p))
}

type windowsSurface struct {
	surface        *softbuffer.Surface
	drawing, again bool
	color          *RGBA
}

func (systemWindows) NewSurface(w *tao.Window) (Surface, error) {
	var s *softbuffer.Surface
	err := winWindow(w).WithLiveWindow(func(h uintptr, live func() bool) error {
		var err error
		s, err = softbuffer.New(h)
		if err == nil && !live() {
			s.Close()
			return windows.ErrWindowClosed
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &windowsSurface{surface: s}, nil
}
func (s *windowsSurface) Close() { s.surface.Close() }
func (s *windowsSurface) Draw(w *tao.Window, color *RGBA) {
	// A nested redraw must re-read the new size after the active DIB loan ends.
	s.color = color
	if s.drawing {
		s.again = true
		return
	}
	s.drawing = true
	defer func() { s.drawing = false }()
	native := winWindow(w)
	for {
		s.again = false
		err := native.WithLiveWindow(func(_ uintptr, live func() bool) error {
			return s.surface.Paint(live, func(f *softbuffer.Frame) error {
				return WindowDrawSurfaceWindows(nativeWindow{native}, f, s.color)
			})
		})
		if err != nil {
			logWindow("draw_surface", err)
			return
		}
		if !s.again {
			return
		}
	}
}
