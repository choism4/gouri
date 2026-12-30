//go:build !android

package desktopadapter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/tauri"
)

// gtk has the functions that the port does not bind. One that is missing stays nil, as in the
// current backend: what needs it is then not available.
type gtk struct {
	setProgram   func(string)
	setAppName   func(string)
	getWindow    func(widget uintptr) uintptr
	realize      func(widget uintptr)
	translate    func(from, to uintptr, x, y int32, toX, toY *int32) int32
	setIcon      func(window, pixbuf uintptr)
	setFunctions func(window uintptr, functions int32)
	setDeletable func(window uintptr, on int32)
	display      func(window uintptr) uintptr
	wayland      func() uintptr
	x11          func() uintptr
	xid          func(window uintptr) uintptr
	isA          func(object, kind uintptr) int32
}

var loadGTK = sync.OnceValue(func() *gtk {
	g := new(gtk)
	for _, lib := range []struct {
		names []string
		funcs map[string]any
	}{
		{[]string{"libglib-2.0.so.0", "libglib-2.0.so"}, map[string]any{
			"g_set_prgname": &g.setProgram, "g_set_application_name": &g.setAppName}},
		{[]string{"libgtk-3.so.0", "libgtk-3.so"}, map[string]any{
			"gtk_widget_get_window": &g.getWindow, "gtk_widget_realize": &g.realize,
			"gtk_widget_translate_coordinates": &g.translate, "gtk_window_set_icon": &g.setIcon,
			"gtk_window_set_deletable": &g.setDeletable}},
		{[]string{"libgdk-3.so.0", "libgdk-3.so"}, map[string]any{
			"gdk_window_set_functions": &g.setFunctions, "gdk_window_get_display": &g.display,
			"gdk_wayland_display_get_type": &g.wayland, "gdk_x11_window_get_type": &g.x11, "gdk_x11_window_get_xid": &g.xid}},
		{[]string{"libgobject-2.0.so.0", "libgobject-2.0.so"}, map[string]any{"g_type_check_instance_is_a": &g.isA}},
	} {
		var handle uintptr
		for _, name := range lib.names {
			if handle, _ = purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_LOCAL); handle != 0 {
				break
			}
		}
		if handle == 0 {
			continue
		}
		for name, f := range lib.funcs {
			if p, err := purego.Dlsym(handle, name); err == nil && p != 0 {
				purego.RegisterFunc(f, p)
			}
		}
	}
	return g
})

// window is the GdkWindow of a GtkWindow, which has none before it is realized.
func (g *gtk) window(widget uintptr) uintptr {
	if g.getWindow == nil {
		return 0
	}
	w := g.getWindow(widget)
	if w == 0 && g.realize != nil {
		g.realize(widget)
		w = g.getWindow(widget)
	}
	return w
}

// GdkWMFunction. With all, the other bits are those to switch off.
const (
	wmAll      = 1 << 0
	wmMinimize = 1 << 3
	wmMaximize = 1 << 4
	wmClose    = 1 << 5
)

func (g *gtk) setButtons(widget uintptr, maximize, minimize, closable bool) error {
	// This writes the hint too, with the close button alone. tao does it later, and then GTK sees no change and leaves
	// the hint of the other buttons as it is.
	if g.setDeletable != nil {
		on := int32(0)
		if closable {
			on = 1
		}
		g.setDeletable(widget, on)
	}
	if g.setFunctions == nil || g.getWindow == nil {
		if maximize && minimize {
			return nil
		}
		return fmt.Errorf("linux: gdk_window_set_functions is unavailable: %w", errors.ErrUnsupported)
	}
	w := g.window(widget)
	if w == 0 {
		return errors.New("linux: window has no GdkWindow")
	}
	if g.display != nil && g.wayland != nil && g.isA != nil && g.isA(g.display(w), g.wayland()) != 0 {
		if maximize && minimize {
			return nil
		}
		return fmt.Errorf("linux: Wayland has no window manager hint to disable maximize or minimize: %w", errors.ErrUnsupported)
	}
	functions := int32(wmAll)
	for bit, on := range map[int32]bool{wmMinimize: minimize, wmMaximize: maximize, wmClose: closable} {
		if !on {
			functions |= bit
		}
	}
	g.setFunctions(w, functions)
	return nil
}

func (g *gtk) windowID(widget uintptr) uintptr {
	w := g.window(widget)
	if w == 0 || g.xid == nil || g.x11 == nil || g.isA == nil || g.isA(w, g.x11()) == 0 {
		return 0 // gdk_x11_window_get_xid must not get a window of Wayland
	}
	return g.xid(w)
}

func (g *gtk) offset(widget, webview uintptr) (x, y int) {
	var dx, dy int32
	if g.translate == nil || g.translate(webview, widget, 0, 0, &dx, &dy) == 0 {
		return 0, 0
	}
	return int(dx), int(dy)
}

func (g *gtk) clearIcon(widget uintptr) error {
	if g.setIcon == nil {
		return errors.New("linux: gtk_window_set_icon is unavailable")
	}
	g.setIcon(widget, 0)
	return nil
}

// SystemNative is the Native of this system. GTK has no child views of other toolkits.
func SystemNative() Native {
	return Native{
		identity: func(identifier, name string, tauriDefaults bool) {
			g := loadGTK()
			// gtk-rs passes argv[0] to gtk_init_check. GTK uses its basename
			// for WM_CLASS even when the GtkApplication has a separate ID.
			// The .desktop entry also uses the basename for StartupWMClass.
			program := identifier
			if tauriDefaults && len(os.Args) > 0 && os.Args[0] != "" {
				program = filepath.Base(os.Args[0])
			}
			if program != "" && g.setProgram != nil {
				g.setProgram(program)
			}
			if name = strings.TrimSpace(name); name != "" && g.setAppName != nil {
				g.setAppName(name)
			}
		},
		XID:           func(window uintptr) uintptr { return loadGTK().windowID(window) },
		WebviewOffset: func(window, webview uintptr) (x, y int) { return loadGTK().offset(window, webview) },
		SetButtons: func(window uintptr, maximize, minimize, closable bool) error {
			return loadGTK().setButtons(window, maximize, minimize, closable)
		},
		ClearIcon: func(window uintptr) error { return loadGTK().clearIcon(window) },
		LoadHTML: func(view tauri.PlatformWebview, html, base string) (uint64, error) {
			api, err := webkitgtk.Load()
			if err != nil {
				return 0, err
			}
			webview := webkitgtk.ID(address(view.Inner))
			if webview == 0 {
				return 0, ErrWindowClosed
			}
			if base == "" {
				api.ViewLoadHTML(webview, html)
			} else {
				api.ViewLoadHTMLAt(webview, html, base)
			}
			return 0, nil
		},
	}
}

func platformWebview(view tauri.PlatformWebview) PlatformWebview {
	return PlatformWebview{Inner: address(view.Inner)}
}

func gtkAddress(value any, err error) (uintptr, error) {
	p := borrowGTK(value)
	if err != nil {
		return 0, err
	}
	if p == 0 {
		return 0, &tauri.Error{Kind: tauri.ErrKindInvalidWindowHandle}
	}
	return p, nil
}

func (w ManagedWindow) GTKWindow() (uintptr, error)   { return gtkAddress(w.Window.GTKWindow()) }
func (w ManagedWindow) DefaultVBox() (uintptr, error) { return gtkAddress(w.Window.DefaultVBox()) }
func (w *ManagedWebviewWindow) GTKWindow() (uintptr, error) {
	return gtkAddress(w.WebviewWindow.GTKWindow())
}
func (w *ManagedWebviewWindow) DefaultVBox() (uintptr, error) {
	return gtkAddress(w.WebviewWindow.DefaultVBox())
}

// TransientForRaw uses a borrowed GtkWindow as the transient parent.
// Keep the handle valid until Build returns. Use only trusted native handles.
func (b *WebviewWindowBuilder) TransientForRaw(parent uintptr) *WebviewWindowBuilder {
	b.edits = append(b.edits, func(_ *tauri.AppHandle, w *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error) {
		if parent == 0 {
			return nil, &tauri.Error{Kind: tauri.ErrKindInvalidWindowHandle}
		}
		return w.TransientForRaw(parent), nil
	})
	return b
}
