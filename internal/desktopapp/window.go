//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
)

type nativeWindow = desktopadapter.NativeWindow

// Window is a window with its webview. A method of a closed window returns ErrWindowClosed, or the zero value if it has
// no error to return.
type Window struct {
	*nativeWindow // has the methods that are not here
	app           *App
}

var _ core.Window = (*Window)(nil)

// window is the same Window for the same native one.
func (a *App) window(w *desktopadapter.NativeWindow) *Window {
	return w.Facade(func() any { return &Window{nativeWindow: w, app: a} }).(*Window)
}

// withLabel checks the receiver and uses its label in the same turn of the owner thread.
// A new window cannot take the label between the two.
func (w *Window) withLabel(f func(string) error) error {
	label := w.ID()
	if current, _ := w.app.platform.WindowByLabel(label); current != w.nativeWindow {
		return ErrWindowClosed
	}
	err := ErrWindowClosed
	if e := w.app.Call(func() {
		if current, _ := w.app.platform.WindowByLabel(label); current == w.nativeWindow {
			err = f(label)
		}
	}); e != nil {
		return e
	}
	return err
}

// value drops the error of a closed window.
func value[T any](v T, err error) T {
	if err != nil {
		var zero T
		return zero
	}
	return v
}

func pair(x, y int, err error) (int, int) {
	if err != nil {
		return 0, 0
	}
	return x, y
}

// IsVisible reports whether the window is shown.
func (w *Window) IsVisible() bool { return value(w.nativeWindow.IsVisible()) }

// IsFocused reports whether the window has the focus.
func (w *Window) IsFocused() bool { return value(w.nativeWindow.IsFocused()) }

// IsMinimized reports whether the window is minimized.
func (w *Window) IsMinimized() bool { return value(w.nativeWindow.IsMinimized()) }

// IsMaximized reports whether the window is maximized.
func (w *Window) IsMaximized() bool { return value(w.nativeWindow.IsMaximized()) }

// IsFullscreen reports whether the window is fullscreen.
func (w *Window) IsFullscreen() bool { return value(w.nativeWindow.IsFullscreen()) }

// InnerSize returns the size of the content in physical pixels.
func (w *Window) InnerSize() (int, int) { return pair(w.nativeWindow.InnerSize()) }

// OuterSize returns the size with the frame in physical pixels.
func (w *Window) OuterSize() (int, int) { return pair(w.nativeWindow.OuterSize()) }

// InnerPosition returns the top left corner of the content in physical pixels.
func (w *Window) InnerPosition() (int, int) { return pair(w.nativeWindow.InnerPosition()) }

// OuterPosition returns the top left corner of the frame in physical pixels.
func (w *Window) OuterPosition() (int, int) { return pair(w.nativeWindow.OuterPosition()) }

// ScaleFactor returns the physical pixels of a logical one, and 1 for a closed window.
func (w *Window) ScaleFactor() float64 {
	if scale := value(w.nativeWindow.ScaleFactor()); scale > 0 {
		return scale
	}
	return 1
}
