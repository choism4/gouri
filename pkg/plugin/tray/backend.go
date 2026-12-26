//go:build (darwin && !ios) || windows || (linux && !android)

package tray

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

var errNoApplication = errors.New("tray: there is no application")

// nativeTrays is the backend of the application. It sends the events of an icon itself.
type nativeTrays interface {
	Create(icon *TrayIcon, events func(Event), installed func(*menu.Menu)) (uintptr, error)
	SetTitle(handle uintptr, title string) error
	SetTooltip(handle uintptr, tooltip string) error
	SetIcon(handle uintptr, data []byte, template bool) error
	SetIconAsTemplate(handle uintptr, template bool) error
	SetMenu(handle uintptr, m *menu.Menu) error
	SetVisible(handle uintptr, visible bool) error
	SetShowMenuOnLeftClick(handle uintptr, enable bool) error
	Remove(handle uintptr) error
}

// portBackend is the backend of the application, which may be made after the plugin.
type portBackend struct{}

func with(fn func(nativeTrays) error) error {
	b, ok := desktopowner.Trays().(nativeTrays)
	if !ok {
		return errNoApplication
	}
	return fn(b)
}

func (portBackend) Create(icon *TrayIcon) (handle uintptr, err error) {
	icon.menuOnOwner = true
	err = with(func(b nativeTrays) (err error) {
		handle, err = b.Create(icon, icon.enqueueEvent, icon.menuInstalled)
		return err
	})
	return handle, err
}
func (portBackend) SetTitle(handle uintptr, title string) error {
	return with(func(b nativeTrays) error { return b.SetTitle(handle, title) })
}
func (portBackend) SetTooltip(handle uintptr, tooltip string) error {
	return with(func(b nativeTrays) error { return b.SetTooltip(handle, tooltip) })
}
func (portBackend) SetIcon(handle uintptr, data []byte, template bool) error {
	return with(func(b nativeTrays) error { return b.SetIcon(handle, data, template) })
}
func (portBackend) SetIconAsTemplate(handle uintptr, template bool) error {
	return with(func(b nativeTrays) error { return b.SetIconAsTemplate(handle, template) })
}
func (portBackend) SetMenu(handle uintptr, m *menu.Menu) error {
	return with(func(b nativeTrays) error { return b.SetMenu(handle, m) })
}
func (portBackend) SetVisible(handle uintptr, visible bool) error {
	return with(func(b nativeTrays) error { return b.SetVisible(handle, visible) })
}
func (portBackend) SetShowMenuOnLeftClick(handle uintptr, enable bool) error {
	return with(func(b nativeTrays) error { return b.SetShowMenuOnLeftClick(handle, enable) })
}
func (portBackend) Remove(handle uintptr) error {
	return with(func(b nativeTrays) error { return b.Remove(handle) })
}
