// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/muda/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

var (
	// ErrNoApplication is the answer of a menu backend that belongs to no application yet.
	ErrNoApplication = errors.New("menu: there is no application")
	// ErrNoWindow is the answer to Popup without any window. The port shows a menu for a window.
	ErrNoWindow = errors.New("menu: a context menu needs a window")
)

// Menus is the backend of pkg/plugin/menu on the menus of the port. Put it into Options.Menus.
//
// The public objects are the only registry: Menus keeps what is native for them and tells the public
// menu about a click, and the menu and tray plugins of the port, which have registries of their own, are taken out.
//
// All fields belong to the owner thread. No lock is held, neither here nor by the callers, so the code
// of the application can call back from everywhere.
type Menus struct {
	app    *App
	handle *tauri.AppHandle // nil until the port has initialized its plugins
	ended  bool

	// barPerWindow is false on macOS, which has one bar for the application. Elsewhere every window
	// gets a native menu of its own, since Windows destroys a menu bar with its window.
	barPerWindow bool

	appMenu   *menu.Menu
	coreMenu  *menu.Menu                    // Windows core roles keep their native actions
	installed *nativeMenu                   // the bar of the application on macOS
	shared    map[*menu.Menu]*nativeMenu    // what popups, NativeHandle and macOS use
	bars      map[*tauri.Window]*nativeMenu // the others
	kept      map[*nativeMenu]bool          // those of tray icons
	trays     *Trays                        // nil without Options.Trays
	nodes     map[uint64][]*menuNode        // by RID
	clicks    map[string]click
	last      uint64
	pageKeys  pageMenuKeys
}

var (
	_ menu.Backend             = (*Menus)(nil)
	_ menu.NSAppSubmenuBackend = (*Menus)(nil)
)

// click says what an item of the port stands for. The port has ids of our own, because two public
// menus may have items with the same id and only the owner of the clicked one may hear of it.
type click struct {
	menu *menu.Menu
	item menu.Item
}

// nativeMenu is a menu of the port and what is in it.
type nativeMenu struct {
	menu   *menu.Menu
	port   *tauri.Menu
	handle uintptr
	public bool // SyncMenu has handed out the handle
	nodes  []*menuNode
	roles  map[menu.NSAppMenuRole]uint64 // the RID of the submenu
	// A menu that is shown as a context menu cannot be changed. later has what waits for its end.
	open  int
	later []func() error
}

// menuNode is an item of the port and the public one that it shows.
type menuNode struct {
	root     *nativeMenu
	item     menu.Item
	shape    string
	id       string
	text     string
	enabled  bool
	port     tauri.IsMenuItem
	children []*menuNode
}

func (a *App) effectiveGOOS() string {
	if a != nil && a.opts.Settings.GOOS != "" {
		return a.opts.Settings.GOOS
	}
	return runtime.GOOS
}

func (m *Menus) init(a *App) {
	m.app, m.barPerWindow = a, a.effectiveGOOS() != "darwin"
	m.shared, m.bars = map[*menu.Menu]*nativeMenu{}, map[*tauri.Window]*nativeMenu{}
	m.kept, m.trays = map[*nativeMenu]bool{}, a.opts.Trays
	m.nodes, m.clicks = map[uint64][]*menuNode{}, map[string]click{}
}

// connect is a part of Options.Connect.
func (m *Menus) connect(b *tauri.Builder, context *tauri.Context, app Application) (*tauri.Builder, error) {
	m.connectKeys(context)
	b, err := b.OnMenuEvent(func(_ *tauri.AppHandle, e tauri.MenuEvent) { m.clicked(e.ID, app.mirrorMenuEvent(e.ID)) })
	if err != nil {
		return nil, err
	}
	if m.trays != nil {
		// This also makes the port listen to the tray icons of the system.
		b, err = b.OnTrayIconEvent(func(_ *tauri.AppHandle, e tauri.TrayIconEvent) { m.trays.event(e) })
		if err != nil {
			return nil, err
		}
	}
	b, err = b.OnWindowEvent(func(w *tauri.Window, e tauri.WindowEvent) {
		if _, ok := e.(tauriruntime.WindowEventDestroyed); ok {
			bar := m.bars[w]
			delete(m.bars, w)
			m.close(bar)
		}
	})
	if err != nil {
		return nil, err
	}
	plugin := &tauri.Plugin{
		Name:          "gouri-menus",
		WindowCreated: m.windowCreated,
		OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
			if _, ok := e.Runtime.(tauriruntime.RunEventExit); ok {
				m.end()
			}
		},
		OnDrop: func(*tauri.AppHandle) { m.end() },
	}
	plugin.Initialize = func(h *tauri.AppHandle, _ json.RawMessage) error {
		m.handle = h
		return nil
	}
	if m.app.opts.MenuKeysFromPage && m.app.effectiveGOOS() == "windows" {
		m.pageKeys.attach = m.attachKeys
		plugin.WebviewCreated = m.pageKeys.created
	}
	return b.Plugin(plugin)
}

// do runs fn on the owner thread, and builds the application before that if need be, as CreateWindow
// does.
func (m *Menus) do(fn func() error) error {
	if m.app == nil {
		return ErrNoApplication
	}
	var err error
	if refused := m.app.Call(func() {
		if m.handle == nil {
			if err = m.app.build(); err != nil {
				return
			}
		}
		if m.ended {
			err = ErrStopped
			return
		}
		err = fn()
	}); refused != nil {
		return refused
	}
	return err
}

// end releases everything, once, on the owner thread.
func (m *Menus) end() {
	if m.ended {
		return
	}
	m.ended = true
	if m.trays != nil {
		m.trays.end()
	}
	for _, n := range m.shared {
		m.close(n)
	}
	for w, n := range m.bars {
		// The port keeps the menu of a window that is open at the end.
		if old, err := w.RemoveMenu(); err == nil && old != nil {
			old.Close()
		}
		m.close(n)
	}
	m.shared, m.bars, m.installed, m.appMenu, m.coreMenu = nil, nil, nil, nil, nil
}

// Tauri delivers a menu click through the item channel and any registered
// backend listeners. Only the public Go bridge also publishes tauri://menu-event.
// An internal ID without a registered item belongs to a retired Go menu.
func (a *Application) mirrorMenuEvent(id string) bool {
	return !a.features.source && a.TauriCrateVersion == "" && len(a.TauriConfigSource) == 0 && !strings.HasPrefix(id, ownID)
}

// clicked gets each click once, in the order of the event loop. As in the current backends the code of
// the application does not run on the owner thread, and one handler does not keep back the next click.
func (m *Menus) clicked(id string, mirror bool) {
	c, ok := m.clicks[id]
	if !ok {
		if mirror {
			m.tell(menu.EventMenuEvent, menu.Event{ID: id})
		}
		return
	}
	go func() {
		c.menu.DispatchClick(c.item.ID())
		if _, ok := c.item.(*menu.CheckMenuItem); ok {
			// The port has changed the mark already. The public item decides, also if it was disabled
			// meanwhile and did not change.
			_ = m.UpdateItem(c.item)
		}
	}()
}

func (m *Menus) tell(event string, payload any) {
	if err := m.app.Emit(event, payload); err != nil {
		m.app.opts.Logger.Error("menu_event_emit_failed", "event", event, "error", err)
	}
}

// SyncMenu brings the native menus up to date and returns the NSMenu or HMENU for a context menu. On
// GTK it is only a number.
func (m *Menus) SyncMenu(p *menu.Menu) (handle uintptr, err error) {
	err = m.do(func() error {
		n, err := m.synced(p)
		if err != nil {
			return err
		}
		handle = n.handle
		n.public = true
		for _, bar := range m.bars {
			if bar.menu == p {
				err = errors.Join(err, m.sync(bar))
			}
		}
		for n := range m.kept {
			if n.menu == p {
				err = errors.Join(err, m.sync(n))
			}
		}
		return err
	})
	return handle, err
}

func (m *Menus) synced(p *menu.Menu) (*nativeMenu, error) {
	if p == nil {
		return nil, errors.New("menu must not be nil")
	}
	if n := m.shared[p]; n != nil {
		return n, m.sync(n)
	}
	n, err := m.make(p)
	if err != nil {
		return nil, err
	}
	m.shared[p] = n
	return n, nil
}

func (m *Menus) make(p *menu.Menu) (*nativeMenu, error) {
	id := m.id()
	port, err := tauri.NewMenuWithID(m.handle, id)
	if err != nil {
		return nil, err
	}
	n := &nativeMenu{menu: p, port: port}
	if n.handle, err = port.NativeHandle(); errors.Is(err, errors.ErrUnsupported) {
		n.handle, err = uintptr(m.last), nil
	}
	if err == nil {
		err = m.sync(n)
	}
	if err != nil {
		m.close(n)
		return nil, err
	}
	return n, nil
}

// Only native ids have the leading byte. The port leaves it out of the id a page sees.
const ownID = "\xffgouri-menu-"

func (m *Menus) id() string {
	m.last++
	return fmt.Sprint(ownID, m.last)
}

// whenShut runs fn at once, or when the context menu is gone. Only the log has an error then.
func (m *Menus) whenShut(n *nativeMenu, fn func() error) error {
	if n.open == 0 {
		return fn()
	}
	n.later = append(n.later, fn)
	return nil
}

func (m *Menus) sync(n *nativeMenu) error {
	return m.whenShut(n, func() error {
		err := m.fill(n, n.port, &n.nodes, n.menu.Items())
		if n == m.installed {
			err = errors.Join(err, m.applyRoles(n))
		}
		return err
	})
}

// menuList is a Menu or a Submenu of the port.
type menuList interface {
	Insert(item tauri.IsMenuItem, position int) error
	RemoveAt(position int) (tauri.MenuItemKind, bool, error)
}

// fill makes list show items. What stays in its place is not taken out, and nodes always has what the
// native menu has, also after an error.
func (m *Menus) fill(root *nativeMenu, list menuList, nodes *[]*menuNode, items []menu.Item) error {
	items = slices.DeleteFunc(slices.Clone(items), func(i menu.Item) bool { return i == nil })
	old := *nodes
	head := 0
	for head < min(len(old), len(items)) && old[head].shows(items[head]) {
		head++
	}
	tail := 0
	for tail < min(len(old), len(items))-head && old[len(old)-1-tail].shows(items[len(items)-1-tail]) {
		tail++
	}
	stay := append(slices.Clone(old[:head]), old[len(old)-tail:]...)
	moved := slices.Clone(old[head : len(old)-tail])

	var next, made []*menuNode
	for _, item := range items[head : len(items)-tail] {
		if i := slices.IndexFunc(moved, func(n *menuNode) bool { return n.shows(item) }); i >= 0 {
			next, stay = append(next, moved[i]), append(stay, moved[i])
			moved = slices.Delete(moved, i, i+1)
			continue
		}
		n, err := m.makeNode(root, item)
		if err != nil {
			m.closeNodes(made)
			return err
		}
		next, made = append(next, n), append(made, n)
	}

	for len(*nodes) > head+tail {
		row, _, err := list.RemoveAt(head)
		if err != nil {
			m.closeNodes(made)
			return err
		}
		row.Close()
		*nodes = slices.Delete(slices.Clone(*nodes), head, head+1)
	}
	for i, n := range next {
		if err := list.Insert(n.port, head+i); err != nil {
			for _, n := range append(made, moved...) {
				if !slices.Contains(*nodes, n) {
					m.closeNodes([]*menuNode{n})
				}
			}
			return err
		}
		*nodes = slices.Insert(*nodes, head+i, n)
	}
	m.closeNodes(moved)

	var err error
	for _, n := range stay {
		err = errors.Join(err, m.refresh(n))
		if s, ok := n.item.(*menu.Submenu); ok {
			err = errors.Join(err, m.fill(root, n.port.(*tauri.Submenu), &n.children, s.Items()))
		}
	}
	return err
}

// shows says whether n can stand for item without being made again.
func (n *menuNode) shows(item menu.Item) bool { return n.item == item && n.shape == shapeOf(item) }

// shapeOf is what cannot be changed on an item of the port. A disabled predefined item has no
// counterpart there and becomes an ordinary one.
func shapeOf(item menu.Item) string {
	if p, ok := item.(*menu.PredefinedMenuItem); ok && !p.IsEnabled() && p.Predefined() != menu.PredefinedSeparator {
		return "disabled"
	}
	return ""
}

func (m *Menus) makeNode(root *nativeMenu, item menu.Item) (*menuNode, error) {
	n := &menuNode{root: root, item: item, shape: shapeOf(item), id: m.id(), text: m.label(item), enabled: item.IsEnabled()}
	// The Windows plugin leaves predefined actions, including Quit, to the menu handler.
	p, ok := item.(*menu.PredefinedMenuItem)
	command := ok && p.Predefined() != menu.PredefinedSeparator && m.app.effectiveGOOS() == "windows" && root.menu != m.coreMenu
	var key *string
	var err error
	if !command {
		key, err = m.key(item)
		if err != nil {
			return nil, err
		}
	}
	switch v := item.(type) {
	case *menu.Submenu:
		var s *tauri.Submenu
		if s, err = tauri.NewSubmenuWithID(m.handle, n.id, n.text, n.enabled); err == nil {
			if err = m.fill(root, s, &n.children, v.Items()); err != nil {
				s.Close()
				m.closeNodes(n.children)
			}
			n.port = s
		}
	case *menu.CheckMenuItem:
		n.port, err = own(tauri.NewCheckMenuItemWithID(m.handle, n.id, n.text, n.enabled, v.IsChecked(), key, m.dropClick))
	case *menu.PredefinedMenuItem:
		if n.shape == "" && !command {
			create := predefined[v.Predefined()]
			if create == nil {
				return nil, fmt.Errorf("menu: unknown predefined item %q", v.Predefined())
			}
			n.port, err = own(create(m.handle, &n.text))
			break
		}
		n.port, err = own(tauri.NewMenuItemWithID(m.handle, n.id, n.text, n.enabled, key, m.dropClick))
	case *menu.MenuItem:
		n.port, err = own(tauri.NewMenuItemWithID(m.handle, n.id, n.text, n.enabled, key, m.dropClick))
	default:
		err = fmt.Errorf("menu: unknown item %T", item)
	}
	if err != nil {
		return nil, err
	}
	m.nodes[item.RID()] = append(m.nodes[item.RID()], n)
	switch n.port.(type) {
	case *tauri.MenuItem, *tauri.CheckMenuItem:
		m.clicks[n.id] = click{root.menu, item}
	}
	return n, nil
}

// own keeps a nil pointer out of the interface.
func own[T tauri.IsMenuItem](item T, err error) (tauri.IsMenuItem, error) {
	if err != nil {
		return nil, err
	}
	return item, nil
}

var predefined = map[menu.PredefinedKind]func(tauri.Manager, *string) (*tauri.PredefinedMenuItem, error){
	menu.PredefinedSeparator: func(m tauri.Manager, _ *string) (*tauri.PredefinedMenuItem, error) {
		return tauri.NewSeparator(m)
	},
	menu.PredefinedAbout: func(m tauri.Manager, text *string) (*tauri.PredefinedMenuItem, error) {
		info := m.AppHandle().PackageInfo()
		return tauri.NewAbout(m, text, &tauri.AboutMetadata{Name: &info.Name, Version: &info.Version})
	},
	menu.PredefinedQuit:            tauri.NewQuit,
	menu.PredefinedCopy:            tauri.NewCopy,
	menu.PredefinedCut:             tauri.NewCut,
	menu.PredefinedPaste:           tauri.NewPaste,
	menu.PredefinedSelectAll:       tauri.NewSelectAll,
	menu.PredefinedUndo:            tauri.NewUndo,
	menu.PredefinedRedo:            tauri.NewRedo,
	menu.PredefinedMinimize:        tauri.NewMinimize,
	menu.PredefinedMaximize:        tauri.NewMaximize,
	menu.PredefinedCloseWindow:     tauri.NewCloseWindow,
	menu.PredefinedHide:            tauri.NewHide,
	menu.PredefinedHideOthers:      tauri.NewHideOthers,
	menu.PredefinedShowAll:         tauri.NewShowAll,
	menu.PredefinedFullscreen:      tauri.NewFullscreen,
	menu.PredefinedServices:        tauri.NewServices,
	menu.PredefinedBringAllToFront: tauri.NewBringAllToFront,
}

// label is the text for the port. muda takes the & out of a text on macOS, where the public package
// shows it.
func (m *Menus) label(item menu.Item) string {
	if m.barPerWindow {
		return item.Text()
	}
	return strings.ReplaceAll(item.Text(), "&", "&&")
}

// key is the accelerator in the words of the port, or nil if there is none. The port ignores one that
// it does not know. Here it is an error, except on macOS, where it always was a menu item without a key.
func (m *Menus) key(item menu.Item) (*string, error) {
	raw := strings.TrimSpace(item.Accelerator())
	if _, ok := item.(*menu.PredefinedMenuItem); raw == "" || ok && shapeOf(item) == "" {
		return nil, nil // the port knows the keys of the predefined ones
	}
	os := map[string]muda.TargetOS{"darwin": muda.TargetOSMacOS, "windows": muda.TargetOSWindows}
	target, ok := os[m.app.effectiveGOOS()]
	if !ok {
		target = muda.TargetOSLinux
	}
	parsed := menu.ParseAccelerator(raw)
	name := parsed.Key
	if name == "+" { // on the key of =, which is all that Windows can say too
		name = "Equal"
		if target == muda.TargetOSMacOS {
			name = "Shift+Equal"
		}
	}
	mods := ""
	if i := strings.LastIndex(strings.TrimSuffix(raw, "+"), "+"); i >= 0 {
		mods = strings.TrimRight(raw[:i], "+") + "+"
	}
	text := mods + name
	acc, err := muda.ParseAcceleratorFor(text, target)
	if err == nil && target == muda.TargetOSWindows && parsed.Modifiers&menu.ModSuper != 0 {
		err = errors.New("the Windows key is not supported in Windows menus")
	}
	if target == muda.TargetOSMacOS {
		if err != nil {
			// Unknown modifiers were left out, too.
			if text = lenientKey(parsed.Modifiers, name); text != "" {
				acc, err = muda.ParseAcceleratorFor(text, target)
			}
		}
		if err == nil {
			var item macos.PlatformMenuItem
			err = item.SetAccelerator("", &muda.MenuAccelerator{Physical: &acc})
		}
		if err != nil {
			m.app.opts.Logger.Warn("menu_accelerator_ignored", "accelerator", raw, "error", err)
			return nil, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("menu item %q: accelerator %q: %w", item.Text(), raw, err)
	}
	return &text, nil
}

// CheckAccelerator says why no menu item can have this key. On macOS such an item is made without it.
func (m *Menus) CheckAccelerator(key string) error {
	_, err := m.key(menu.NewMenuItem(menu.MenuItemOptions{Accelerator: key}))
	return err
}

func lenientKey(mods menu.Modifiers, name string) string {
	text := ""
	for _, x := range []struct {
		mod  menu.Modifiers
		name string
	}{{menu.ModShift, "Shift+"}, {menu.ModControl, "Control+"}, {menu.ModAlt, "Alt+"}, {menu.ModSuper | menu.ModCommandOrControl, "Super+"}} {
		if mods&x.mod != 0 {
			text += x.name
		}
	}
	return text + name
}

// refresh brings the text, the state and the mark of an item up to date.
func (m *Menus) refresh(n *menuNode) error {
	type texts interface{ SetText(string) error }
	type states interface{ SetEnabled(bool) error }
	var err error
	if text := m.label(n.item); text != n.text {
		if p, ok := n.item.(*menu.PredefinedMenuItem); !ok || p.Predefined() != menu.PredefinedSeparator {
			err = n.port.(texts).SetText(text)
		}
		if err == nil {
			n.text = text
		}
	}
	if s, ok := n.port.(states); ok && n.item.IsEnabled() != n.enabled {
		enabled := n.item.IsEnabled()
		if e := s.SetEnabled(enabled); e != nil {
			err = errors.Join(err, e)
		} else {
			n.enabled = enabled
		}
	}
	if c, ok := n.item.(*menu.CheckMenuItem); ok {
		port, checked := n.port.(*tauri.CheckMenuItem), c.IsChecked()
		if shown, e := port.IsChecked(); e != nil || shown != checked {
			err = errors.Join(err, port.SetChecked(checked))
		}
	}
	return err
}

// UpdateItem shows the text, state and mark of item in every menu that has it.
func (m *Menus) UpdateItem(item menu.Item) error {
	if item == nil {
		return nil
	}
	return m.do(func() error {
		var err error
		for _, n := range slices.Clone(m.nodes[item.RID()]) {
			if n.shows(item) {
				err = errors.Join(err, m.refresh(n))
			} else {
				err = errors.Join(err, m.sync(n.root))
			}
		}
		return err
	})
}

// SetAsAppMenu makes p the menu bar on macOS. Elsewhere it is the bar of every window, also of those
// that have a menu of their own and of those to come, as in the current backend.
func (m *Menus) SetAsAppMenu(p *menu.Menu) error {
	return m.do(func() error {
		if !m.barPerWindow {
			n, err := m.synced(p)
			if err != nil {
				return err
			}
			m.appMenu = p
			return m.whenShut(n, func() error {
				if m.appMenu != p {
					return nil // another menu came while this one was open
				}
				return m.install(n)
			})
		}
		if p == nil {
			return errors.New("menu must not be nil")
		}
		// The public plugin calls SyncMenu first. desktopapp installs its bar directly.
		m.coreMenu = nil
		if m.shared[p] == nil {
			m.coreMenu = p
		}
		m.appMenu = p
		windows := m.handle.Windows()
		var failed []string
		for _, w := range windows {
			if err := m.setBar(w, p); err != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", w.Label(), err))
			}
		}
		if len(failed) > 0 {
			slices.Sort(failed)
			return fmt.Errorf("set app menu: %s", strings.Join(failed, "; "))
		}
		return nil
	})
}

// current takes the clone returned by Menu. A page can replace a bar without going through Menus.
func (n *nativeMenu) current(bar *tauri.Menu) bool {
	if bar == nil {
		return false
	}
	defer bar.Close()
	return bar.ID() == n.port.ID()
}

func (m *Menus) install(n *nativeMenu) error {
	if m.installed != n || !n.current(m.handle.Menu()) {
		old, err := m.handle.SetMenu(n.port)
		if old != nil {
			old.Close()
		}
		if err != nil {
			return err
		}
		previous := m.installed
		m.installed = n
		if previous != nil && previous != n && !previous.public {
			// Give up our copy. A page may still own the bar or some of its items.
			delete(m.shared, previous.menu)
			_ = m.whenShut(previous, func() error {
				m.close(previous)
				return nil
			})
		}
	}
	return m.applyRoles(n)
}

func (m *Menus) setBar(w *tauri.Window, p *menu.Menu) error {
	old := m.bars[w]
	if old != nil && old.menu == p && old.current(w.Menu()) {
		return m.sync(old)
	}
	n, err := m.make(p)
	if err != nil {
		return err // the old bar stays
	}
	previous, err := w.SetMenu(n.port)
	if previous != nil {
		previous.Close()
	}
	if err != nil {
		delete(m.bars, w)
		m.close(old)
		m.close(n)
		return err
	}
	m.bars[w] = n
	m.close(old)
	if m.pageKeys.attach != nil {
		m.pageKeys.installed(m.handle.Webviews)
	}
	return nil
}

func (m *Menus) windowCreated(w *tauri.Window) {
	attach := func() {
		if m.appMenu == nil || !m.barPerWindow || m.ended || m.bars[w] != nil {
			return
		}
		if err := m.setBar(w, m.appMenu); err != nil {
			// The window stays usable, and there is no caller to tell.
			m.app.opts.Logger.Error("menu_app_menu_attach_failed", "window", w.Label(), "error", err)
		}
	}
	if m.app.onOwner() {
		attach()
		return
	}
	_ = m.app.Post(attach)
}

// SetAsWindowMenu makes p the menu bar of one window, or of the application on macOS.
func (m *Menus) SetAsWindowMenu(p *menu.Menu, label string) error {
	if m.app != nil && !m.barPerWindow {
		return m.SetAsAppMenu(p)
	}
	return m.do(func() error {
		if p == nil {
			return errors.New("menu must not be nil")
		}
		w, err := m.app.byLabel(labelOr(label))
		if err != nil {
			return err
		}
		return m.setBar(w, p)
	})
}

func labelOr(label string) string {
	if label = strings.TrimSpace(label); label == "" {
		return core.DefaultWindowLabel
	}
	return label
}

// Popup shows p as a context menu and returns when it is gone.
func (m *Menus) Popup(p *menu.Menu, label string, at *menu.PopupPosition) error {
	return m.do(func() error {
		n, err := m.synced(p)
		if err != nil {
			return err
		}
		w, err := m.popupWindow(label, at != nil)
		if err != nil {
			return err
		}
		n.open++
		defer m.shut(n)
		switch {
		case at == nil:
			return n.port.Popup(w)
		case at.Physical:
			return n.port.PopupAt(w, dpi.PhysicalPosition{X: int32(at.X), Y: int32(at.Y)})
		}
		return n.port.PopupAt(w, dpi.LogicalPosition{X: at.X, Y: at.Y})
	})
}

func (m *Menus) shut(n *nativeMenu) {
	n.open--
	if n.open == 0 && m.ended {
		m.close(n) // end does not know a menu that was destroyed while it was open
	}
	for n.open == 0 && len(n.later) > 0 {
		fn := n.later[0]
		n.later = n.later[1:]
		if m.ended || n.port == nil {
			continue
		}
		if err := fn(); err != nil {
			m.app.opts.Logger.Error("menu_change_after_popup_failed", "menu", n.menu.ID(), "error", err)
		}
	}
}

// popupWindow is the window that a context menu belongs to. A place needs the right one, except on
// macOS, where the window with the focus takes over, and for the cursor any window will do.
func (m *Menus) popupWindow(label string, placed bool) (*tauri.Window, error) {
	label = strings.TrimSpace(label)
	if label != "" || placed && m.barPerWindow {
		w, err := m.app.byLabel(labelOr(label))
		if err == nil || placed && m.barPerWindow {
			return w, err
		}
	}
	windows := m.handle.Windows()
	labels := make([]string, 0, len(windows))
	for l, w := range windows {
		if focused, err := w.IsFocused(); err == nil && focused {
			return w, nil
		}
		labels = append(labels, l)
	}
	if w := windows[core.DefaultWindowLabel]; w != nil {
		return w, nil
	}
	if len(labels) == 0 {
		return nil, ErrNoWindow
	}
	return windows[slices.Min(labels)], nil
}

// SetSubmenuNSAppRole makes a submenu the Window or Help menu of macOS, and keeps it that while the
// menu changes. It does nothing elsewhere, as Tauri does.
func (m *Menus) SetSubmenuNSAppRole(owner *menu.Menu, sub *menu.Submenu, role menu.NSAppMenuRole) error {
	if owner == nil || sub == nil {
		return errors.New("submenu and owner menu must not be nil")
	}
	if role != menu.NSAppWindowsMenu && role != menu.NSAppHelpMenu {
		return fmt.Errorf("unknown NSApplication menu role %q", role)
	}
	return m.do(func() error {
		if m.barPerWindow {
			return nil
		}
		n, err := m.synced(owner)
		if err != nil {
			return err
		}
		return m.whenShut(n, func() error {
			if n.find(sub.RID()) == nil {
				return fmt.Errorf("submenu %q is not part of menu %q", sub.ID(), owner.ID())
			}
			if n.roles == nil {
				n.roles = map[menu.NSAppMenuRole]uint64{}
			}
			n.roles[role] = sub.RID()
			if n != m.installed {
				return nil // AppKit takes only a submenu of the menu bar; install does it then
			}
			return m.applyRoles(n)
		})
	})
}

func (m *Menus) applyRoles(n *nativeMenu) error {
	var err error
	for role, rid := range n.roles {
		s, ok := n.find(rid).(*tauri.Submenu)
		switch {
		case !ok:
		case role == menu.NSAppWindowsMenu:
			err = errors.Join(err, s.SetAsWindowsMenuForNSApp())
		default:
			err = errors.Join(err, s.SetAsHelpMenuForNSApp())
		}
	}
	return err
}

func (n *nativeMenu) find(rid uint64) tauri.IsMenuItem {
	var walk func([]*menuNode) tauri.IsMenuItem
	walk = func(nodes []*menuNode) tauri.IsMenuItem {
		for _, x := range nodes {
			if x.item.RID() == rid {
				return x.port
			}
			if found := walk(x.children); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(n.nodes)
}

// DestroyMenu releases the native menu with this handle. The bar of a window goes with its window or
// with the next menu, as in the current backend.
func (m *Menus) DestroyMenu(handle uintptr) error {
	if handle == 0 {
		return nil
	}
	err := m.do(func() error {
		for p, n := range m.shared {
			if n.handle != handle {
				continue
			}
			delete(m.shared, p)
			return m.whenShut(n, func() error {
				var err error
				if m.installed == n { // the application keeps an empty bar, as in the current backend
					m.installed = nil
					err = m.fill(n, n.port, &n.nodes, nil)
				}
				m.close(n)
				return err
			})
		}
		return nil
	})
	if errors.Is(err, ErrStopped) || errors.Is(err, ErrNoApplication) {
		return nil // everything is released already
	}
	return err
}

func (m *Menus) close(n *nativeMenu) {
	if n == nil || n.port == nil {
		return
	}
	n.port.Forget()
	n.port.Close()
	n.port = nil
	m.closeNodes(n.nodes)
	n.nodes = nil
}

func (m *Menus) closeNodes(nodes []*menuNode) {
	for _, n := range nodes {
		m.closeNodes(n.children)
		n.port.Close()
		rid := n.item.RID()
		m.nodes[rid] = slices.DeleteFunc(m.nodes[rid], func(o *menuNode) bool { return o == n })
		if len(m.nodes[rid]) == 0 {
			delete(m.nodes, rid)
		}
	}
}

// A click may still be on its way through the event loop when the last owner closes the item.
func (m *Menus) dropClick(id string) {
	_ = m.app.push(&task{run: func() { delete(m.clicks, id) }, tidy: true})
}
