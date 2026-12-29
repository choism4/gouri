//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	"github.com/choism4/gouri/pkg/core"
)

// Menu and the item handles own native references. Close each handle
// returned by a constructor, Get, Items, RemoveAt or Clone. AsSubmenu and
// the other As methods borrow the item from its MenuItemKind.
type Menu = tauri.Menu
type MenuItem = tauri.MenuItem
type Submenu = tauri.Submenu
type CheckMenuItem = tauri.CheckMenuItem
type IconMenuItem = tauri.IconMenuItem
type PredefinedMenuItem = tauri.PredefinedMenuItem
type MenuItemKind = tauri.MenuItemKind
type IsMenuItem = tauri.IsMenuItem
type ContextMenu = tauri.ContextMenu

var errMenuOwner = errors.New("menu: expected a running desktop application")

// NewMenu builds a native menu without installing it on any window.
func NewMenu(owner any, spec AppMenu) (*Menu, error) {
	m := desktopManager(owner)
	if m == nil {
		return nil, errMenuOwner
	}
	return desktopadapter.BuildAppMenu(m.AppHandle(), spec)
}

// NewMenuItem creates a normal, check, predefined or submenu item according
// to the same fields used in AppMenu. An empty non-nil Submenu is a submenu.
func NewMenuItem(owner any, spec core.MenuItem) (IsMenuItem, error) {
	m := desktopManager(owner)
	if m == nil {
		return nil, errMenuOwner
	}
	return desktopadapter.BuildMenuItem(m.AppHandle(), spec)
}

// NewIconMenuItem accepts an image obtained from the invoking webview.
func NewIconMenuItem(owner any, spec core.MenuItem, icon *Image) (*IconMenuItem, error) {
	m := desktopManager(owner)
	if m == nil {
		return nil, errMenuOwner
	}
	if spec.Checked != nil || spec.Role != "" || spec.Submenu != nil {
		return nil, errors.New("menu: icon item cannot be a check item, predefined item or submenu")
	}
	var key *string
	if spec.Accelerator != "" {
		key = &spec.Accelerator
	}
	if spec.ID == "" {
		return tauri.NewIconMenuItem(m, spec.Label, spec.IsEnabled(), nativeImage(icon), key)
	}
	return tauri.NewIconMenuItemWithID(m, spec.ID, spec.Label, spec.IsEnabled(), nativeImage(icon), key)
}

func SetMenuItemIcon(item *IconMenuItem, icon *Image) error {
	return item.SetIcon(nativeImage(icon))
}

// SetMenu installs a retained menu, including one returned by a previous
// removal. Check ownership before detaching the currently installed menu.
func (a appHandle) SetMenu(menu *Menu) (*Menu, error) {
	if menu == nil || menu.AppHandle() != a.AppHandle {
		return nil, errors.New("menu: expected a menu of the same application")
	}
	return menu.SetAsAppMenu()
}

func (a appHandle) OnMenuEvent(fn MenuEventHandler) {
	if fn != nil {
		a.AppHandle.OnMenuEvent(nativeMenuHandler(fn))
	}
}

// GetAppMenu retains the installed app menu, including one installed by JS.
func GetAppMenu(owner any) (*Menu, bool) {
	if m := desktopManager(owner); m != nil {
		menu := m.AppHandle().Menu()
		return menu, menu != nil
	}
	return nil, false
}

// RemoveAppMenu returns the previous menu, if any. Closing it is the
// caller's responsibility even when the native platform returned an error.
func RemoveAppMenu(owner any) (*Menu, error) {
	m := desktopManager(owner)
	if m == nil {
		return nil, errMenuOwner
	}
	return m.AppHandle().RemoveMenu()
}

func HideAppMenu(owner any) error {
	m := desktopManager(owner)
	if m == nil {
		return errMenuOwner
	}
	return m.AppHandle().HideMenu()
}

func ShowAppMenu(owner any) error {
	m := desktopManager(owner)
	if m == nil {
		return errMenuOwner
	}
	return m.AppHandle().ShowMenu()
}

// GetWindowMenu retains the window menu. It can differ from the app menu.
func GetWindowMenu(owner any) (*Menu, bool) {
	if w := desktopWindow(owner); w != nil {
		menu := w.Menu()
		return menu, menu != nil
	}
	return nil, false
}

// SetWindowMenu installs an existing native menu on a window and returns
// the previous menu. A nil menu removes the current one.
func SetWindowMenu(owner any, menu *Menu) (*Menu, error) {
	w := desktopWindow(owner)
	if w == nil {
		return nil, errors.New("menu: expected a desktop window")
	}
	if menu == nil {
		return w.RemoveMenu()
	}
	if menu.AppHandle() != w.AppHandle() {
		return nil, errors.New("menu: expected a menu of the same application")
	}
	return menu.SetAsWindowMenu(w)
}

// PopupMenu displays an existing Menu or Submenu in the given window.
// A nil position selects the cursor. A webview uses its current parent.
func PopupMenu(owner any, menu ContextMenu, at WindowPosition) error {
	w := desktopWindow(owner)
	if w == nil {
		return errors.New("menu: expected a desktop window")
	}
	if !contextMenuFor(menu, w.AppHandle()) {
		return errors.New("menu: expected a menu of the same application")
	}
	if at == nil {
		return menu.Popup(w)
	}
	return menu.PopupAt(w, at)
}

func contextMenuFor(menu ContextMenu, app *tauri.AppHandle) bool {
	switch v := menu.(type) {
	case *Menu:
		return v != nil && v.AppHandle() == app
	case *Submenu:
		return v != nil && v.AppHandle() == app
	}
	return false
}

// The JS menu plugin downcasts each entry to its concrete native type.
// Retain a separate owner for each registration and each successful Get.
func cloneMenuResource(v any) (resources.Resource, bool) {
	switch item := v.(type) {
	case *Menu:
		return cloneMenuHandle(item), true
	case *MenuItem:
		return cloneMenuHandle(item), true
	case *CheckMenuItem:
		return cloneMenuHandle(item), true
	case *IconMenuItem:
		return cloneMenuHandle(item), true
	case *PredefinedMenuItem:
		return cloneMenuHandle(item), true
	case *Submenu:
		return cloneMenuHandle(item), true
	}
	return nil, false
}

func cloneMenuHandle[T interface {
	resources.Resource
	comparable
	Clone() T
}](item T) resources.Resource {
	var zero T
	if v := item.Clone(); v != zero {
		return v
	}
	return nil
}

func isMenuResource(entry resources.Resource) bool {
	switch entry.(type) {
	case *Menu, tauri.IsMenuItem:
		return true
	}
	return false
}
