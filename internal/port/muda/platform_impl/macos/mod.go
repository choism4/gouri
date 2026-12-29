// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/macos/mod.rs: delegate, menu and menu item. The rest of
// that file is in mod_create.go, mod_action.go, mod_context_menu.go and mod_names.go.

package macos

import (
	"errors"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"

	"github.com/choism4/gouri/internal/port/muda"
)

// counter is COUNTER, the numbers of NSMenus.
var counter = muda.NewCounter()

var errNotOnMainThread = errors.New("can only create menu item on the main thread")

// Backend is a muda.PlatformBackend and a muda.IconBackend. It is used on the main thread only, apart
// from DispatchOnMainThread.
type Backend struct {
	kit appKit
	// muda 0.22 caps icon height instead of forcing an 18-point image.
	modernIcons bool
	// owners is the instance variable of each live MudaMenuItem. See the package comment.
	owners map[id]muda.PlatformItemRef
	// menuIDs is the instance variable of each live MudaMenuDelegate.
	menuIDs map[id]uint32
}

var (
	_ muda.PlatformBackend  = (*Backend)(nil)
	_ muda.IconBackend      = (*Backend)(nil)
	_ muda.PlatformMenu     = (*PlatformMenu)(nil)
	_ muda.PlatformMenuItem = (*PlatformMenuItem)(nil)
)

func newBackend(kit appKit) *Backend {
	return &Backend{kit: kit, owners: map[id]muda.PlatformItemRef{}, menuIDs: map[id]uint32{}}
}

// WithMuda022Icons selects the image rules for a Tauri 2.13 app.
// Native classes route callbacks through the same owner and delegate maps.
// Leave the shared backend and any Tauri 2.12 apps using it unchanged.
func (b *Backend) WithMuda022Icons() *Backend {
	view := *b
	view.modernIcons = true
	return &view
}

// DispatchOnMainThread is dispatch_on_main_thread, which runs fn on the thread of the caller, whatever its
// name says. Here fn runs at once on the main thread only, and later if the caller is on another one.
func (b *Backend) DispatchOnMainThread(fn func()) {
	if b.kit.isMainThread() {
		b.kit.pool(fn)
		return
	}
	b.kit.dispatchMain(fn)
}

// guard keeps a panic from unwinding through Objective-C.
func (b *Backend) guard(what string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("muda: panic in a menu callback", "callback", what, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	fn()
}

func (b *Backend) sharedApplication() id {
	return b.kit.send(b.kit.class("NSApplication"), "sharedApplication")
}

func (b *Backend) newNSMenu() id {
	return b.kit.send(b.kit.send(b.kit.class("NSMenu"), "alloc"), "init")
}

// nativeMenuDelegateDealloc is called by dealloc of MudaMenuDelegate.
func (b *Backend) nativeMenuDelegateDealloc(self id) { delete(b.menuIDs, self) }

// nsMenuRef owns an NSMenu and its delegate, which tells the number of the menu to
// resolveNSMenuForNSApp. NSMenu does not retain its delegate.
type nsMenuRef struct {
	b        *Backend
	id       uint32
	menu     id
	delegate id
}

// newNSMenuRef takes ownership of nsMenu.
func (b *Backend) newNSMenuRef(number uint32, nsMenu id) nsMenuRef {
	delegate := b.kit.send(b.kit.send(b.kit.class(classMenuDelegate), "alloc"), "init")
	b.menuIDs[delegate] = number
	b.kit.send(nsMenu, "setDelegate:", delegate)
	return nsMenuRef{b: b, id: number, menu: nsMenu, delegate: delegate}
}

func (r nsMenuRef) clone() nsMenuRef {
	r.b.kit.retain(r.menu)
	r.b.kit.retain(r.delegate)
	return r
}

// close is Drop. As upstream, closing any clone ends the tracking of the menu.
func (r nsMenuRef) close() {
	r.b.kit.send(r.menu, "cancelTrackingWithoutAnimation")
	r.b.kit.release(r.menu)
	r.b.kit.release(r.delegate)
}

// PlatformMenu is platform_impl::PlatformMenu.
type PlatformMenu struct {
	b      *Backend
	nsMenu nsMenuRef
}

// NewMenu is PlatformMenu::new. Off the main thread it returns an error, where upstream panics.
func (b *Backend) NewMenu() (muda.PlatformMenu, error) {
	if !b.kit.isMainThread() {
		return nil, errNotOnMainThread
	}
	m := &PlatformMenu{b: b}
	b.kit.pool(func() { m.nsMenu = b.newRootNSMenu() })
	return m, nil
}

func (b *Backend) newRootNSMenu() nsMenuRef {
	nsMenu := b.newNSMenu()
	b.kit.send(nsMenu, "setAutoenablesItems:", false)
	return b.newNSMenuRef(counter.Next(), nsMenu)
}

// addItem is the match of attach.
func (b *Backend) addItem(nsMenu, item id, op muda.AddOp) {
	if op.Kind == muda.AddOpInsert {
		b.kit.send(nsMenu, "insertItem:atIndex:", item, op.Position)
	} else {
		b.kit.send(nsMenu, "addItem:", item)
	}
}

// Attach adds an instance of item to the NSMenu.
func (m *PlatformMenu) Attach(item muda.MenuItemKind, op muda.AddOp) (err error) {
	m.b.kit.pool(func() {
		var nsMenuItem id
		if nsMenuItem, err = m.b.createNS(item, m.nsMenu.id); err != nil {
			return
		}
		m.b.addItem(m.nsMenu.menu, nsMenuItem, op)
		m.b.kit.release(nsMenuItem)
	})
	return err
}

// RemoveAt removes the instance of item at position.
func (m *PlatformMenu) RemoveAt(position int, item muda.MenuItemKind) {
	m.b.kit.pool(func() {
		withItem(item, func(p *PlatformMenuItem, children []muda.MenuItemKind) {
			p.removeInstanceForParentAtPosition(m.nsMenu, position, children)
		})
	})
}

// Destroy runs before the children are closed.
func (m *PlatformMenu) Destroy(children []muda.MenuItemKind) {
	m.b.kit.pool(func() {
		app := m.b.sharedApplication()
		if m.b.kit.send(app, "mainMenu") == m.nsMenu.menu {
			m.b.kit.send(app, "setMainMenu:", id(0))
		}
		removeChildrenInstancesForParent(m.nsMenu.id, children)
	})
}

// Close is Drop.
func (m *PlatformMenu) Close() { m.b.kit.pool(m.nsMenu.close) }

func (m *PlatformMenu) initForNSApp() {
	m.b.kit.pool(func() { m.b.kit.send(m.b.sharedApplication(), "setMainMenu:", m.nsMenu.menu) })
}

// removeForNSApp removes the menu bar, also if it is that of another menu. As upstream.
func (m *PlatformMenu) removeForNSApp() {
	m.b.kit.pool(func() { m.b.kit.send(m.b.sharedApplication(), "setMainMenu:", id(0)) })
}

// PlatformMenuItem is platform_impl::PlatformMenuItem, a child of a menu.
type PlatformMenuItem struct {
	b              *Backend
	click          muda.MenuItemAction
	isServicesMenu bool
	iconIsTemplate bool
	// nsMenuItems and nsMenus are the instances by the number of the parent NSMenu. nsMenus is nil unless
	// this is a submenu, and so is nsMenu.
	nsMenuItems map[uint32][]id
	nsMenus     map[uint32][]nsMenuRef
	nsMenu      *nsMenuRef
}

// NewMenuItem is PlatformMenuItem::new.
func (b *Backend) NewMenuItem(click muda.MenuItemAction) muda.PlatformMenuItem {
	return &PlatformMenuItem{b: b, click: click, nsMenuItems: map[uint32][]id{}}
}

// NewSubmenu is PlatformMenuItem::new_submenu. Off the main thread it returns an error, where upstream
// panics.
func (b *Backend) NewSubmenu(click muda.MenuItemAction) (muda.PlatformMenuItem, error) {
	if !b.kit.isMainThread() {
		return nil, errNotOnMainThread
	}
	p := &PlatformMenuItem{b: b, click: click, nsMenuItems: map[uint32][]id{}, nsMenus: map[uint32][]nsMenuRef{}}
	b.kit.pool(func() {
		nsMenu := b.newRootNSMenu()
		p.nsMenu = &nsMenu
	})
	return p, nil
}

func (p *PlatformMenuItem) isSubmenu() bool { return p.nsMenu != nil }

// byParent returns the values of m in order. Upstream iterates over a HashMap, in no particular order;
// here the parent with the smallest number comes first, which is the one that was created first.
func byParent[T any](m map[uint32][]T) (all []T) {
	for _, parent := range slices.Sorted(maps.Keys(m)) {
		all = append(all, m[parent]...)
	}
	return all
}

// Close is Drop of the fields.
func (p *PlatformMenuItem) Close() {
	p.b.kit.pool(func() {
		items, menus := byParent(p.nsMenuItems), byParent(p.nsMenus)
		p.nsMenuItems, p.nsMenus = nil, nil
		for _, item := range items {
			p.b.kit.release(item)
		}
		for _, menu := range menus {
			menu.close()
		}
		if p.nsMenu != nil {
			p.nsMenu.close()
		}
	})
}

// Destroy runs before the children are closed.
func (p *PlatformMenuItem) Destroy(children []muda.MenuItemKind) {
	if !p.isSubmenu() {
		return
	}
	p.b.kit.pool(func() {
		p.removeFromNSAppMenuSlots()

		var menuIDs []uint32
		for _, menu := range byParent(p.nsMenus) {
			menuIDs = append(menuIDs, menu.id)
		}
		for _, menuID := range append(menuIDs, p.nsMenu.id) {
			removeChildrenInstancesForParent(menuID, children)
		}
	})
}

// first calls fn with one of the instances, if there is one.
func (p *PlatformMenuItem) first(fn func(id)) (ok bool) {
	if items := byParent(p.nsMenuItems); len(items) > 0 {
		p.b.kit.pool(func() { fn(items[0]) })
		return true
	}
	return false
}

// each calls fn with every instance. It holds them, because fn may run code that closes a menu they are in,
// and gives all of them back if fn panics.
func (p *PlatformMenuItem) each(fn func(id)) {
	p.b.kit.pool(func() {
		items := byParent(p.nsMenuItems)
		for _, item := range items {
			p.b.kit.retain(item)
		}
		held := items
		defer func() {
			for _, item := range held {
				p.b.kit.release(item)
			}
		}()
		for len(held) > 0 {
			fn(held[0])
			item := held[0]
			held = held[1:]
			p.b.kit.release(item)
		}
	})
}

// Text returns the title of the native item.
func (p *PlatformMenuItem) Text() (text string, ok bool) {
	ok = p.first(func(item id) { text, _ = p.b.kit.goString(p.b.kit.send(item, "title")) })
	return text, ok
}

// SetText sets the title and removes styled text.
func (p *PlatformMenuItem) SetText(text string, _ *muda.MenuAccelerator) {
	title := stripMnemonic(text)
	p.each(func(item id) {
		p.b.kit.send(item, "setAttributedTitle:", id(0))
		p.setTitle(item, title)
	})
}

func (p *PlatformMenuItem) setTitle(item id, title string) {
	p.b.kit.send(item, "setTitle:", title)
	if submenu := p.b.kit.send(item, "submenu"); submenu != 0 {
		p.b.kit.send(submenu, "setTitle:", title)
	}
}

// SetStyledText sets the title and the parts that are shown instead of it.
func (p *PlatformMenuItem) SetStyledText(text string, parts []muda.StyledTextPart, _ *muda.MenuAccelerator) {
	title := stripMnemonic(text)
	p.b.kit.pool(func() {
		attributed := p.b.buildAttributedTitle(parts)
		defer p.b.kit.release(attributed)
		p.each(func(item id) {
			p.b.kit.send(item, "setAttributedTitle:", attributed)
			p.setTitle(item, title)
		})
	})
}

// IsEnabled asks the native item.
func (p *PlatformMenuItem) IsEnabled() (enabled, ok bool) {
	ok = p.first(func(item id) { enabled = p.b.kit.sendBool(item, "isEnabled") })
	return enabled, ok
}

// SetEnabled enables or disables the item.
func (p *PlatformMenuItem) SetEnabled(enabled bool) {
	p.each(func(item id) { p.b.kit.send(item, "setEnabled:", enabled) })
}

// SetAccelerator sets the shortcut. As upstream, nil leaves the native one as it is.
func (p *PlatformMenuItem) SetAccelerator(_ string, accelerator *muda.MenuAccelerator) error {
	if accelerator == nil {
		return nil
	}
	key, err := keyEquivalent(accelerator)
	// Gouri uses the zero value to check a shortcut before attaching the item.
	if err != nil || p.b == nil {
		return err
	}
	mask := uint64(modifierMask(accelerator))
	p.each(func(item id) {
		p.b.kit.send(item, "setKeyEquivalent:", key)
		p.b.kit.send(item, "setKeyEquivalentModifierMask:", mask)
	})
	return nil
}

const (
	stateOff = 0 // NSControlStateValueOff
	stateOn  = 1 // NSControlStateValueOn
)

// IsChecked asks the native item.
func (p *PlatformMenuItem) IsChecked() (checked, ok bool) {
	ok = p.first(func(item id) { checked = p.b.kit.sendInt(item, "state") == stateOn })
	return checked, ok
}

// SetChecked sets or removes the check mark.
func (p *PlatformMenuItem) SetChecked(checked bool) {
	state := stateOff
	if checked {
		state = stateOn
	}
	p.each(func(item id) { p.b.kit.send(item, "setState:", state) })
}

// SetIcon sets or removes the icon. The error is where upstream panics, for an icon that cannot be an
// image. The image is made first, once for all native items, so that all of them change or none.
func (p *PlatformMenuItem) SetIcon(icon *muda.IconType) error {
	return p.setIcon(icon, false)
}

func (p *PlatformMenuItem) SetIconTemplated(icon *muda.IconType) error {
	return p.setIcon(icon, true)
}

func (p *PlatformMenuItem) IconIsTemplate() bool { return p.iconIsTemplate }

func (p *PlatformMenuItem) setIcon(icon *muda.IconType, template bool) (err error) {
	// A detached item can be inserted into several menus later. Remember
	// the flag even if no NSMenuItem exists yet or the image is nil.
	if len(p.nsMenuItems) == 0 {
		p.iconIsTemplate = template
		return nil
	}
	p.b.kit.pool(func() {
		var nsImage id
		if nsImage, err = p.b.iconImage(icon, template); err != nil {
			return
		}
		defer p.b.kit.release(nsImage)
		p.iconIsTemplate = template
		p.each(func(item id) { p.b.kit.send(item, "setImage:", nsImage) })
	})
	return err
}

// withItem calls fn with the native side and the children of kind, and keeps both until fn returns.
func withItem(kind muda.MenuItemKind, fn func(p *PlatformMenuItem, children []muda.MenuItemKind)) {
	children := kind.Items()
	ref := kind.Platform()
	if p, ok := ref.Item().(*PlatformMenuItem); ok {
		fn(p, children)
	}
	ref.Close()
	for _, child := range children {
		child.Close()
	}
}

func removeChildrenInstancesForParent(parentID uint32, children []muda.MenuItemKind) {
	for _, child := range children {
		withItem(child, func(p *PlatformMenuItem, descendants []muda.MenuItemKind) {
			p.removeInstancesForParent(parentID, descendants)
		})
	}
}

func (b *Backend) removeServicesMenuForNSApp(nsItem id) {
	submenu := b.kit.send(nsItem, "submenu")
	if submenu == 0 {
		return
	}
	app := b.sharedApplication()
	if b.kit.send(app, "servicesMenu") == submenu {
		b.kit.send(app, "setServicesMenu:", id(0))
	}
}

// Attach adds an instance of item to every NSMenu of this submenu, or to none if it returns an error.
// Upstream leaves the item in the menus before the one that failed.
func (p *PlatformMenuItem) Attach(item muda.MenuItemKind, op muda.AddOp) (err error) {
	p.b.kit.pool(func() {
		type instance struct {
			menu   nsMenuRef
			nsItem id
		}
		var made []instance
		// No instance is added to nsMenus meanwhile, because p is borrowed. But some can go, with a menu that
		// is closed.
		for _, menu := range append(byParent(p.nsMenus), *p.nsMenu) {
			var nsMenuItem id
			if nsMenuItem, err = p.b.createNS(item, menu.id); err != nil {
				break
			}
			made = append(made, instance{menu, nsMenuItem})
			if p.hasMenu(menu.id) {
				p.b.kit.retain(menu.menu)
				p.b.addItem(menu.menu, nsMenuItem, op)
				p.b.kit.release(menu.menu)
			}
			p.b.kit.release(nsMenuItem)
		}
		// The removal of a menu does not know about item, which is no child yet. Taking one instance back can
		// make another menu go, so look again after each.
		for {
			i := slices.IndexFunc(made, func(in instance) bool { return err != nil || !p.hasMenu(in.menu.id) })
			if i < 0 {
				return
			}
			in := made[i]
			made = slices.Delete(made, i, i+1)
			withItem(item, func(child *PlatformMenuItem, children []muda.MenuItemKind) {
				child.takeBack(p, in.menu, in.nsItem, children)
			})
		}
	})
	return err
}

// takeBack removes an instance that parent.Attach made, wherever it is now. nsItem may be gone.
func (p *PlatformMenuItem) takeBack(parent *PlatformMenuItem, menu nsMenuRef, nsItem id, children []muda.MenuItemKind) {
	if !slices.Contains(p.nsMenuItems[menu.id], nsItem) {
		return
	}
	kit := p.b.kit
	kit.retain(nsItem)
	p.forgetInstance(menu.id, nsItem, children)
	if parent.hasMenu(menu.id) {
		kit.retain(menu.menu)
		if position := kit.sendInt(menu.menu, "indexOfItem:", nsItem); position >= 0 {
			kit.send(menu.menu, "removeItemAtIndex:", position)
		}
		kit.release(menu.menu)
	}
	kit.release(nsItem)
}

func (p *PlatformMenuItem) hasMenu(menuID uint32) bool {
	if p.nsMenu.id == menuID {
		return true
	}
	return slices.ContainsFunc(byParent(p.nsMenus), func(menu nsMenuRef) bool { return menu.id == menuID })
}

// RemoveAt removes the instances of item at position.
func (p *PlatformMenuItem) RemoveAt(position int, item muda.MenuItemKind) {
	p.b.kit.pool(func() {
		parentMenus := append(byParent(p.nsMenus), *p.nsMenu)
		for i := range parentMenus {
			parentMenus[i] = parentMenus[i].clone()
		}
		for _, parentMenu := range parentMenus {
			withItem(item, func(child *PlatformMenuItem, children []muda.MenuItemKind) {
				child.removeInstanceForParentAtPosition(parentMenu, position, children)
			})
			parentMenu.close()
		}
	})
}

func (p *PlatformMenuItem) removeInstanceForParentAtPosition(parentMenu nsMenuRef, position int, children []muda.MenuItemKind) {
	kit := p.b.kit
	nsItem := kit.send(parentMenu.menu, "itemAtIndex:", position)
	if nsItem == 0 {
		return
	}
	kit.retain(nsItem)
	p.forgetInstance(parentMenu.id, nsItem, children)
	kit.send(parentMenu.menu, "removeItemAtIndex:", position)
	kit.release(nsItem)
}

// forgetInstance gives up everything but the place of nsItem in its NSMenu.
func (p *PlatformMenuItem) forgetInstance(parentID uint32, nsItem id, children []muda.MenuItemKind) {
	if p.isServicesMenu {
		p.b.removeServicesMenuForNSApp(nsItem)
	}
	if p.isSubmenu() {
		p.removeNSMenuForParentItem(parentID, nsItem, children)
	}
	p.removeNSMenuItemForParent(parentID, nsItem)
}

func (p *PlatformMenuItem) removeNSMenuForParentItem(parentID uint32, nsItem id, children []muda.MenuItemKind) {
	nsSubmenu := p.b.kit.send(nsItem, "submenu")
	menus := p.nsMenus[parentID]
	index := slices.IndexFunc(menus, func(menu nsMenuRef) bool { return menu.menu == nsSubmenu })
	if index < 0 {
		return
	}
	removed := menus[index]
	if menus = slices.Delete(menus, index, index+1); len(menus) == 0 {
		delete(p.nsMenus, parentID)
	} else {
		p.nsMenus[parentID] = menus
	}
	removeChildrenInstancesForParent(removed.id, children)
	removed.close()
}

func (p *PlatformMenuItem) removeInstancesForParent(parentID uint32, children []muda.MenuItemKind) {
	items := p.nsMenuItems[parentID]
	delete(p.nsMenuItems, parentID)
	for _, item := range items {
		if p.isServicesMenu {
			p.b.removeServicesMenuForNSApp(item)
		}
		p.b.kit.release(item)
	}

	menus := p.nsMenus[parentID]
	delete(p.nsMenus, parentID)
	for _, menu := range menus {
		removeChildrenInstancesForParent(menu.id, children)
		menu.close()
	}
}

func (p *PlatformMenuItem) removeNSMenuItemForParent(parentID uint32, nsItem id) {
	items := p.nsMenuItems[parentID]
	index := slices.Index(items, nsItem)
	if index < 0 {
		return
	}
	if items = slices.Delete(items, index, index+1); len(items) == 0 {
		delete(p.nsMenuItems, parentID)
	} else {
		p.nsMenuItems[parentID] = items
	}
	p.b.kit.release(nsItem)
}

func (p *PlatformMenuItem) removeFromNSAppMenuSlots() {
	if len(p.nsMenus) == 0 {
		return
	}
	app := p.b.sharedApplication()
	ownsMenu := func(menu id) bool {
		return slices.ContainsFunc(byParent(p.nsMenus), func(owned nsMenuRef) bool { return owned.menu == menu })
	}
	if ownsMenu(p.b.kit.send(app, "windowsMenu")) {
		p.b.kit.send(app, "setWindowsMenu:", id(0))
	}
	if ownsMenu(p.b.kit.send(app, "helpMenu")) {
		p.b.kit.send(app, "setHelpMenu:", id(0))
	}
}

func (p *PlatformMenuItem) setAsMenuForNSApp(setter sel) {
	p.b.kit.pool(func() {
		if menu := p.resolveNSMenuForNSApp(); menu != 0 {
			p.b.kit.send(p.b.sharedApplication(), setter, menu)
		}
	})
}

func (p *PlatformMenuItem) setAsWindowsMenuForNSApp() { p.setAsMenuForNSApp("setWindowsMenu:") }
func (p *PlatformMenuItem) setAsHelpMenuForNSApp()    { p.setAsMenuForNSApp("setHelpMenu:") }

// resolveNSMenuForNSApp finds the NSMenu of this submenu that is in the menu bar, by the number that the
// delegate of the menu bar has. It returns 0 if there is none.
func (p *PlatformMenuItem) resolveNSMenuForNSApp() id {
	kit := p.b.kit
	mainMenu := kit.send(p.b.sharedApplication(), "mainMenu")
	if mainMenu == 0 {
		return 0
	}
	delegate := kit.send(mainMenu, "delegate")
	if delegate == 0 || !kit.sendBool(delegate, "isKindOfClass:", kit.class(classMenuDelegate)) {
		return 0
	}
	// A submenu can be in the same menu more than once. Take the first one.
	if menus := p.nsMenus[p.b.menuIDs[delegate]]; len(menus) > 0 {
		return menus[0].menu
	}
	return 0
}
