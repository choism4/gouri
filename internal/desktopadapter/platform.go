package desktopadapter

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

// An application finds out by a type assertion what its system has. So each system has a type of its
// own, with the methods that the current backend of that system has and no other. All three compile
// everywhere, for the tests.
type (
	DarwinApp  struct{ *App }
	WindowsApp struct{ *App }
	LinuxApp   struct{ *App }
)

func (a DarwinApp) WindowNSView(label string) uintptr {
	return a.handleOf(label, (*NativeWindow).NativeHandle)
}
func (a DarwinApp) WindowNSWindow(label string) uintptr  { return a.WindowToplevelHandle(label) }
func (a DarwinApp) WindowWKWebView(label string) uintptr { return a.WindowWebViewHandle(label) }

func (a DarwinApp) AttachNativeChildView(label string, child uintptr, order core.NativeZOrder) error {
	return a.on(label, func(w *NativeWindow) error { return w.attachChild(child, order) })
}
func (a DarwinApp) DetachNativeChildView(label string, child uintptr) error {
	return a.on(label, func(w *NativeWindow) error { return w.detachChild(child) })
}

// SetWebviewZoom is plugin.WebviewZoomController, which only macOS has today.
func (a DarwinApp) SetWebviewZoom(label string, factor float64) error {
	return a.on(label, func(w *NativeWindow) error {
		if factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
			return fmt.Errorf("darwin: zoom factor must be positive and finite (got %v)", factor)
		}
		return w.do(func(*tauri.Window) error {
			view := w.view()
			if view == nil {
				return ErrWindowClosed
			}
			return view.SetZoom(factor)
		})
	})
}

func (a DarwinApp) SetWindowBackgroundColor(label string, red, green, blue, alpha float64) error {
	return a.setBackground(label, red, green, blue, alpha)
}

// SetTitleBarStyle takes "visible", "transparent" or "overlay", and nothing for "visible".
func (a DarwinApp) SetTitleBarStyle(w *NativeWindow, style string) error {
	var v tauriutils.TitleBarStyle
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "", "visible":
		v = tauriutils.TitleBarStyleVisible
	case "transparent":
		v = tauriutils.TitleBarStyleTransparent
	case "overlay":
		v = tauriutils.TitleBarStyleOverlay
	default:
		return fmt.Errorf(`darwin: invalid titleBarStyle %q (want "visible", "transparent", or "overlay")`, style)
	}
	return w.do(func(window *tauri.Window) error { return window.SetTitleBarStyle(v) })
}

// SetTrafficLightPosition is in logical pixels.
func (a DarwinApp) SetTrafficLightPosition(w *NativeWindow, x, y float64) error {
	return w.do(func(window *tauri.Window) error {
		return window.Dispatcher().SetTrafficLightPosition(dpi.LogicalPosition{X: x, Y: y})
	})
}

// ActivationPolicy is NSApplicationActivationPolicy: regular, accessory or prohibited.
func (a DarwinApp) ActivationPolicy() (policy int) {
	if get := a.opts.Native.ActivationPolicy; get != nil {
		a.DispatchMainSync(func() { policy = get() })
	}
	return policy
}

// SetActivationPolicy says whether the application has the policy now.
func (a DarwinApp) SetActivationPolicy(policy int) bool {
	v := tauriruntime.ActivationPolicy(policy)
	err := a.ask(func(h *tauri.AppHandle) error {
		a.mu.Lock()
		native, early := a.native, a.phase == built
		a.mu.Unlock()
		if early {
			native.SetActivationPolicy(v) // or the start of the loop would set its own again
		}
		return h.SetActivationPolicy(v)
	})
	if err != nil {
		a.opts.Logger.Error("set_activation_policy_failed", "error", err)
		return false
	}
	return a.opts.Native.ActivationPolicy == nil || a.ActivationPolicy() == policy
}

// SetAppIcon changes the icon in the Dock. No data gives back the one of the bundle.
func (a DarwinApp) SetAppIcon(data []byte) error {
	set := a.opts.Native.SetDockIcon
	if set == nil {
		return missing("the icon of the application")
	}
	return a.ask(func(*tauri.AppHandle) error { return set(data) })
}

func (a WindowsApp) WindowHWND(label string) uintptr {
	return a.handleOf(label, (*NativeWindow).ToplevelHandle)
}
func (a WindowsApp) WindowWebViewHWND(label string) uintptr { return a.WindowWebViewHandle(label) }
func (a WindowsApp) WindowDPIScale(label string) float64    { return a.WindowBackingScale(label) }

// PrimaryHWND is the main window, or the first one.
func (a WindowsApp) PrimaryHWND() uintptr {
	w, err := a.target("")
	if err != nil {
		return 0
	}
	return w.ToplevelHandle()
}

func (a WindowsApp) AttachNativeChildView(label string, child uintptr, order core.NativeZOrder) error {
	return a.on(label, func(w *NativeWindow) error { return w.attachChild(child, order) })
}
func (a WindowsApp) DetachNativeChildView(label string, child uintptr) error {
	return a.on(label, func(w *NativeWindow) error { return w.detachChild(child) })
}

func (a WindowsApp) SetWindowBackgroundColor(label string, red, green, blue, alpha float64) error {
	return a.setBackground(label, red, green, blue, alpha)
}

// The port does not host WebView2 in DirectComposition. The answers are those that the current
// backend has for a window without it.
var errNoComposition = errors.New("windows: DirectComposition is not active on this window")

func (a WindowsApp) WindowCompositionDevice(string) uintptr        { return 0 }
func (a WindowsApp) WindowCompositionRootVisual(string) uintptr    { return 0 }
func (a WindowsApp) WindowCompositionWebViewVisual(string) uintptr { return 0 }
func (a WindowsApp) AttachCompositionVisual(label string, _ uintptr, _ core.NativeZOrder) error {
	return a.CommitComposition(label)
}
func (a WindowsApp) CommitComposition(label string) error {
	return a.on(label, func(*NativeWindow) error { return errNoComposition })
}

func (a WindowsApp) SetWindowIcon(label string, rgba []byte, width, height int) error {
	return a.setWindowIcon(label, rgba, width, height)
}
func (a WindowsApp) SetWindowIconBytes(label string, data []byte) error {
	return a.setWindowIconBytes(label, data)
}
func (a WindowsApp) SetAppIcon(data []byte) error { return a.setAppIcon(data) }

// WindowXID is the X11 window, and 0 with Wayland.
func (a LinuxApp) WindowXID(label string) uintptr { return a.handleOf(label, (*NativeWindow).xid) }

// WindowWebViewOffset is where the page begins below the menu bar, in logical pixels, and the scale.
func (a LinuxApp) WindowWebViewOffset(label string) (x, y int, scale float64) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, 0
	}
	scale = 1
	err := w.do(func(window *tauri.Window) error {
		v, err := window.ScaleFactor()
		if err != nil {
			return err
		}
		scale = v
		top, err := w.toplevel(window)
		if err != nil {
			return err
		}
		webview, err := w.webview()
		if find := a.opts.Native.WebviewOffset; err == nil && find != nil && top != 0 && webview != 0 {
			x, y = find(top, webview)
		}
		return err
	})
	if err != nil && !errors.Is(err, ErrWindowClosed) {
		w.report("webview_offset_failed", err)
	}
	return x, y, scale
}

func (a LinuxApp) SetWindowIcon(label string, rgba []byte, width, height int) error {
	return a.setWindowIcon(label, rgba, width, height)
}
func (a LinuxApp) SetWindowIconBytes(label string, data []byte) error {
	return a.setWindowIconBytes(label, data)
}
func (a LinuxApp) SetAppIcon(data []byte) error { return a.setAppIcon(data) }

// setBackground colors the window and its webview. The channels go from 0 to 1.
func (a *App) setBackground(label string, red, green, blue, alpha float64) error {
	return a.on(label, func(w *NativeWindow) error {
		var c [4]uint8
		for i, v := range []float64{red, green, blue, alpha} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("%s: background color channels must be finite (got %v, %v, %v, %v)", a.opts.Settings.GOOS, red, green, blue, alpha)
			}
			c[i] = uint8(math.Round(min(max(v, 0), 1) * 255))
		}
		color := tauriutils.Color{R: c[0], G: c[1], B: c[2], A: c[3]}
		return w.do(func(window *tauri.Window) error {
			err := window.SetBackgroundColor(&color)
			if view := w.view(); err == nil && view != nil {
				err = view.SetBackgroundColor(&color)
			}
			return err
		})
	})
}

// setIcon gives the window an icon, or takes it away for nil.
func (w *NativeWindow) setIcon(icon *image.Image) error {
	return w.do(func(window *tauri.Window) error {
		if icon != nil {
			return window.SetIcon(*icon)
		}
		clear := w.app.opts.Native.ClearIcon
		if clear == nil {
			return missing("a window without an icon")
		}
		top, err := w.toplevel(window)
		if err != nil {
			return err
		}
		return clear(top)
	})
}

// setWindowIcon takes rows of red, green, blue and alpha. Nothing at all takes the icon away.
func (a *App) setWindowIcon(label string, rgba []byte, width, height int) error {
	return a.on(label, func(w *NativeWindow) error {
		if len(rgba) == 0 && width == 0 && height == 0 {
			return w.setIcon(nil)
		}
		goos := a.opts.Settings.GOOS
		switch {
		case width <= 0 || height <= 0:
			return fmt.Errorf("%s: icon dimensions must be positive (got %dx%d)", goos, width, height)
		case width > 1<<24/height:
			return fmt.Errorf("%s: icon dimensions out of range (%dx%d)", goos, width, height)
		case len(rgba) != width*height*4:
			return fmt.Errorf("%s: icon RGBA buffer length %d does not match %dx%d*4 (%d)", goos, len(rgba), width, height, width*height*4)
		}
		icon := image.New(rgba, uint32(width), uint32(height))
		return w.setIcon(&icon)
	})
}

// decodeIcon reads a PNG or ICO file, and nil for no data.
func (a *App) decodeIcon(data []byte) (*image.Image, error) {
	if len(data) == 0 {
		return nil, nil
	}
	icon, err := image.FromBytes(data)
	if err != nil {
		return nil, fmt.Errorf("%s: decode icon image: %w", a.opts.Settings.GOOS, err)
	}
	return &icon, nil
}

func (a *App) setWindowIconBytes(label string, data []byte) error {
	return a.on(label, func(w *NativeWindow) error {
		icon, err := a.decodeIcon(data)
		if err != nil {
			return err
		}
		return w.setIcon(icon)
	})
}

// setAppIcon gives the icon to every window, also to those that are made later.
func (a *App) setAppIcon(data []byte) error {
	icon, err := a.decodeIcon(data)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.icon = icon
	a.mu.Unlock()
	for _, w := range a.Windows() {
		if e := w.setIcon(icon); e != nil && !errors.Is(e, ErrWindowClosed) && err == nil {
			err = e
		}
	}
	return err
}

// dress gives a new window the icon of the application.
func (w *NativeWindow) dress(window *tauri.Window) {
	w.app.mu.Lock()
	icon := w.app.icon
	w.app.mu.Unlock()
	if icon != nil {
		w.report("set_icon_failed", window.SetIcon(*icon))
	}
}
