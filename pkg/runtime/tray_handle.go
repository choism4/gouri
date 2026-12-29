//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// TrayIcon owns one native reference. Close it when done. This does not
// remove the application's registration or invalidate other handles.
type TrayIcon struct{ icon *tauri.TrayIcon }

// TrayRect retains the logical or physical units reported by the platform.
type TrayRect = rt.Rect

func (a appHandle) OnTrayIconEvent(fn TrayIconEventHandler) {
	if fn != nil {
		a.AppHandle.OnTrayIconEvent(nativeTrayHandler(fn))
	}
}

func (a appHandle) TrayByID(id string) (*TrayIcon, bool)       { return TrayByID(a, id) }
func (a appHandle) RemoveTrayByID(id string) (*TrayIcon, bool) { return RemoveTrayByID(a, id) }

// TrayByID finds a tray created by the configuration, a webview or Go.
func TrayByID(source any, id string) (*TrayIcon, bool) {
	if m := desktopManager(source); m != nil {
		if t := m.AppHandle().TrayByID(id); t != nil {
			return &TrayIcon{t}, true
		}
	}
	return nil, false
}

// RemoveTrayByID transfers the application's reference to the caller.
// The JavaScript resource ID is invalidated immediately. The native icon
// remains alive until the last owner closes its handle.
func RemoveTrayByID(source any, id string) (*TrayIcon, bool) {
	if m := desktopManager(source); m != nil {
		if t := m.AppHandle().RemoveTrayByID(id); t != nil {
			return &TrayIcon{t}, true
		}
	}
	return nil, false
}

func (t *TrayIcon) Close() {
	if t != nil {
		t.icon.Close()
	}
}

// Clone returns another owner, or nil if this handle was closed.
func (t *TrayIcon) Clone() *TrayIcon {
	if t != nil {
		if v := t.icon.Clone(); v != nil {
			return &TrayIcon{v}
		}
	}
	return nil
}

func (t *TrayIcon) ID() string           { return t.icon.ID() }
func (t *TrayIcon) AppHandle() AppHandle { return appHandle{t.icon.AppHandle()} }

// OnMenuEvent registers a global app listener, including other menus.
func (t *TrayIcon) OnMenuEvent(fn MenuEventHandler) {
	if fn != nil {
		t.icon.OnMenuEvent(nativeMenuHandler(fn))
	}
}

// OnTrayIconEvent replaces the handler for this icon only.
func (t *TrayIcon) OnTrayIconEvent(fn TrayIconEventHandler) {
	if fn != nil {
		t.icon.OnTrayIconEvent(func(v *tauri.TrayIcon, e tauri.TrayIconEvent) { fn(menuApp{v.AppHandle()}, e) })
	}
}

func nativeImage(i *Image) *image.Image {
	if i == nil {
		return nil
	}
	return &i.native
}

func (t *TrayIcon) SetIcon(i *Image) error { return t.icon.SetIcon(nativeImage(i)) }

// SetNativeIcon sets a Tauri NativeIcon variant such as "Folder". Use nil
// to remove the image.
func (t *TrayIcon) SetNativeIcon(name *string) error {
	if name == nil {
		return t.icon.SetNativeIcon(nil)
	}
	icon, err := desktopadapter.ParseNativeIcon(*name)
	if err != nil {
		return err
	}
	return t.icon.SetNativeIcon(&icon)
}

// SetIconTemplated replaces the image and enables template rendering on macOS.
func (t *TrayIcon) SetIconTemplated(i *Image) error {
	return t.icon.SetIconTemplated(nativeImage(i))
}

// IconIsTemplate reports the template flag on macOS and false elsewhere.
func (t *TrayIcon) IconIsTemplate() (bool, error) { return t.icon.IconIsTemplate() }

func (t *TrayIcon) SetIconAsTemplate(isTemplate bool) error {
	return t.icon.SetIconAsTemplate(isTemplate)
}
func (t *TrayIcon) SetIconWithAsTemplate(i *Image, isTemplate bool) error {
	return t.icon.SetIconWithAsTemplate(nativeImage(i), isTemplate)
}
func (t *TrayIcon) SetTitle(title *string) error      { return t.icon.SetTitle(title) }
func (t *TrayIcon) SetTooltip(tooltip *string) error  { return t.icon.SetTooltip(tooltip) }
func (t *TrayIcon) SetVisible(visible bool) error     { return t.icon.SetVisible(visible) }
func (t *TrayIcon) SetTempDirPath(path *string) error { return t.icon.SetTempDirPath(path) }
func (t *TrayIcon) SetShowMenuOnLeftClick(enable bool) error {
	return t.icon.SetShowMenuOnLeftClick(enable)
}
func (t *TrayIcon) SetShowMenuOnRightClick(enable bool) error {
	return t.icon.SetShowMenuOnRightClick(enable)
}
func (t *TrayIcon) ShowMenu() error          { return t.icon.ShowMenu() }
func (t *TrayIcon) Rect() (*TrayRect, error) { return t.icon.Rect() }

// InnerTrayIcon borrows a native tray icon on the UI thread. The handle
// and its AppIndicator pointer may only be used inside WithInnerTrayIcon.
type InnerTrayIcon struct{ native *trayicon.TrayIcon }

func (i InnerTrayIcon) ID() string                           { return i.native.ID().String() }
func (i InnerTrayIcon) IconIsTemplate() (bool, error)        { return i.native.IconIsTemplate() }
func (i InnerTrayIcon) AppIndicator() (uintptr, bool, error) { return i.native.AppIndicator() }

// WithInnerTrayIcon calls fn on the UI thread and returns its result.
func WithInnerTrayIcon[T any](t *TrayIcon, fn func(InnerTrayIcon) T) (T, error) {
	if t == nil || t.icon == nil || fn == nil {
		var zero T
		return zero, errors.New("tray icon: expected a handle and callback")
	}
	return tauri.WithInnerTrayIcon(t.icon, func(native *trayicon.TrayIcon) T {
		hold := native.Clone()
		defer hold.Close()
		return fn(InnerTrayIcon{hold})
	})
}

// WithInnerTrayIcon calls fn on the UI thread and waits for it to return.
func (t *TrayIcon) WithInnerTrayIcon(fn func(InnerTrayIcon)) error {
	if fn == nil {
		return errors.New("tray icon: missing callback")
	}
	_, err := WithInnerTrayIcon(t, func(icon InnerTrayIcon) struct{} { fn(icon); return struct{}{} })
	return err
}

// SetNativeMenu shares a menu, including its items and event handlers,
// with the tray. The caller retains ownership of the supplied handle.
func (t *TrayIcon) SetNativeMenu(menu ContextMenu) error {
	if menu == nil {
		return t.icon.SetMenu(nil)
	}
	if !contextMenuFor(menu, t.icon.AppHandle()) {
		return errors.New("tray icon: expected a menu of the same application")
	}
	return t.icon.SetMenu(menu)
}

// SetMenu installs a native menu. On Linux removing an existing menu
// with nil has no effect, as in the original tray backend.
func (t *TrayIcon) SetMenu(menu *AppMenu) error {
	if menu == nil {
		return t.icon.SetMenu(nil)
	}
	hold := t.icon.Clone()
	if hold == nil {
		return errors.New("tray icon: handle is closed")
	}
	defer hold.Close()
	bar, err := desktopadapter.BuildAppMenu(hold.AppHandle(), *menu)
	if err != nil {
		return err
	}
	defer bar.Close()
	return hold.SetMenu(bar)
}
