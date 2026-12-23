//go:build linux && !android

package linux

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
)

var (
	linuxThemeOnce     sync.Once
	gObjectGetProperty func(obj uintptr, name string, value *gValue)
	gValueGetBoolean   func(value *gValue) int32
)

func loadLinuxThemeGetters() {
	linuxThemeOnce.Do(func() {
		lib, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		if fn, err := purego.Dlsym(lib, "g_object_get_property"); err == nil {
			purego.RegisterFunc(&gObjectGetProperty, fn)
		}
		if fn, err := purego.Dlsym(lib, "g_value_get_boolean"); err == nil {
			purego.RegisterFunc(&gValueGetBoolean, fn)
		}
	})
}

// Theme returns the window's effective theme ("dark" or "light"), reading
// GTK's gtk-application-prefer-dark-theme property and falling back to "light"
// like tao 0.37.3 Window::theme() when no portal override is available.
// Replaced by the Linux window slice (L...).
func (w *Window) Theme() (string, error) {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return "", ErrWindowClosed
	}
	w.mu.Unlock()

	theme := "light"
	loadLinuxThemeGetters()
	DispatchMainSync(func() {
		if w.libs.gtkSettingsGetDefault == nil || gObjectGetProperty == nil || gValueGetBoolean == nil || w.libs.gValueInit == nil {
			return
		}
		settings := w.libs.gtkSettingsGetDefault()
		if settings == 0 {
			return
		}
		var gv gValue
		w.libs.gValueInit(&gv, gTypeBoolean)
		gObjectGetProperty(settings, "gtk-application-prefer-dark-theme", &gv)
		if gValueGetBoolean(&gv) != 0 {
			theme = "dark"
		}
		if w.libs.gValueUnset != nil {
			w.libs.gValueUnset(&gv)
		}
	})
	return theme, nil
}

// WindowTheme returns the effective theme of the window matching label.
// Replaced by the Linux window slice (L...).
func (a *App) WindowTheme(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	return w.Theme()
}
