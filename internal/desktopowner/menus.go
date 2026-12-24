package desktopowner

import "sync/atomic"

// A menu can be made before there is an application, so pkg/plugin/menu looks its backend up when it
// needs it. It cannot import the adapter, which imports it.
var menus atomic.Pointer[any]

// SetMenus stores the menu backend of the application that owns the process.
func SetMenus(backend any) { menus.Store(&backend) }

// Menus returns what SetMenus stored last, or nil.
func Menus() any {
	if b := menus.Load(); b != nil {
		return *b
	}
	return nil
}
