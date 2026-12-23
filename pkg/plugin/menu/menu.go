// Package menu implements Gouri's native desktop menu plugin with Tauri v2
// compatible APIs, Zero-Cgo macOS/Windows/Linux backends, and plugin:menu|* IPC commands.
package menu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

const (
	// PluginName is the identifier of the menu plugin.
	PluginName = "menu"

	// EventMenuEvent is emitted onto core.App whenever a native menu item is activated.
	EventMenuEvent = "tauri://menu-event"

	// Standard Tauri v2 menu IPC commands.
	CmdNew             = "plugin:menu|new"
	CmdAppend          = "plugin:menu|append"
	CmdPrepend         = "plugin:menu|prepend"
	CmdInsert          = "plugin:menu|insert"
	CmdRemove          = "plugin:menu|remove"
	CmdRemoveAt        = "plugin:menu|remove_at"
	CmdItems           = "plugin:menu|items"
	CmdGet             = "plugin:menu|get"
	CmdPopup           = "plugin:menu|popup"
	CmdSetAsAppMenu    = "plugin:menu|set_as_app_menu"
	CmdSetAsWindowMenu = "plugin:menu|set_as_window_menu"
	CmdText            = "plugin:menu|text"
	CmdSetText         = "plugin:menu|set_text"
	CmdIsEnabled       = "plugin:menu|is_enabled"
	CmdSetEnabled      = "plugin:menu|set_enabled"
	CmdIsChecked       = "plugin:menu|is_checked"
	CmdSetChecked      = "plugin:menu|set_checked"
	// CmdSetAsWindowsMenuForNSApp makes a Submenu the macOS Window menu (NSApp.windowsMenu).
	CmdSetAsWindowsMenuForNSApp = "plugin:menu|set_as_windows_menu_for_nsapp"
	// CmdSetAsHelpMenuForNSApp makes a Submenu the macOS Help menu (NSApp.helpMenu).
	CmdSetAsHelpMenuForNSApp = "plugin:menu|set_as_help_menu_for_nsapp"
)

// ItemKind identifies the concrete kind of a menu or menu entry.
type ItemKind string

const (
	KindMenu       ItemKind = "Menu"
	KindSubmenu    ItemKind = "Submenu"
	KindMenuItem   ItemKind = "MenuItem"
	KindCheck      ItemKind = "Check"
	KindIcon       ItemKind = "Icon"
	KindPredefined ItemKind = "Predefined"
)

// PredefinedKind identifies a standard OS-provided menu item role.
type PredefinedKind string

const (
	PredefinedSeparator   PredefinedKind = "Separator"
	PredefinedQuit        PredefinedKind = "Quit"
	PredefinedCopy        PredefinedKind = "Copy"
	PredefinedCut         PredefinedKind = "Cut"
	PredefinedPaste       PredefinedKind = "Paste"
	PredefinedSelectAll   PredefinedKind = "SelectAll"
	PredefinedUndo        PredefinedKind = "Undo"
	PredefinedRedo        PredefinedKind = "Redo"
	PredefinedMinimize    PredefinedKind = "Minimize"
	PredefinedMaximize    PredefinedKind = "Maximize"
	PredefinedCloseWindow PredefinedKind = "CloseWindow"
	PredefinedHide        PredefinedKind = "Hide"
	PredefinedHideOthers  PredefinedKind = "HideOthers"
	PredefinedShowAll     PredefinedKind = "ShowAll"
	PredefinedAbout       PredefinedKind = "About"
	PredefinedFullscreen  PredefinedKind = "Fullscreen"
	// PredefinedServices is the macOS Services submenu, populated by the system.
	PredefinedServices PredefinedKind = "Services"
	// PredefinedBringAllToFront is the macOS "Bring All to Front" (arrangeInFront:) item.
	PredefinedBringAllToFront PredefinedKind = "BringAllToFront"
)

// Event describes a menu item activation event.
type Event struct {
	ID      string `json:"id"`
	Checked *bool  `json:"checked,omitempty"`
}

// EventHandler is invoked when a menu item is clicked.
type EventHandler func(ev Event)

// PopupPosition specifies where a context menu opens, relative to the top-left corner
// of the target window's content area (Tauri's menu.popup(at) semantics).
type PopupPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	// Physical reports that X/Y are physical pixels rather than logical points.
	Physical bool `json:"-"`
}

// UnmarshalJSON accepts the flat {x, y, type?} shape sent by the compat layer as well as
// Tauri's tagged {"Logical": {x, y}} / {"Physical": {x, y}} Position enum.
func (p *PopupPosition) UnmarshalJSON(data []byte) error {
	var raw struct {
		X       *float64 `json:"x"`
		Y       *float64 `json:"y"`
		Type    string   `json:"type"`
		Logical *struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
		} `json:"Logical"`
		Physical *struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
		} `json:"Physical"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch {
	case raw.Logical != nil:
		*p = PopupPosition{X: raw.Logical.X, Y: raw.Logical.Y}
	case raw.Physical != nil:
		*p = PopupPosition{X: raw.Physical.X, Y: raw.Physical.Y, Physical: true}
	case raw.X != nil && raw.Y != nil:
		*p = PopupPosition{X: *raw.X, Y: *raw.Y, Physical: strings.EqualFold(raw.Type, "Physical")}
	default:
		return fmt.Errorf("popup position must contain x and y")
	}
	return nil
}

// Backend abstracts OS-native menu creation, presentation, and live updates.
type Backend interface {
	SyncMenu(m *Menu) (uintptr, error)
	SetAsAppMenu(m *Menu) error
	SetAsWindowMenu(m *Menu, windowLabel string) error
	Popup(m *Menu, windowLabel string, pos *PopupPosition) error
	UpdateItem(item Item) error
	DestroyMenu(handle uintptr) error
}

// NSAppMenuRole names a submenu role AppKit tracks on NSApplication.
type NSAppMenuRole string

const (
	// NSAppWindowsMenu is NSApplication.windowsMenu (AppKit lists open windows in it).
	NSAppWindowsMenu NSAppMenuRole = "windows"
	// NSAppHelpMenu is NSApplication.helpMenu (AppKit adds the Help search field to it).
	NSAppHelpMenu NSAppMenuRole = "help"
)

// NSAppSubmenuBackend is implemented by backends that can assign a submenu an
// NSApplication role (macOS). Elsewhere the Tauri commands have no effect, as upstream.
type NSAppSubmenuBackend interface {
	SetSubmenuNSAppRole(owner *Menu, sub *Submenu, role NSAppMenuRole) error
}

// Item is implemented by all menu entries (MenuItem, CheckMenuItem, PredefinedMenuItem, Submenu).
type Item interface {
	ID() string
	RID() uint64
	Kind() ItemKind
	Text() string
	SetText(text string) error
	IsEnabled() bool
	SetEnabled(enabled bool) error
	Accelerator() string
	setOwner(m *Menu)
	ownerMenu() *Menu
}

var nextRID atomic.Uint64

func allocRID() uint64 {
	return nextRID.Add(1)
}

func defaultID(prefix string, rid uint64) string {
	return prefix + "-" + strconv.FormatUint(rid, 10)
}

// MenuItemOptions configures a MenuItem.
type MenuItemOptions struct {
	ID          string `json:"id,omitempty"`
	Text        string `json:"text"`
	Enabled     *bool  `json:"enabled,omitempty"`
	Accelerator string `json:"accelerator,omitempty"`
}

// MenuItem represents a standard clickable menu item (or an Icon menu item when
// kind is KindIcon, keeping native backends working until icon rendering lands).
type MenuItem struct {
	mu          sync.RWMutex
	rid         uint64
	id          string
	kind        ItemKind
	text        string
	enabled     bool
	accelerator string
	owner       *Menu
}

// NewMenuItem creates a clickable MenuItem.
func NewMenuItem(opts MenuItemOptions) *MenuItem {
	rid := allocRID()
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID("item", rid)
	}
	enabled := true
	if opts.Enabled != nil {
		enabled = *opts.Enabled
	}
	return &MenuItem{
		rid:         rid,
		id:          id,
		kind:        KindMenuItem,
		text:        opts.Text,
		enabled:     enabled,
		accelerator: strings.TrimSpace(opts.Accelerator),
	}
}

func (i *MenuItem) ID() string  { return i.id }
func (i *MenuItem) RID() uint64 { return i.rid }
func (i *MenuItem) Kind() ItemKind {
	if i.kind != "" {
		return i.kind
	}
	return KindMenuItem
}

func (i *MenuItem) Text() string {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.text
}

func (i *MenuItem) SetText(text string) error {
	i.mu.Lock()
	i.text = text
	owner := i.owner
	i.mu.Unlock()
	if owner != nil {
		return owner.notifyItemUpdated(i)
	}
	return nil
}

func (i *MenuItem) IsEnabled() bool {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.enabled
}

func (i *MenuItem) SetEnabled(enabled bool) error {
	i.mu.Lock()
	i.enabled = enabled
	owner := i.owner
	i.mu.Unlock()
	if owner != nil {
		return owner.notifyItemUpdated(i)
	}
	return nil
}

func (i *MenuItem) Accelerator() string {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.accelerator
}

func (i *MenuItem) setOwner(m *Menu) {
	i.mu.Lock()
	i.owner = m
	i.mu.Unlock()
}

func (i *MenuItem) ownerMenu() *Menu {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.owner
}

// CheckMenuItemOptions configures a CheckMenuItem.
type CheckMenuItemOptions struct {
	ID          string `json:"id,omitempty"`
	Text        string `json:"text"`
	Enabled     *bool  `json:"enabled,omitempty"`
	Checked     bool   `json:"checked,omitempty"`
	Accelerator string `json:"accelerator,omitempty"`
}

// CheckMenuItem represents a toggleable checkbox menu item.
type CheckMenuItem struct {
	mu          sync.RWMutex
	rid         uint64
	id          string
	text        string
	enabled     bool
	checked     bool
	accelerator string
	owner       *Menu
}

// NewCheckMenuItem creates a CheckMenuItem.
func NewCheckMenuItem(opts CheckMenuItemOptions) *CheckMenuItem {
	rid := allocRID()
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID("check", rid)
	}
	enabled := true
	if opts.Enabled != nil {
		enabled = *opts.Enabled
	}
	return &CheckMenuItem{
		rid:         rid,
		id:          id,
		text:        opts.Text,
		enabled:     enabled,
		checked:     opts.Checked,
		accelerator: strings.TrimSpace(opts.Accelerator),
	}
}

func (c *CheckMenuItem) ID() string     { return c.id }
func (c *CheckMenuItem) RID() uint64    { return c.rid }
func (c *CheckMenuItem) Kind() ItemKind { return KindCheck }

func (c *CheckMenuItem) Text() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.text
}

func (c *CheckMenuItem) SetText(text string) error {
	c.mu.Lock()
	c.text = text
	owner := c.owner
	c.mu.Unlock()
	if owner != nil {
		return owner.notifyItemUpdated(c)
	}
	return nil
}

func (c *CheckMenuItem) IsEnabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.enabled
}

func (c *CheckMenuItem) SetEnabled(enabled bool) error {
	c.mu.Lock()
	c.enabled = enabled
	owner := c.owner
	c.mu.Unlock()
	if owner != nil {
		return owner.notifyItemUpdated(c)
	}
	return nil
}

func (c *CheckMenuItem) IsChecked() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.checked
}

func (c *CheckMenuItem) SetChecked(checked bool) error {
	c.mu.Lock()
	c.checked = checked
	owner := c.owner
	c.mu.Unlock()
	if owner != nil {
		return owner.notifyItemUpdated(c)
	}
	return nil
}

func (c *CheckMenuItem) Toggle() bool {
	c.mu.Lock()
	c.checked = !c.checked
	next := c.checked
	owner := c.owner
	c.mu.Unlock()
	if owner != nil {
		_ = owner.notifyItemUpdated(c)
	}
	return next
}

func (c *CheckMenuItem) Accelerator() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.accelerator
}

func (c *CheckMenuItem) setOwner(m *Menu) {
	c.mu.Lock()
	c.owner = m
	c.mu.Unlock()
}

func (c *CheckMenuItem) ownerMenu() *Menu {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.owner
}

// PredefinedMenuItem represents a standard OS-defined menu item or separator.
type PredefinedMenuItem struct {
	mu         sync.RWMutex
	rid        uint64
	id         string
	predefined PredefinedKind
	text       string
	enabled    bool
	owner      *Menu
}

// NewPredefinedMenuItem constructs a PredefinedMenuItem for kind with optional custom text.
func NewPredefinedMenuItem(kind PredefinedKind, text string) *PredefinedMenuItem {
	rid := allocRID()
	norm := normalizePredefinedKind(string(kind))
	if norm == "" {
		norm = PredefinedSeparator
	}
	label := text
	if label == "" {
		label = defaultPredefinedText(norm)
	}
	return &PredefinedMenuItem{
		rid:        rid,
		id:         defaultID("predefined", rid),
		predefined: norm,
		text:       label,
		enabled:    true,
	}
}

// Convenience constructors for all standard predefined menu items.
func Separator() *PredefinedMenuItem        { return NewPredefinedMenuItem(PredefinedSeparator, "") }
func Quit(text string) *PredefinedMenuItem  { return NewPredefinedMenuItem(PredefinedQuit, text) }
func Copy(text string) *PredefinedMenuItem  { return NewPredefinedMenuItem(PredefinedCopy, text) }
func Cut(text string) *PredefinedMenuItem   { return NewPredefinedMenuItem(PredefinedCut, text) }
func Paste(text string) *PredefinedMenuItem { return NewPredefinedMenuItem(PredefinedPaste, text) }
func SelectAll(text string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(PredefinedSelectAll, text)
}
func Undo(text string) *PredefinedMenuItem { return NewPredefinedMenuItem(PredefinedUndo, text) }
func Redo(text string) *PredefinedMenuItem { return NewPredefinedMenuItem(PredefinedRedo, text) }
func Minimize(text string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(PredefinedMinimize, text)
}
func Maximize(text string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(PredefinedMaximize, text)
}
func CloseWindow(text string) *PredefinedMenuItem {
	return NewPredefinedMenuItem(PredefinedCloseWindow, text)
}
func Hide(text string) *PredefinedMenuItem  { return NewPredefinedMenuItem(PredefinedHide, text) }
func About(text string) *PredefinedMenuItem { return NewPredefinedMenuItem(PredefinedAbout, text) }

func (p *PredefinedMenuItem) ID() string                 { return p.id }
func (p *PredefinedMenuItem) RID() uint64                { return p.rid }
func (p *PredefinedMenuItem) Kind() ItemKind             { return KindPredefined }
func (p *PredefinedMenuItem) Predefined() PredefinedKind { return p.predefined }
func (p *PredefinedMenuItem) Accelerator() string        { return defaultPredefinedAccelerator(p.predefined) }

func (p *PredefinedMenuItem) Text() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.text
}

func (p *PredefinedMenuItem) SetText(text string) error {
	p.mu.Lock()
	p.text = text
	owner := p.owner
	p.mu.Unlock()
	if owner != nil {
		return owner.notifyItemUpdated(p)
	}
	return nil
}

func (p *PredefinedMenuItem) IsEnabled() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.enabled
}

func (p *PredefinedMenuItem) SetEnabled(enabled bool) error {
	p.mu.Lock()
	p.enabled = enabled
	owner := p.owner
	p.mu.Unlock()
	if owner != nil {
		return owner.notifyItemUpdated(p)
	}
	return nil
}

func (p *PredefinedMenuItem) setOwner(m *Menu) {
	p.mu.Lock()
	p.owner = m
	p.mu.Unlock()
}

func (p *PredefinedMenuItem) ownerMenu() *Menu {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.owner
}

// SubmenuOptions configures a Submenu.
type SubmenuOptions struct {
	ID      string
	Text    string
	Enabled *bool
	Items   []Item
}

// Submenu represents a nested menu containing child items.
type Submenu struct {
	mu      sync.RWMutex
	rid     uint64
	id      string
	text    string
	enabled bool
	items   []Item
	owner   *Menu
}

// NewSubmenu creates a Submenu with optional child items.
func NewSubmenu(opts SubmenuOptions) *Submenu {
	rid := allocRID()
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID("submenu", rid)
	}
	enabled := true
	if opts.Enabled != nil {
		enabled = *opts.Enabled
	}
	s := &Submenu{
		rid:     rid,
		id:      id,
		text:    opts.Text,
		enabled: enabled,
	}
	if len(opts.Items) > 0 {
		s.items = append([]Item(nil), opts.Items...)
	}
	return s
}

func (s *Submenu) ID() string          { return s.id }
func (s *Submenu) RID() uint64         { return s.rid }
func (s *Submenu) Kind() ItemKind      { return KindSubmenu }
func (s *Submenu) Accelerator() string { return "" }

func (s *Submenu) Text() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.text
}

func (s *Submenu) SetText(text string) error {
	s.mu.Lock()
	s.text = text
	owner := s.owner
	s.mu.Unlock()
	if owner != nil {
		return owner.notifyItemUpdated(s)
	}
	return nil
}

func (s *Submenu) IsEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.enabled
}

func (s *Submenu) SetEnabled(enabled bool) error {
	s.mu.Lock()
	s.enabled = enabled
	owner := s.owner
	s.mu.Unlock()
	if owner != nil {
		return owner.notifyItemUpdated(s)
	}
	return nil
}

func (s *Submenu) setOwner(m *Menu) {
	s.mu.Lock()
	s.owner = m
	children := append([]Item(nil), s.items...)
	s.mu.Unlock()
	for _, child := range children {
		if child != nil {
			child.setOwner(m)
		}
	}
}

func (s *Submenu) ownerMenu() *Menu {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.owner
}

// Append appends one or more items to the end of the submenu.
func (s *Submenu) Append(items ...Item) error {
	s.mu.Lock()
	owner := s.owner
	for _, it := range items {
		if it != nil {
			s.items = append(s.items, it)
		}
	}
	s.mu.Unlock()
	for _, it := range items {
		if it != nil && owner != nil {
			it.setOwner(owner)
		}
	}
	if owner != nil {
		return owner.syncNative()
	}
	return nil
}

// Prepend inserts one or more items at the beginning of the submenu.
func (s *Submenu) Prepend(items ...Item) error {
	return s.Insert(0, items...)
}

// Insert inserts one or more items at position in the submenu.
func (s *Submenu) Insert(position int, items ...Item) error {
	filtered := make([]Item, 0, len(items))
	for _, it := range items {
		if it != nil {
			filtered = append(filtered, it)
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	s.mu.Lock()
	owner := s.owner
	if position < 0 {
		position = 0
	}
	if position > len(s.items) {
		position = len(s.items)
	}
	next := make([]Item, 0, len(s.items)+len(filtered))
	next = append(next, s.items[:position]...)
	next = append(next, filtered...)
	next = append(next, s.items[position:]...)
	s.items = next
	s.mu.Unlock()
	for _, it := range filtered {
		if owner != nil {
			it.setOwner(owner)
		}
	}
	if owner != nil {
		return owner.syncNative()
	}
	return nil
}

// Remove removes an item matching target (by RID or ID) from the submenu.
func (s *Submenu) Remove(target Item) error {
	if target == nil {
		return fmt.Errorf("%s: remove target must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return s.RemoveByRIDOrID(target.RID(), target.ID())
}

// RemoveByRIDOrID removes a direct child matching rid (if > 0) or id.
func (s *Submenu) RemoveByRIDOrID(rid uint64, id string) error {
	s.mu.Lock()
	owner := s.owner
	idx := -1
	for i, it := range s.items {
		if (rid != 0 && it.RID() == rid) || (id != "" && it.ID() == id) {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return fmt.Errorf("%s: menu item not found", plugin.ErrCodeNotFound)
	}
	removed := s.items[idx]
	s.items = append(s.items[:idx], s.items[idx+1:]...)
	s.mu.Unlock()
	removed.setOwner(nil)
	if owner != nil {
		return owner.syncNative()
	}
	return nil
}

// RemoveAt removes the direct child item at position and returns it (or nil if out of range).
func (s *Submenu) RemoveAt(position int) (Item, error) {
	s.mu.Lock()
	if position < 0 || position >= len(s.items) {
		s.mu.Unlock()
		return nil, nil
	}
	owner := s.owner
	removed := s.items[position]
	s.items = append(s.items[:position], s.items[position+1:]...)
	s.mu.Unlock()
	removed.setOwner(nil)
	if owner != nil {
		if err := owner.syncNative(); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

// Items returns a snapshot copy of direct child items.
func (s *Submenu) Items() []Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Item(nil), s.items...)
}

// Get searches the submenu recursively for an item with the given ID.
func (s *Submenu) Get(id string) Item {
	s.mu.RLock()
	children := append([]Item(nil), s.items...)
	s.mu.RUnlock()
	for _, it := range children {
		if it.ID() == id {
			return it
		}
		if sub, ok := it.(*Submenu); ok {
			if found := sub.Get(id); found != nil {
				return found
			}
		}
	}
	return nil
}

// MenuOptions configures a top-level Menu.
type MenuOptions struct {
	ID      string
	Items   []Item
	Backend Backend
}

// Menu represents a top-level application, window, context, or tray menu.
type Menu struct {
	mu           sync.RWMutex
	rid          uint64
	id           string
	items        []Item
	backend      Backend
	nativeHandle uintptr
	handlers     []EventHandler
	onEmit       func(Event)
}

// New creates a new Menu configured with opts.
func New(opts ...MenuOptions) *Menu {
	var cfg MenuOptions
	if len(opts) > 0 {
		cfg = opts[0]
	}
	rid := allocRID()
	id := strings.TrimSpace(cfg.ID)
	if id == "" {
		id = defaultID("menu", rid)
	}
	b := cfg.Backend
	if b == nil {
		b = defaultBackend()
	}
	m := &Menu{
		rid:     rid,
		id:      id,
		backend: b,
	}
	if len(cfg.Items) > 0 {
		for _, it := range cfg.Items {
			if it != nil {
				it.setOwner(m)
				m.items = append(m.items, it)
			}
		}
	}
	return m
}

// ID returns the menu identifier.
func (m *Menu) ID() string { return m.id }

// RID returns the unique resource identifier for IPC calls.
func (m *Menu) RID() uint64 { return m.rid }

// Kind returns KindMenu.
func (m *Menu) Kind() ItemKind { return KindMenu }

// OnEvent registers a Go callback invoked whenever any item inside this menu is clicked.
func (m *Menu) OnEvent(cb EventHandler) {
	if cb == nil {
		return
	}
	m.mu.Lock()
	m.handlers = append(m.handlers, cb)
	m.mu.Unlock()
}

// Append appends one or more items to the end of the menu.
func (m *Menu) Append(items ...Item) error {
	m.mu.Lock()
	for _, it := range items {
		if it != nil {
			m.items = append(m.items, it)
		}
	}
	m.mu.Unlock()
	for _, it := range items {
		if it != nil {
			it.setOwner(m)
		}
	}
	return m.syncNativeIfBuilt()
}

// Prepend inserts one or more items at the beginning of the menu.
func (m *Menu) Prepend(items ...Item) error {
	return m.Insert(0, items...)
}

// Insert inserts one or more items at position in the menu.
func (m *Menu) Insert(position int, items ...Item) error {
	filtered := make([]Item, 0, len(items))
	for _, it := range items {
		if it != nil {
			filtered = append(filtered, it)
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	m.mu.Lock()
	if position < 0 {
		position = 0
	}
	if position > len(m.items) {
		position = len(m.items)
	}
	next := make([]Item, 0, len(m.items)+len(filtered))
	next = append(next, m.items[:position]...)
	next = append(next, filtered...)
	next = append(next, m.items[position:]...)
	m.items = next
	m.mu.Unlock()
	for _, it := range filtered {
		it.setOwner(m)
	}
	return m.syncNativeIfBuilt()
}

// Remove removes an item matching target (by RID or ID) from the menu.
func (m *Menu) Remove(target Item) error {
	if target == nil {
		return fmt.Errorf("%s: remove target must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return m.RemoveByRIDOrID(target.RID(), target.ID())
}

// RemoveByRIDOrID removes a direct child item matching rid (if > 0) or id.
func (m *Menu) RemoveByRIDOrID(rid uint64, id string) error {
	m.mu.Lock()
	idx := -1
	for i, it := range m.items {
		if (rid != 0 && it.RID() == rid) || (id != "" && it.ID() == id) {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return fmt.Errorf("%s: menu item not found", plugin.ErrCodeNotFound)
	}
	removed := m.items[idx]
	m.items = append(m.items[:idx], m.items[idx+1:]...)
	m.mu.Unlock()
	removed.setOwner(nil)
	return m.syncNativeIfBuilt()
}

// RemoveAt removes the top-level item at position and returns it (or nil if out of range).
func (m *Menu) RemoveAt(position int) (Item, error) {
	m.mu.Lock()
	if position < 0 || position >= len(m.items) {
		m.mu.Unlock()
		return nil, nil
	}
	removed := m.items[position]
	m.items = append(m.items[:position], m.items[position+1:]...)
	m.mu.Unlock()
	removed.setOwner(nil)
	if err := m.syncNativeIfBuilt(); err != nil {
		return removed, err
	}
	return removed, nil
}

// Items returns a snapshot of the menu's top-level items.
func (m *Menu) Items() []Item {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]Item(nil), m.items...)
}

// Get searches the menu tree recursively for an item with the given ID.
func (m *Menu) Get(id string) Item {
	m.mu.RLock()
	children := append([]Item(nil), m.items...)
	m.mu.RUnlock()
	for _, it := range children {
		if it.ID() == id {
			return it
		}
		if sub, ok := it.(*Submenu); ok {
			if found := sub.Get(id); found != nil {
				return found
			}
		}
	}
	return nil
}

// FindByRID searches the menu tree recursively for an item with the given RID.
func (m *Menu) FindByRID(rid uint64) Item {
	m.mu.RLock()
	children := append([]Item(nil), m.items...)
	m.mu.RUnlock()
	var walk func([]Item) Item
	walk = func(list []Item) Item {
		for _, it := range list {
			if it.RID() == rid {
				return it
			}
			if sub, ok := it.(*Submenu); ok {
				if found := walk(sub.Items()); found != nil {
					return found
				}
			}
		}
		return nil
	}
	return walk(children)
}

// NativeHandle builds (if needed) and returns the OS-native handle (NSMenu on macOS,
// HMENU on Windows, or opaque handle on Linux) for embedding in status bar/tray items.
func (m *Menu) NativeHandle() (uintptr, error) {
	if err := m.syncNative(); err != nil {
		return 0, err
	}
	m.mu.RLock()
	h := m.nativeHandle
	m.mu.RUnlock()
	return h, nil
}

// Popup displays this menu as a native context popup at the current cursor location.
func (m *Menu) Popup() error {
	return m.PopupAt("", nil)
}

// PopupAt displays this menu as a native context popup for windowLabel at optional pos.
func (m *Menu) PopupAt(windowLabel string, pos *PopupPosition) error {
	if err := m.syncNative(); err != nil {
		return err
	}
	m.mu.RLock()
	b := m.backend
	m.mu.RUnlock()
	if b == nil {
		return fmt.Errorf("%s: menu backend not configured", plugin.ErrCodeUnsupported)
	}
	return b.Popup(m, windowLabel, pos)
}

// SetAsAppMenu installs this menu as the native application menu bar.
func (m *Menu) SetAsAppMenu() error {
	if err := m.syncNative(); err != nil {
		return err
	}
	m.mu.RLock()
	b := m.backend
	m.mu.RUnlock()
	if b == nil {
		return fmt.Errorf("%s: menu backend not configured", plugin.ErrCodeUnsupported)
	}
	return b.SetAsAppMenu(m)
}

// SetAsWindowMenu attaches this menu to the specified window (on Windows/Linux; falls back to app menu on macOS).
func (m *Menu) SetAsWindowMenu(windowLabel string) error {
	if err := m.syncNative(); err != nil {
		return err
	}
	m.mu.RLock()
	b := m.backend
	m.mu.RUnlock()
	if b == nil {
		return fmt.Errorf("%s: menu backend not configured", plugin.ErrCodeUnsupported)
	}
	return b.SetAsWindowMenu(m, windowLabel)
}

// Destroy releases any OS-native resources owned by this menu.
func (m *Menu) Destroy() error {
	m.mu.Lock()
	h := m.nativeHandle
	b := m.backend
	m.nativeHandle = 0
	m.mu.Unlock()
	if h != 0 && b != nil {
		return b.DestroyMenu(h)
	}
	return nil
}

// DispatchClick routes a native or programmatic item click into CheckMenuItem toggling,
// registered OnEvent handlers, and IPC event emission.
func (m *Menu) DispatchClick(itemID string) {
	if strings.TrimSpace(itemID) == "" {
		return
	}
	ev := Event{ID: itemID}
	if found := m.Get(itemID); found != nil {
		if !found.IsEnabled() {
			return
		}
		if chk, ok := found.(*CheckMenuItem); ok {
			next := chk.Toggle()
			ev.Checked = &next
		}
	}

	m.mu.RLock()
	handlers := append([]EventHandler(nil), m.handlers...)
	onEmit := m.onEmit
	m.mu.RUnlock()

	for _, h := range handlers {
		invokeEventHandlerSafe(h, ev)
	}
	if onEmit != nil {
		onEmit(ev)
	}
}

func (m *Menu) syncNative() error {
	m.mu.RLock()
	b := m.backend
	m.mu.RUnlock()
	if b == nil {
		return nil
	}
	h, err := b.SyncMenu(m)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.nativeHandle = h
	m.mu.Unlock()
	return nil
}

func (m *Menu) syncNativeIfBuilt() error {
	m.mu.RLock()
	built := m.nativeHandle != 0
	m.mu.RUnlock()
	if !built {
		return nil
	}
	return m.syncNative()
}

func (m *Menu) notifyItemUpdated(item Item) error {
	m.mu.RLock()
	b := m.backend
	built := m.nativeHandle != 0
	m.mu.RUnlock()
	if !built || b == nil {
		return nil
	}
	return b.UpdateItem(item)
}

func invokeEventHandlerSafe(fn EventHandler, ev Event) {
	if fn == nil {
		return
	}
	defer func() {
		_ = recover()
	}()
	fn(ev)
}

// Option configures a menu Plugin instance.
type Option func(*Plugin)

// WithBackend injects a custom Backend implementation (useful for tests).
func WithBackend(backend Backend) Option {
	return func(p *Plugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// WithOnEvent registers a global menu event handler on the Plugin.
func WithOnEvent(fn EventHandler) Option {
	return func(p *Plugin) {
		if fn != nil {
			p.handlers = append(p.handlers, fn)
		}
	}
}

// Plugin manages menu resources and exposes plugin:menu|* IPC commands.
type Plugin struct {
	mu       sync.RWMutex
	app      core.App
	backend  Backend
	handlers []EventHandler
	// menus and byID are for Go code: MenuByRID and MenuByID. A page only reaches
	// what is in the resource table of its web view.
	menus map[uint64]*Menu
	byID  map[string]uint64
	// noWebview is the table for commands that come from no web view.
	noWebview ipc.ResourceTable
	// channels are upstream's MenuChannels: who to tell that the item with this
	// id was chosen. A later item with the same id takes the entry over.
	channels map[string]*ipc.ChannelEmitter
}

// NewPlugin creates a new menu Plugin configured with opts.
func NewPlugin(opts ...Option) *Plugin {
	p := &Plugin{
		backend: defaultBackend(),
		menus:   make(map[uint64]*Menu),
		byID:    make(map[string]uint64),

		channels: make(map[string]*ipc.ChannelEmitter),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns "menu".
func (p *Plugin) Name() string {
	return PluginName
}

// Register attaches app and binds all plugin:menu|* commands onto app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:menu|* commands onto r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return p.registerOn(r)
}

// SetApp attaches a core.App used to emit EventMenuEvent ("tauri://menu-event").
func (p *Plugin) SetApp(app core.App) {
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
}

// OnEvent registers a global callback for all menus managed by this Plugin.
func (p *Plugin) OnEvent(fn EventHandler) {
	if fn == nil {
		return
	}
	p.mu.Lock()
	p.handlers = append(p.handlers, fn)
	p.mu.Unlock()
}

// MenuByRID looks up a managed Menu by its numeric RID.
func (p *Plugin) MenuByRID(rid uint64) (*Menu, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	m, ok := p.menus[rid]
	return m, ok
}

// MenuByID looks up a managed Menu by its string ID.
func (p *Plugin) MenuByID(id string) (*Menu, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	rid, ok := p.byID[id]
	if !ok {
		return nil, false
	}
	m, ok := p.menus[rid]
	return m, ok
}

// RegisterMenu makes the plugin report the clicks of a Menu that Go code created and
// lets Go code find it with MenuByRID and MenuByID. Pages do not see it.
func (p *Plugin) RegisterMenu(m *Menu) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.onEmit = p.emitMenuEvent
	m.mu.Unlock()

	p.mu.Lock()
	p.menus[m.RID()] = m
	p.byID[m.ID()] = m.RID()
	p.mu.Unlock()
}

type resource interface {
	ID() string
	RID() uint64
	Kind() ItemKind
}

// table is Webview::resources_table of the web view that called.
func (p *Plugin) table(ctx context.Context) *ipc.ResourceTable {
	if t := ipc.CallerResources(ctx); t != nil {
		return t
	}
	return &p.noWebview
}

// addResource is make_item_resource!: res becomes a new resource of the web view.
func (p *Plugin) addResource(ctx context.Context, res resource) []any {
	rid := allocRID()
	p.table(ctx).Set(rid, res)
	return []any{rid, res.ID(), string(res.Kind())}
}

// resource returns what the web view knows under rid, if that is of this kind.
func (p *Plugin) resource(ctx context.Context, rid uint64, kind ItemKind) (resource, error) {
	res, ok := p.table(ctx).Get(rid).(resource)
	if !ok || res.Kind() != kind {
		return nil, fmt.Errorf("%s: The resource id %d is invalid.", plugin.ErrCodeNotFound, rid) //nolint:staticcheck // upstream text
	}
	return res, nil
}

var errUnexpectedKind = fmt.Errorf("%s: Unexpected menu kind", plugin.ErrCodeInvalidArgs)

// container returns the Menu or the Submenu a command is about.
func (p *Plugin) container(ctx context.Context, rid uint64, kind ItemKind) (*Menu, *Submenu, error) {
	if kind != KindMenu && kind != KindSubmenu {
		return nil, nil, errUnexpectedKind
	}
	res, err := p.resource(ctx, rid, kind)
	if err != nil {
		return nil, nil, err
	}
	m, _ := res.(*Menu)
	sub, _ := res.(*Submenu)
	return m, sub, nil
}

// item is do_menu_item!: every kind but Menu, and but those a command does not know.
func (p *Plugin) item(ctx context.Context, rid uint64, kind ItemKind, not ...ItemKind) (Item, error) {
	if kind == "" || kind == KindMenu || slices.Contains(not, kind) {
		return nil, errUnexpectedKind
	}
	res, err := p.resource(ctx, rid, kind)
	if err != nil {
		return nil, err
	}
	return res.(Item), nil
}

// MenuFromPage returns the Menu a page passes to a command of another plugin.
func (p *Plugin) MenuFromPage(ctx context.Context, rid uint64, kind ItemKind) (*Menu, error) {
	m, _, err := p.container(ctx, rid, kind)
	if err == nil && m == nil {
		err = fmt.Errorf("%s: a Submenu cannot be used here", plugin.ErrCodeUnsupported)
	}
	return m, err
}

// UnmarshalJSON takes the names of upstream's ItemKind and no others.
func (k *ItemKind) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	switch kind := ItemKind(s); kind {
	case KindMenu, KindMenuItem, KindPredefined, KindSubmenu, KindCheck, KindIcon:
		*k = kind
		return nil
	}
	return fmt.Errorf("unknown variant `%s`, expected one of `Menu`, `MenuItem`, `Predefined`, `Submenu`, `Check`, `Icon`", s)
}

// itemRef is the (ResourceId, ItemKind) with which a page names an item.
type itemRef struct {
	rid  uint64
	kind ItemKind
}

func (r *itemRef) UnmarshalJSON(b []byte) error {
	var pair []json.RawMessage
	if err := json.Unmarshal(b, &pair); err != nil {
		return err
	}
	if len(pair) != 2 {
		return fmt.Errorf("invalid length %d, expected a resource id and a kind", len(pair))
	}
	if err := json.Unmarshal(pair[0], &r.rid); err != nil {
		return err
	}
	return json.Unmarshal(pair[1], &r.kind)
}

func (p *Plugin) emitMenuEvent(ev Event) {
	p.mu.RLock()
	app := p.app
	handlers := append([]EventHandler(nil), p.handlers...)
	channel := p.channels[ev.ID]
	p.mu.RUnlock()

	for _, h := range handlers {
		invokeEventHandlerSafe(h, ev)
	}
	if channel != nil {
		_ = channel.Send(ev.ID)
	}
	if app != nil {
		_ = app.Emit(EventMenuEvent, ev)
	}
}

func (p *Plugin) registerOn(b plugin.CommandBinder) error {
	b.Bind(CmdNew, p.handleNew)
	b.Bind(CmdAppend, p.handleAppend)
	b.Bind(CmdPrepend, p.handlePrepend)
	b.Bind(CmdInsert, p.handleInsert)
	b.Bind(CmdRemove, p.handleRemove)
	b.Bind(CmdRemoveAt, p.handleRemoveAt)
	b.Bind(CmdItems, p.handleItems)
	b.Bind(CmdGet, p.handleGet)
	b.Bind(CmdPopup, p.handlePopup)
	b.Bind(CmdSetAsAppMenu, p.handleSetAsAppMenu)
	b.Bind(CmdSetAsWindowMenu, p.handleSetAsWindowMenu)
	b.Bind(CmdText, p.handleText)
	b.Bind(CmdSetText, p.handleSetText)
	b.Bind(CmdIsEnabled, p.handleIsEnabled)
	b.Bind(CmdSetEnabled, p.handleSetEnabled)
	b.Bind(CmdIsChecked, p.handleIsChecked)
	b.Bind(CmdSetChecked, p.handleSetChecked)
	b.Bind(CmdSetAsWindowsMenuForNSApp, func(ctx context.Context, payload json.RawMessage) (any, error) {
		return p.handleSetNSAppRole(ctx, payload, NSAppWindowsMenu)
	})
	b.Bind(CmdSetAsHelpMenuForNSApp, func(ctx context.Context, payload json.RawMessage) (any, error) {
		return p.handleSetNSAppRole(ctx, payload, NSAppHelpMenu)
	})
	return nil
}

type ipcNewArgs struct {
	Kind    string          `json:"kind"`
	Options json.RawMessage `json:"options"`
	// Flat fallback fields when caller omits the options wrapper.
	ID          string            `json:"id,omitempty"`
	Text        string            `json:"text,omitempty"`
	Enabled     *bool             `json:"enabled,omitempty"`
	Checked     *bool             `json:"checked,omitempty"`
	Accelerator string            `json:"accelerator,omitempty"`
	Item        json.RawMessage   `json:"item,omitempty"`
	Items       []json.RawMessage `json:"items,omitempty"`
	Handler     string            `json:"handler,omitempty"`
}

type ipcItemSpec struct {
	Kind        string            `json:"kind,omitempty"`
	RID         uint64            `json:"rid,omitempty"`
	ID          string            `json:"id,omitempty"`
	Text        string            `json:"text,omitempty"`
	Enabled     *bool             `json:"enabled,omitempty"`
	Checked     *bool             `json:"checked,omitempty"`
	Accelerator string            `json:"accelerator,omitempty"`
	Icon        json.RawMessage   `json:"icon,omitempty"`
	Item        json.RawMessage   `json:"item,omitempty"`
	Items       []json.RawMessage `json:"items,omitempty"`
	Handler     string            `json:"handler,omitempty"`
}

func (p *Plugin) handleNew(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ipcNewArgs
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu new args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	var spec ipcItemSpec
	if len(bytes.TrimSpace(args.Options)) > 0 && !bytes.Equal(bytes.TrimSpace(args.Options), []byte("null")) {
		if err := json.Unmarshal(args.Options, &spec); err != nil {
			return nil, fmt.Errorf("%s: menu new options: %v", plugin.ErrCodeInvalidArgs, err)
		}
	} else {
		spec = ipcItemSpec{
			ID:          args.ID,
			Text:        args.Text,
			Enabled:     args.Enabled,
			Checked:     args.Checked,
			Accelerator: args.Accelerator,
			Item:        args.Item,
			Items:       args.Items,
		}
	}

	kind := normalizeItemKind(args.Kind)
	if kind == "" {
		kind = normalizeItemKind(spec.Kind)
	}
	if kind == "" {
		kind = KindMenu
	}

	// The handler of new is an argument of the command, not one of the options: it is
	// a channel from the start and ends with a command that fails.
	made := &creation{p: p, ctx: ctx}
	handler, err := made.emitter(args.Handler)
	if err != nil {
		return nil, err
	}
	spec.Handler = ""

	var result resource
	var m *Menu
	if kind != KindMenu {
		result, err = made.create(kind, spec)
	} else {
		var children []Item
		if children, err = made.resolveAll(spec.Items); err == nil {
			m = New(MenuOptions{ID: spec.ID, Items: children, Backend: p.backend})
			result = m
		}
	}
	if err != nil {
		if handler != nil {
			_ = handler.Close()
		}
		made.rollback()
		return nil, err
	}
	if handler != nil {
		made.channels = append(made.channels, createdChannel{result.ID(), handler})
	}
	made.commit()
	if m != nil {
		p.RegisterMenu(m)
	}
	// Under its own number, which Go code can give to MenuByRID.
	p.table(ctx).Set(result.RID(), result)
	return []any{result.RID(), result.ID()}, nil
}

// creation collects the channels one command opens, so that a command that fails
// leaves none behind and a page needs no permission but that of the
// command it called.
type creation struct {
	p        *Plugin
	ctx      context.Context
	channels []createdChannel
}

type createdChannel struct {
	id      string
	emitter *ipc.ChannelEmitter
}

// emitter opens the channel to a callback of the page. Without a token, or without a
// calling web view (a router used on its own), there is nobody to call back.
func (c *creation) emitter(token string) (*ipc.ChannelEmitter, error) {
	if token == "" {
		return nil, nil
	}
	num, err := ipc.ParseChannelID(token)
	if err != nil {
		return nil, err
	}
	w, ok := ipc.CallerWebviewFromContext(c.ctx)
	if !ok {
		return nil, nil
	}
	return ipc.NewChannelEmitter(ipc.ChannelSenderFunc(w.Eval), num), nil
}

func (c *creation) rollback() {
	for _, ch := range c.channels {
		_ = ch.emitter.Close()
	}
	c.channels = nil
}

func (c *creation) commit() {
	var replaced []*ipc.ChannelEmitter
	c.p.mu.Lock()
	for _, ch := range c.channels {
		if old := c.p.channels[ch.id]; old != nil {
			replaced = append(replaced, old)
		}
		c.p.channels[ch.id] = ch.emitter
	}
	c.p.mu.Unlock()
	c.channels = nil
	// Dropping a channel tells the page to forget its callback.
	for _, ch := range replaced {
		_ = ch.Close()
	}
}

func (c *creation) create(kind ItemKind, spec ipcItemSpec) (Item, error) {
	var item Item
	switch kind {
	case KindSubmenu:
		children, err := c.resolveAll(spec.Items)
		if err != nil {
			return nil, err
		}
		item = NewSubmenu(SubmenuOptions{
			ID:      spec.ID,
			Text:    spec.Text,
			Enabled: spec.Enabled,
			Items:   children,
		})

	case KindMenuItem, KindIcon:
		it := NewMenuItem(MenuItemOptions{
			ID:          spec.ID,
			Text:        spec.Text,
			Enabled:     spec.Enabled,
			Accelerator: spec.Accelerator,
		})
		if kind == KindIcon {
			it.kind = KindIcon
		}
		item = it

	case KindCheck:
		item = NewCheckMenuItem(CheckMenuItemOptions{
			ID:          spec.ID,
			Text:        spec.Text,
			Enabled:     spec.Enabled,
			Checked:     spec.Checked != nil && *spec.Checked,
			Accelerator: spec.Accelerator,
		})

	case KindPredefined:
		preKind, preText := decodePredefinedItemSpec(spec.Item, spec.Text)
		it := NewPredefinedMenuItem(preKind, preText)
		if spec.ID != "" {
			it.id = spec.ID
		}
		if spec.Enabled != nil {
			it.enabled = *spec.Enabled
		}
		item = it

	default:
		return nil, fmt.Errorf("%s: unsupported menu kind %q", plugin.ErrCodeInvalidArgs, kind)
	}
	// The payloads of submenus and predefined items have no handler.
	if kind == KindSubmenu || kind == KindPredefined {
		return item, nil
	}
	handler, err := c.emitter(spec.Handler)
	if err != nil {
		return nil, err
	}
	if handler != nil {
		c.channels = append(c.channels, createdChannel{item.ID(), handler})
	}
	return item, nil
}

func (c *creation) resolveAll(raws []json.RawMessage) ([]Item, error) {
	out := make([]Item, 0, len(raws))
	for _, raw := range raws {
		it, err := c.resolve(raw)
		if err != nil {
			return nil, err
		}
		if it != nil {
			out = append(out, it)
		}
	}
	return out, nil
}

// resolve returns the item a page refers to, or makes the one it describes.
func (c *creation) resolve(raw json.RawMessage) (Item, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var ref itemRef
		if err := json.Unmarshal(trimmed, &ref); err != nil {
			return nil, fmt.Errorf("%s: invalid item: %v", plugin.ErrCodeInvalidArgs, err)
		}
		return c.p.item(c.ctx, ref.rid, ref.kind)
	}

	var spec ipcItemSpec
	if err := json.Unmarshal(trimmed, &spec); err != nil {
		return nil, fmt.Errorf("%s: invalid item spec: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if spec.RID != 0 {
		return c.p.item(c.ctx, spec.RID, normalizeItemKind(spec.Kind))
	}
	return c.create(inlineKind(spec), spec)
}

// inlineKind tells options without a kind apart by their fields, in the order of
// upstream's MenuItemPayloadKind. So a submenu given inline with an icon becomes
// an icon item, as it does there; Submenu.new() makes a submenu of the same options.
func inlineKind(spec ipcItemSpec) ItemKind {
	switch {
	case len(bytes.TrimSpace(spec.Item)) > 0:
		return KindPredefined
	case spec.Checked != nil:
		return KindCheck
	case len(bytes.TrimSpace(spec.Icon)) > 0 && !bytes.Equal(bytes.TrimSpace(spec.Icon), []byte("null")):
		return KindIcon
	case spec.Items != nil:
		return KindSubmenu
	}
	if kind := normalizeItemKind(spec.Kind); kind != "" && kind != KindMenu {
		return kind
	}
	return KindMenuItem
}

func removeFrom(m *Menu, sub *Submenu) func(Item) error {
	if m != nil {
		return m.Remove
	}
	return sub.Remove
}

// addItems runs add for one item after the other, as append, prepend and insert
// do upstream: items before one that fails stay in the menu.
func (p *Plugin) addItems(ctx context.Context, args ipcContainerArgs, add, remove func(Item) error) error {
	rawList := args.Items
	if len(rawList) == 0 && len(bytes.TrimSpace(args.Item)) > 0 {
		rawList = []json.RawMessage{args.Item}
	}
	for _, raw := range rawList {
		made := &creation{p: p, ctx: ctx}
		it, err := made.resolve(raw)
		if err == nil && it != nil {
			if err = add(it); err != nil {
				_ = remove(it)
			}
		}
		if err != nil {
			made.rollback()
			return err
		}
		made.commit()
	}
	return nil
}

type ipcContainerArgs struct {
	RID      uint64            `json:"rid"`
	Kind     ItemKind          `json:"kind"`
	Items    []json.RawMessage `json:"items,omitempty"`
	Item     json.RawMessage   `json:"item,omitempty"`
	Position *uint32           `json:"position,omitempty"`
}

func (p *Plugin) handleAppend(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ipcContainerArgs
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu append args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	m, sub, err := p.container(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	return nil, p.addItems(ctx, args, func(it Item) error {
		if m != nil {
			return m.Append(it)
		}
		return sub.Append(it)
	}, removeFrom(m, sub))
}

func (p *Plugin) handlePrepend(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ipcContainerArgs
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu prepend args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	m, sub, err := p.container(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	// One at a time, so several items end up in reverse order, as on Tauri.
	return nil, p.addItems(ctx, args, func(it Item) error {
		if m != nil {
			return m.Prepend(it)
		}
		return sub.Prepend(it)
	}, removeFrom(m, sub))
}

func (p *Plugin) handleInsert(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ipcContainerArgs
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu insert args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	m, sub, err := p.container(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	if args.Position == nil {
		return nil, fmt.Errorf("%s: menu insert requires \"position\"", plugin.ErrCodeInvalidArgs)
	}
	pos := int(*args.Position)
	return nil, p.addItems(ctx, args, func(it Item) error {
		at := pos
		pos++
		if m != nil {
			return m.Insert(at, it)
		}
		return sub.Insert(at, it)
	}, removeFrom(m, sub))
}

func (p *Plugin) handleRemove(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ipcContainerArgs
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu remove args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	var ref itemRef
	if err := json.Unmarshal(args.Item, &ref); err != nil {
		return nil, fmt.Errorf("%s: menu remove \"item\": %v", plugin.ErrCodeInvalidArgs, err)
	}
	m, sub, err := p.container(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	it, err := p.item(ctx, ref.rid, ref.kind)
	if err != nil {
		return nil, err
	}
	return nil, removeFrom(m, sub)(it)
}

func (p *Plugin) handleRemoveAt(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ipcContainerArgs
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu remove_at args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if args.Position == nil {
		return nil, fmt.Errorf("%s: menu remove_at requires \"position\"", plugin.ErrCodeInvalidArgs)
	}
	m, sub, err := p.container(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	var removed Item
	if m != nil {
		removed, err = m.RemoveAt(int(*args.Position))
	} else {
		removed, err = sub.RemoveAt(int(*args.Position))
	}
	if err != nil {
		return nil, err
	}
	if removed == nil {
		return nil, nil
	}
	return p.addResource(ctx, removed), nil
}

func (p *Plugin) handleItems(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ipcContainerArgs
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu items args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	m, sub, err := p.container(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	var list []Item
	if m != nil {
		list = m.Items()
	} else {
		list = sub.Items()
	}
	out := make([][]any, 0, len(list))
	for _, it := range list {
		out = append(out, p.addResource(ctx, it))
	}
	return out, nil
}

func (p *Plugin) handleGet(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID  uint64   `json:"rid"`
		Kind ItemKind `json:"kind"`
		ID   *string  `json:"id"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu get args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if args.ID == nil {
		return nil, fmt.Errorf("%s: menu get requires \"id\"", plugin.ErrCodeInvalidArgs)
	}
	m, sub, err := p.container(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	var found Item
	if m != nil {
		found = m.Get(*args.ID)
	} else {
		found = sub.Get(*args.ID)
	}
	if found == nil {
		return nil, nil
	}
	return p.addResource(ctx, found), nil
}

func (p *Plugin) handlePopup(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID    uint64         `json:"rid"`
		Kind   ItemKind       `json:"kind"`
		Window string         `json:"window,omitempty"`
		At     *PopupPosition `json:"at,omitempty"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu popup args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	m, sub, err := p.container(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	if m == nil && sub != nil {
		// Wrap submenu temporarily to popup its items.
		temp := New(MenuOptions{
			ID:      sub.ID(),
			Items:   sub.Items(),
			Backend: p.backend,
		})
		temp.onEmit = p.emitMenuEvent
		// New() re-parents the items onto the temporary menu; hand them back to the
		// submenu's real owner afterwards so later setText/setEnabled/setChecked calls
		// keep updating the installed native menu instead of the destroyed popup.
		owner := sub.ownerMenu()
		defer func() {
			for _, it := range sub.Items() {
				if it != nil {
					it.setOwner(owner)
				}
			}
			_ = temp.Destroy()
		}()
		return nil, temp.PopupAt(args.Window, args.At)
	}
	return nil, m.PopupAt(args.Window, args.At)
}

// SetAsNSAppMenu assigns sub an NSApplication role (Window or Help menu) on macOS.
// Like muda, the role follows the submenu across later menu rebuilds. On other
// platforms it has no effect, matching Tauri.
func (s *Submenu) SetAsNSAppMenu(role NSAppMenuRole) error {
	owner := s.ownerMenu()
	if owner == nil {
		return fmt.Errorf("%s: submenu %q is not attached to a menu", plugin.ErrCodeInvalidArgs, s.ID())
	}
	owner.mu.RLock()
	b := owner.backend
	owner.mu.RUnlock()
	rb, ok := b.(NSAppSubmenuBackend)
	if !ok {
		return nil
	}
	return rb.SetSubmenuNSAppRole(owner, s, role)
}

func (p *Plugin) handleSetNSAppRole(ctx context.Context, payload json.RawMessage, role NSAppMenuRole) (any, error) {
	var args struct {
		RID uint64 `json:"rid"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu set_as_%s_menu_for_nsapp args: %v", plugin.ErrCodeInvalidArgs, role, err)
	}
	_, sub, err := p.container(ctx, args.RID, KindSubmenu)
	if err != nil {
		return nil, err
	}
	return nil, sub.SetAsNSAppMenu(role)
}

func (p *Plugin) handleSetAsAppMenu(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID uint64 `json:"rid"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu set_as_app_menu args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	m, _, err := p.container(ctx, args.RID, KindMenu)
	if err != nil {
		return nil, err
	}
	return nil, m.SetAsAppMenu()
}

func (p *Plugin) handleSetAsWindowMenu(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID    uint64 `json:"rid"`
		Window string `json:"window,omitempty"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu set_as_window_menu args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	m, _, err := p.container(ctx, args.RID, KindMenu)
	if err != nil {
		return nil, err
	}
	return nil, m.SetAsWindowMenu(args.Window)
}

func (p *Plugin) handleText(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID  uint64   `json:"rid"`
		Kind ItemKind `json:"kind"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu text args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	it, err := p.item(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	return it.Text(), nil
}

func (p *Plugin) handleSetText(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID  uint64   `json:"rid"`
		Kind ItemKind `json:"kind"`
		Text *string  `json:"text"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu set_text args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if args.Text == nil {
		return nil, fmt.Errorf("%s: menu set_text requires \"text\"", plugin.ErrCodeInvalidArgs)
	}
	it, err := p.item(ctx, args.RID, args.Kind)
	if err != nil {
		return nil, err
	}
	return nil, it.SetText(*args.Text)
}

func (p *Plugin) handleIsEnabled(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID  uint64   `json:"rid"`
		Kind ItemKind `json:"kind"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu is_enabled args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	it, err := p.item(ctx, args.RID, args.Kind, KindPredefined)
	if err != nil {
		return nil, err
	}
	return it.IsEnabled(), nil
}

func (p *Plugin) handleSetEnabled(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID     uint64   `json:"rid"`
		Kind    ItemKind `json:"kind"`
		Enabled *bool    `json:"enabled"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu set_enabled args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if args.Enabled == nil {
		return nil, fmt.Errorf("%s: menu set_enabled requires boolean \"enabled\"", plugin.ErrCodeInvalidArgs)
	}
	it, err := p.item(ctx, args.RID, args.Kind, KindPredefined)
	if err != nil {
		return nil, err
	}
	return nil, it.SetEnabled(*args.Enabled)
}

func (p *Plugin) handleIsChecked(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID uint64 `json:"rid"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu is_checked args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	it, err := p.item(ctx, args.RID, KindCheck)
	if err != nil {
		return nil, err
	}
	chk := it.(*CheckMenuItem)
	return chk.IsChecked(), nil
}

func (p *Plugin) handleSetChecked(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID     uint64 `json:"rid"`
		Checked *bool  `json:"checked"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: menu set_checked args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if args.Checked == nil {
		return nil, fmt.Errorf("%s: menu set_checked requires boolean \"checked\"", plugin.ErrCodeInvalidArgs)
	}
	it, err := p.item(ctx, args.RID, KindCheck)
	if err != nil {
		return nil, err
	}
	chk := it.(*CheckMenuItem)
	return nil, chk.SetChecked(*args.Checked)
}

func unmarshalOptional(payload json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}

func normalizeItemKind(raw string) ItemKind {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "menu":
		return KindMenu
	case "submenu":
		return KindSubmenu
	case "menuitem", "menu_item", "item":
		return KindMenuItem
	case "check", "checkmenuitem", "check_menu_item":
		return KindCheck
	case "icon", "iconmenuitem", "icon_menu_item":
		return KindIcon
	case "predefined", "predefinedmenuitem", "predefined_menu_item":
		return KindPredefined
	default:
		return ""
	}
}

func normalizePredefinedKind(raw string) PredefinedKind {
	s := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), "_", ""))
	s = strings.ReplaceAll(s, "-", "")
	switch s {
	case "separator":
		return PredefinedSeparator
	case "quit":
		return PredefinedQuit
	case "copy":
		return PredefinedCopy
	case "cut":
		return PredefinedCut
	case "paste":
		return PredefinedPaste
	case "selectall":
		return PredefinedSelectAll
	case "undo":
		return PredefinedUndo
	case "redo":
		return PredefinedRedo
	case "minimize":
		return PredefinedMinimize
	case "maximize", "zoom":
		return PredefinedMaximize
	case "closewindow", "close":
		return PredefinedCloseWindow
	case "hide":
		return PredefinedHide
	case "hideothers":
		return PredefinedHideOthers
	case "showall":
		return PredefinedShowAll
	case "about":
		return PredefinedAbout
	case "fullscreen", "togglefullscreen":
		return PredefinedFullscreen
	case "services":
		return PredefinedServices
	case "bringalltofront":
		return PredefinedBringAllToFront
	default:
		return ""
	}
}

func decodePredefinedItemSpec(raw json.RawMessage, fallbackText string) (PredefinedKind, string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return PredefinedSeparator, fallbackText
	}
	var asStr string
	if err := json.Unmarshal(trimmed, &asStr); err == nil {
		return normalizePredefinedKind(asStr), fallbackText
	}
	// Tauri v2 object form: { "About": { "name": "..." } }
	var asMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &asMap); err == nil {
		for k := range asMap {
			if kind := normalizePredefinedKind(k); kind != "" {
				return kind, fallbackText
			}
		}
	}
	return PredefinedSeparator, fallbackText
}

func defaultPredefinedText(kind PredefinedKind) string {
	switch kind {
	case PredefinedSeparator:
		return ""
	case PredefinedQuit:
		return "Quit"
	case PredefinedCopy:
		return "Copy"
	case PredefinedCut:
		return "Cut"
	case PredefinedPaste:
		return "Paste"
	case PredefinedSelectAll:
		return "Select All"
	case PredefinedUndo:
		return "Undo"
	case PredefinedRedo:
		return "Redo"
	case PredefinedMinimize:
		return "Minimize"
	case PredefinedMaximize:
		return "Maximize"
	case PredefinedCloseWindow:
		return "Close Window"
	case PredefinedHide:
		return "Hide"
	case PredefinedHideOthers:
		return "Hide Others"
	case PredefinedShowAll:
		return "Show All"
	case PredefinedAbout:
		return "About"
	case PredefinedFullscreen:
		return "Toggle Full Screen"
	case PredefinedServices:
		return "Services"
	case PredefinedBringAllToFront:
		return "Bring All to Front"
	default:
		return string(kind)
	}
}

func defaultPredefinedAccelerator(kind PredefinedKind) string {
	switch kind {
	case PredefinedQuit:
		return "CommandOrControl+Q"
	case PredefinedCopy:
		return "CommandOrControl+C"
	case PredefinedCut:
		return "CommandOrControl+X"
	case PredefinedPaste:
		return "CommandOrControl+V"
	case PredefinedSelectAll:
		return "CommandOrControl+A"
	case PredefinedUndo:
		return "CommandOrControl+Z"
	case PredefinedRedo:
		return "CommandOrControl+Shift+Z"
	case PredefinedMinimize:
		return "CommandOrControl+M"
	case PredefinedCloseWindow:
		return "CommandOrControl+W"
	case PredefinedHide:
		return "CommandOrControl+H"
	case PredefinedHideOthers:
		return "CommandOrControl+Alt+H"
	case PredefinedFullscreen:
		return "Control+Super+F"
	default:
		return ""
	}
}
