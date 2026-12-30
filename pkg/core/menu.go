package core

import "strings"

// AppMenu is a native Tauri menu for an app or an individual window.
// An empty ID requests an automatic ID. Default selects Menu::default.
type AppMenu struct {
	ID      string
	Items   []MenuItem
	Default bool
}

// ActivatedMenuItem is the borrowed native item passed to an item handler.
// Its lifetime ends when the callback returns. The concrete type is a
// *runtime.MenuItem, *runtime.CheckMenuItem or *runtime.IconMenuItem.
type ActivatedMenuItem interface {
	ID() string
	Text() (string, error)
	SetText(string) error
	IsEnabled() (bool, error)
	SetEnabled(bool) error
	SetAccelerator(*string) error
}

// MenuItemIcon selects an icon item or supplies an image for a submenu.
// An empty value creates an icon item with no image yet.
type MenuItemIcon struct {
	// Native names a Tauri NativeIcon such as "Folder".
	Native string
	// DefaultWindowIcon uses the app image instead of a native icon.
	DefaultWindowIcon bool
	// AllowMissing permits a nil default_window_icon().cloned() result.
	AllowMissing bool
}

// MenuItem defines a declarative, JSON-serializable application menu item or submenu.
type MenuItem struct {
	ID          string     `json:"id,omitempty"`
	Label       string     `json:"label,omitempty"`
	Accelerator string     `json:"accelerator,omitempty"` // e.g. "CmdOrCtrl+S", "Shift+Cmd+Z", "Alt+Cmd+I"
	Role        string     `json:"role,omitempty"`        // "about", "services", "hide", "hideOthers", "showAll", "quit", "undo", "redo", "cut", "copy", "paste", "selectAll", "minimize", "zoom", "close", "toggleFullscreen", "separator"
	Enabled     *bool      `json:"enabled,omitempty"`
	Checked     *bool      `json:"checked,omitempty"`
	Submenu     []MenuItem `json:"submenu,omitempty"`
	// Native callbacks and icon handles are separate from the JSON menu format.
	Icon    *MenuItemIcon                   `json:"-"`
	Handler func(ActivatedMenuItem, string) `json:"-"`
}

// IsEnabled reports whether the menu item is enabled. A nil Enabled pointer defaults to true.
func (m MenuItem) IsEnabled() bool {
	if m.Enabled == nil {
		return true
	}
	return *m.Enabled
}

// IsChecked reports whether a checkable menu item is checked. A nil Checked pointer defaults to false.
func (m MenuItem) IsChecked() bool {
	if m.Checked == nil {
		return false
	}
	return *m.Checked
}

// MenuBuilder provides a fluent API for constructing declarative application menus.
type MenuBuilder struct {
	items []MenuItem
}

// NewMenuBuilder creates an empty MenuBuilder.
func NewMenuBuilder() *MenuBuilder {
	return &MenuBuilder{}
}

// Submenu appends a submenu with the given label and child items.
func (b *MenuBuilder) Submenu(label string, items ...MenuItem) *MenuBuilder {
	cloned := make([]MenuItem, len(items))
	copy(cloned, items)
	b.items = append(b.items, MenuItem{
		Label:   label,
		Submenu: cloned,
	})
	return b
}

// Item appends a custom clickable menu item with an ID, label, and optional accelerator.
func (b *MenuBuilder) Item(id, label, accelerator string) *MenuBuilder {
	b.items = append(b.items, MenuItem{
		ID:          id,
		Label:       label,
		Accelerator: accelerator,
	})
	return b
}

// RoleItem appends a standard role-backed menu item (e.g., "about", "copy", "quit").
func (b *MenuBuilder) RoleItem(role, label, accelerator string) *MenuBuilder {
	b.items = append(b.items, MenuItem{
		Role:        role,
		Label:       label,
		Accelerator: accelerator,
	})
	return b
}

// Separator appends a menu separator item.
func (b *MenuBuilder) Separator() *MenuBuilder {
	b.items = append(b.items, MenuItem{
		Role: "separator",
	})
	return b
}

// Add appends pre-constructed MenuItem entries to the builder.
func (b *MenuBuilder) Add(items ...MenuItem) *MenuBuilder {
	b.items = append(b.items, items...)
	return b
}

// Build returns a copy of the constructed slice of MenuItem definitions.
func (b *MenuBuilder) Build() []MenuItem {
	out := make([]MenuItem, len(b.items))
	copy(out, b.items)
	return out
}

// DefaultMenu returns the menu that an application of Tauri without a menu of its own has on macOS:
// App, File, Edit, View, Window and Help. AppKit adds its own items to some of them.
func DefaultMenu(appName string) []MenuItem {
	name := strings.TrimSpace(appName)
	if name == "" {
		name = "Gouri"
	}

	return NewMenuBuilder().
		Submenu(name,
			MenuItem{Role: "about", Label: "About " + name},
			MenuItem{Role: "separator"},
			MenuItem{Role: "services", Label: "Services"},
			MenuItem{Role: "separator"},
			MenuItem{Role: "hide", Label: "Hide " + name, Accelerator: "Cmd+H"},
			MenuItem{Role: "hideOthers", Label: "Hide Others", Accelerator: "Alt+Cmd+H"},
			MenuItem{Role: "separator"},
			MenuItem{Role: "quit", Label: "Quit " + name, Accelerator: "Cmd+Q"},
		).
		Submenu("File",
			MenuItem{Role: "close", Label: "Close Window", Accelerator: "Cmd+W"},
		).
		Submenu("Edit",
			MenuItem{Role: "undo", Label: "Undo", Accelerator: "Cmd+Z"},
			MenuItem{Role: "redo", Label: "Redo", Accelerator: "Shift+Cmd+Z"},
			MenuItem{Role: "separator"},
			MenuItem{Role: "cut", Label: "Cut", Accelerator: "Cmd+X"},
			MenuItem{Role: "copy", Label: "Copy", Accelerator: "Cmd+C"},
			MenuItem{Role: "paste", Label: "Paste", Accelerator: "Cmd+V"},
			MenuItem{Role: "selectAll", Label: "Select All", Accelerator: "Cmd+A"},
		).
		Submenu("View",
			MenuItem{Role: "toggleFullscreen", Label: "Toggle Full Screen"},
		).
		Submenu("Window",
			MenuItem{Role: "minimize", Label: "Minimize", Accelerator: "Cmd+M"},
			MenuItem{Role: "zoom", Label: "Zoom"},
			MenuItem{Role: "separator"},
			MenuItem{Role: "close", Label: "Close Window", Accelerator: "Cmd+W"},
		).
		Submenu("Help").
		Build()
}
