//go:build linux

package linux

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	gBusTypeSession = 2

	portalBusName   = "org.freedesktop.portal.Desktop"
	portalPath      = "/org/freedesktop/portal/desktop"
	portalSettings  = "org.freedesktop.portal.Settings"
	appearanceNS    = "org.freedesktop.appearance"
	colorSchemeKey  = "color-scheme"
	portalTimeoutMs = 5000
)

// portalLibs holds the GIO/GLib symbols for reading the XDG desktop
// portal's appearance settings, as tao's portal.rs does over D-Bus.
type portalLibs struct {
	gBusGetSync                    func(busType int32, cancellable uintptr, err *uintptr) uintptr
	gDBusConnectionCallSync        func(conn uintptr, busName, path, iface, method string, params, replyType uintptr, flags int32, timeout int32, cancellable uintptr, err *uintptr) uintptr
	gDBusConnectionSignalSubscribe func(conn uintptr, sender, iface, member, path, arg0 string, flags int32, cb, userData, freeFn uintptr) uint32
	gVariantNewString              func(s string) uintptr
	gVariantNewTuple               func(children *uintptr, n uintptr) uintptr
	gVariantGetChildValue          func(v uintptr, i uintptr) uintptr
	gVariantGetVariant             func(v uintptr) uintptr
	gVariantGetTypeString          func(v uintptr) *byte
	gVariantGetUint32              func(v uintptr) uint32
	gVariantGetString              func(v uintptr, length uintptr) *byte
	gVariantUnref                  func(v uintptr)
	gErrorFree                     func(err uintptr)
}

func (p *portalLibs) complete() bool {
	return p.gBusGetSync != nil && p.gDBusConnectionCallSync != nil && p.gDBusConnectionSignalSubscribe != nil &&
		p.gVariantNewString != nil && p.gVariantNewTuple != nil && p.gVariantGetChildValue != nil &&
		p.gVariantGetVariant != nil && p.gVariantGetTypeString != nil && p.gVariantGetUint32 != nil &&
		p.gVariantGetString != nil && p.gVariantUnref != nil && p.gErrorFree != nil
}

var (
	portalOnce sync.Once
	portalSyms portalLibs
)

func (l *nativeLibs) portal() *portalLibs {
	portalOnce.Do(func() {
		r := l.resolved
		if r == nil {
			return
		}
		bindOptional(&portalSyms.gBusGetSync, r.GIO, "g_bus_get_sync")
		bindOptional(&portalSyms.gDBusConnectionCallSync, r.GIO, "g_dbus_connection_call_sync")
		bindOptional(&portalSyms.gDBusConnectionSignalSubscribe, r.GIO, "g_dbus_connection_signal_subscribe")
		bindOptional(&portalSyms.gVariantNewString, r.GLib, "g_variant_new_string")
		bindOptional(&portalSyms.gVariantNewTuple, r.GLib, "g_variant_new_tuple")
		bindOptional(&portalSyms.gVariantGetChildValue, r.GLib, "g_variant_get_child_value")
		bindOptional(&portalSyms.gVariantGetVariant, r.GLib, "g_variant_get_variant")
		bindOptional(&portalSyms.gVariantGetTypeString, r.GLib, "g_variant_get_type_string")
		bindOptional(&portalSyms.gVariantGetUint32, r.GLib, "g_variant_get_uint32")
		bindOptional(&portalSyms.gVariantGetString, r.GLib, "g_variant_get_string")
		bindOptional(&portalSyms.gVariantUnref, r.GLib, "g_variant_unref")
		bindOptional(&portalSyms.gErrorFree, r.GLib, "g_error_free")
	})
	return &portalSyms
}

// colorSchemeTheme is tao's color_scheme_to_theme: 1 prefers dark, anything
// else (2 prefers light, 0 no preference) is light.
func colorSchemeTheme(scheme uint32) string {
	if scheme == 1 {
		return "dark"
	}
	return "light"
}

// sessionBusConfigured reports whether a session bus can be reached without
// GLib autolaunching one: DBUS_SESSION_BUS_ADDRESS is set, or the default
// $XDG_RUNTIME_DIR/bus socket exists.
func sessionBusConfigured() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		if _, err := os.Stat(filepath.Join(dir, "bus")); err == nil {
			return true
		}
	}
	return false
}

// sessionBus returns the shared session bus connection, or 0.
func (p *portalLibs) sessionBus() uintptr {
	if !p.complete() || !sessionBusConfigured() {
		return 0
	}
	var gerr uintptr
	conn := p.gBusGetSync(gBusTypeSession, 0, &gerr)
	if gerr != 0 {
		p.gErrorFree(gerr)
		return 0
	}
	return conn
}

// unwrapUint32 unwraps nested variants down to a uint32.
func (p *portalLibs) unwrapUint32(v uintptr) (uint32, bool) {
	for depth := 0; v != 0 && depth < 4; depth++ {
		switch cStringToGo(p.gVariantGetTypeString(v)) {
		case "u":
			n := p.gVariantGetUint32(v)
			p.gVariantUnref(v)
			return n, true
		case "v":
			inner := p.gVariantGetVariant(v)
			p.gVariantUnref(v)
			v = inner
		default:
			p.gVariantUnref(v)
			return 0, false
		}
	}
	if v != 0 {
		p.gVariantUnref(v)
	}
	return 0, false
}

// portalTheme reads org.freedesktop.appearance color-scheme from the
// desktop portal, like tao's portal::theme. ok is false when there is no
// session bus or portal.
func (l *nativeLibs) portalTheme() (string, bool) {
	p := l.portal()
	conn := p.sessionBus()
	if conn == 0 {
		return "", false
	}
	args := [2]uintptr{p.gVariantNewString(appearanceNS), p.gVariantNewString(colorSchemeKey)}
	params := p.gVariantNewTuple(&args[0], 2)
	var gerr uintptr
	reply := p.gDBusConnectionCallSync(conn, portalBusName, portalPath, portalSettings, "Read", params, 0, 0, portalTimeoutMs, 0, &gerr)
	if gerr != 0 {
		p.gErrorFree(gerr)
		return "", false
	}
	if reply == 0 {
		return "", false
	}
	scheme, ok := p.unwrapUint32(p.gVariantGetChildValue(reply, 0))
	p.gVariantUnref(reply)
	if !ok {
		return "", false
	}
	return colorSchemeTheme(scheme), true
}

// effectiveTheme is tao's Window::theme on Linux: the theme set_theme
// chose (GTK's dark preference is application-wide), else the portal's,
// else light.
func (a *App) effectiveTheme() string {
	a.themeMu.Lock()
	explicit := a.explicitTheme
	a.themeMu.Unlock()
	if explicit != "" {
		return explicit
	}
	if theme, ok := a.libs.portalTheme(); ok {
		return theme
	}
	return "light"
}

// WindowTheme implements plugin.WindowThemeGetter.
func (a *App) WindowTheme(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	if _, _, live := w.liveHandles(); !live {
		return "", ErrWindowClosed
	}
	return a.effectiveTheme(), nil
}

// applyTheme sets GTK's dark preference for theme and tells every window
// whose last reported theme differs (tao emits ThemeChanged to all windows).
// Main thread.
func (a *App) applyThemeOnMain(theme string) {
	l := a.libs
	if l.gtkSettingsGetDefault != nil && l.gObjectSetProperty != nil && l.gValueInit != nil && l.gValueSetBoolean != nil {
		if settings := l.gtkSettingsGetDefault(); settings != 0 {
			var gv gValue
			l.gValueInit(&gv, gTypeBoolean)
			l.gValueSetBoolean(&gv, gbool(theme == "dark"))
			l.gObjectSetProperty(settings, "gtk-application-prefer-dark-theme", &gv)
			if l.gValueUnset != nil {
				l.gValueUnset(&gv)
			}
		}
	}
	for _, w := range a.Windows() {
		w.mu.Lock()
		last := w.lastTheme
		w.lastTheme = theme
		w.mu.Unlock()
		if last != "" && last != theme {
			w.emitEvent("tauri://theme-changed", theme)
		}
	}
}

var (
	themeTrampolineOnce sync.Once
	themeTrampoline     uintptr
	themeAppsMu         sync.Mutex
	themeApps           = map[uintptr]*App{}
)

// subscribePortalTheme follows the portal's SettingChanged signal for
// color-scheme (tao portal::receive_theme_changed). The callback runs on the
// GTK main context. Main thread; once per App.
func (a *App) subscribePortalTheme() {
	a.themeMu.Lock()
	done := a.themeSubscribed
	a.themeSubscribed = true
	a.themeMu.Unlock()
	if done {
		return
	}
	p := a.libs.portal()
	conn := p.sessionBus()
	if conn == 0 {
		return
	}
	themeTrampolineOnce.Do(func() {
		themeTrampoline = purego.NewCallback(func(_conn, _sender, _path, _iface, _signal, params, userData uintptr) uintptr {
			themeAppsMu.Lock()
			app := themeApps[userData]
			themeAppsMu.Unlock()
			if app != nil {
				app.onPortalSettingChanged(params)
			}
			return 0
		})
	})
	id := uintptr(unsafe.Pointer(a))
	themeAppsMu.Lock()
	themeApps[id] = a
	themeAppsMu.Unlock()
	if p.gDBusConnectionSignalSubscribe(conn, portalBusName, portalSettings, "SettingChanged", portalPath, appearanceNS, 0, themeTrampoline, id, 0) == 0 {
		slog.Warn("linux: could not subscribe to the desktop portal's SettingChanged signal")
	}
}

// onPortalSettingChanged handles SettingChanged (namespace, key, value).
func (a *App) onPortalSettingChanged(params uintptr) {
	p := a.libs.portal()
	if params == 0 || cStringToGo(p.gVariantGetTypeString(params)) != "(ssv)" {
		return
	}
	ns := p.gVariantGetChildValue(params, 0)
	key := p.gVariantGetChildValue(params, 1)
	nsName, keyName := cStringToGo(p.gVariantGetString(ns, 0)), cStringToGo(p.gVariantGetString(key, 0))
	p.gVariantUnref(ns)
	p.gVariantUnref(key)
	if nsName != appearanceNS || keyName != colorSchemeKey {
		return
	}
	scheme, ok := p.unwrapUint32(p.gVariantGetChildValue(params, 2))
	if !ok {
		return
	}
	a.themeMu.Lock()
	explicit := a.explicitTheme
	a.themeMu.Unlock()
	// A theme the application set explicitly wins over the system's (tao).
	if explicit == "" {
		a.applyThemeOnMain(colorSchemeTheme(scheme))
	}
}
