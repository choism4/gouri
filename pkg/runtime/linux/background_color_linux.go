//go:build linux

package linux

import (
	"errors"
	"fmt"
	"sync"
)

const gtkStyleProviderPriorityApplication = 600

type backgroundLibs struct {
	gtkCSSProviderNew             func() uintptr
	gtkCSSProviderLoadFromData    func(provider uintptr, data string, length int, err *uintptr) int32
	gtkWidgetGetStyleContext      func(widget uintptr) uintptr
	gtkStyleContextAddProvider    func(ctx, provider uintptr, priority uint32)
	gtkStyleContextRemoveProvider func(ctx, provider uintptr)
	gErrorFree                    func(err uintptr)
}

var (
	backgroundOnce sync.Once
	backgroundSyms backgroundLibs
)

func (l *nativeLibs) background() *backgroundLibs {
	backgroundOnce.Do(func() {
		r := l.resolved
		if r == nil {
			return
		}
		bindOptional(&backgroundSyms.gtkCSSProviderNew, r.GTK, "gtk_css_provider_new")
		bindOptional(&backgroundSyms.gtkCSSProviderLoadFromData, r.GTK, "gtk_css_provider_load_from_data")
		bindOptional(&backgroundSyms.gtkWidgetGetStyleContext, r.GTK, "gtk_widget_get_style_context")
		bindOptional(&backgroundSyms.gtkStyleContextAddProvider, r.GTK, "gtk_style_context_add_provider")
		bindOptional(&backgroundSyms.gtkStyleContextRemoveProvider, r.GTK, "gtk_style_context_remove_provider")
		bindOptional(&backgroundSyms.gErrorFree, r.GLib, "g_error_free")
	})
	return &backgroundSyms
}

// windowBackgroundCSS is the stylesheet tao installs for a window
// background colour.
func windowBackgroundCSS(rgba [4]uint8) string {
	return fmt.Sprintf("window { background-color: rgba(%d,%d,%d,%g); }", rgba[0], rgba[1], rgba[2], float64(rgba[3])/255)
}

// SetWindowBackgroundColor styles the GtkWindow background with a CSS
// provider, as tao does; without a colour the provider is removed.
func (a *App) SetWindowBackgroundColor(label string, rgba [4]uint8, set bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	syms := w.libs.background()
	if syms.gtkCSSProviderNew == nil || syms.gtkCSSProviderLoadFromData == nil || syms.gtkWidgetGetStyleContext == nil ||
		syms.gtkStyleContextAddProvider == nil || syms.gtkStyleContextRemoveProvider == nil || syms.gErrorFree == nil {
		return errors.New("linux: GtkCssProvider API is unavailable")
	}
	err := ErrWindowClosed
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		ctx := syms.gtkWidgetGetStyleContext(gtkWin)
		if ctx == 0 {
			err = errors.New("linux: window has no style context")
			return
		}
		w.mu.Lock()
		old := w.bgCSSProvider
		w.bgCSSProvider = 0
		w.mu.Unlock()
		if old != 0 {
			syms.gtkStyleContextRemoveProvider(ctx, old)
			w.libs.gObjectUnref(old)
		}
		err = nil
		if !set {
			return
		}
		provider := syms.gtkCSSProviderNew()
		css := windowBackgroundCSS(rgba)
		var gerr uintptr
		if syms.gtkCSSProviderLoadFromData(provider, css, len(css), &gerr) == 0 {
			if gerr != 0 {
				syms.gErrorFree(gerr)
			}
			w.libs.gObjectUnref(provider)
			err = fmt.Errorf("linux: GTK rejected the background stylesheet %q", css)
			return
		}
		syms.gtkStyleContextAddProvider(ctx, provider, gtkStyleProviderPriorityApplication)
		w.mu.Lock()
		w.bgCSSProvider = provider
		w.mu.Unlock()
	})
	return err
}

// SetWebviewBackgroundColor is webkit_web_view_set_background_color (wry).
func (a *App) SetWebviewBackgroundColor(label string, rgba [4]uint8) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	if w.libs.webkitWebViewSetBackgroundColor == nil {
		return errors.New("linux: webkit_web_view_set_background_color is unavailable")
	}
	err := ErrWindowClosed
	DispatchMainSync(func() {
		_, webView, ok := w.liveHandles()
		if !ok {
			return
		}
		c := gdkRGBA{Red: float64(rgba[0]) / 255, Green: float64(rgba[1]) / 255, Blue: float64(rgba[2]) / 255, Alpha: float64(rgba[3]) / 255}
		w.libs.webkitWebViewSetBackgroundColor(webView, &c)
		err = nil
	})
	return err
}

// releaseBackgroundProvider drops the reference setBackgroundColor took on
// its GtkCssProvider when the window goes away; the destroyed window's style
// context already dropped its own. Main thread.
func (w *Window) releaseBackgroundProvider(provider uintptr) {
	if provider != 0 {
		w.libs.gObjectUnref(provider)
	}
}
