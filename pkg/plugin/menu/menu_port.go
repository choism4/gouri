//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package menu

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopowner"
)

var errNoApplication = errors.New("menu: there is no application")

// portBackend is the backend of the application, which may be made after the menu.
type portBackend struct{}

func defaultBackend() Backend { return portBackend{} }

func with(fn func(Backend) error) error {
	b, ok := desktopowner.Menus().(Backend)
	if !ok {
		return errNoApplication
	}
	return fn(b)
}

func (portBackend) SyncMenu(m *Menu) (handle uintptr, err error) {
	err = with(func(b Backend) (err error) { handle, err = b.SyncMenu(m); return err })
	return handle, err
}
func (portBackend) SetAsAppMenu(m *Menu) error {
	return with(func(b Backend) error { return b.SetAsAppMenu(m) })
}
func (portBackend) SetAsWindowMenu(m *Menu, label string) error {
	return with(func(b Backend) error { return b.SetAsWindowMenu(m, label) })
}
func (portBackend) Popup(m *Menu, label string, at *PopupPosition) error {
	return with(func(b Backend) error { return b.Popup(m, label, at) })
}
func (portBackend) UpdateItem(item Item) error {
	return with(func(b Backend) error { return b.UpdateItem(item) })
}
func (portBackend) DestroyMenu(handle uintptr) error {
	return with(func(b Backend) error { return b.DestroyMenu(handle) })
}
func (portBackend) SetSubmenuNSAppRole(owner *Menu, sub *Submenu, role NSAppMenuRole) error {
	return with(func(b Backend) error {
		if r, ok := b.(NSAppSubmenuBackend); ok {
			return r.SetSubmenuNSAppRole(owner, sub, role)
		}
		return nil
	})
}
