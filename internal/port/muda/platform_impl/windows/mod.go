// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/windows/mod.rs.

package windows

import (
	"log/slog"
	"maps"
	"slices"
	"strings"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
)

// counter gives out the command ids, which WM_COMMAND uses to say what was clicked.
var counter = muda.NewCounterWithStart(1000)

// Backend makes the native side of menus.
type Backend struct {
	sys      Sys
	dispatch func(func())
}

var (
	_ muda.PlatformBackend  = (*Backend)(nil)
	_ muda.IconBackend      = (*Backend)(nil)
	_ muda.PlatformMenu     = (*PlatformMenu)(nil)
	_ muda.PlatformMenuItem = (*PlatformMenuItem)(nil)
)

// NewBackend returns the backend for the calling thread. dispatch runs a function on that thread, now
// or later, and may be called from any goroutine.
func NewBackend(sys Sys, dispatch func(func())) *Backend {
	return &Backend{sys: sys, dispatch: dispatch}
}

// NewMenu implements muda.PlatformBackend.
func (b *Backend) NewMenu() (muda.PlatformMenu, error) {
	m, err := newPlatformMenu(b.sys)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// NewMenuItem implements muda.PlatformBackend.
func (b *Backend) NewMenuItem(action muda.MenuItemAction) muda.PlatformMenuItem {
	return newPlatformMenuItem(b.sys, action)
}

// NewSubmenu implements muda.PlatformBackend.
func (b *Backend) NewSubmenu(action muda.MenuItemAction) (muda.PlatformMenuItem, error) {
	i, err := newPlatformSubmenu(b.sys, action)
	if err != nil {
		return nil, err
	}
	return i, nil
}

// AppName implements muda.PlatformBackend. Only macOS asks.
func (b *Backend) AppName() (string, bool) { return "", false }

// DispatchOnMainThread is dispatch_on_main_thread. Upstream runs the function at once, on the calling
// thread, and says in a comment that it should not.
func (b *Backend) DispatchOnMainThread(fn func()) { b.dispatch(fn) }

// IconFromRGBA implements muda.IconBackend.
func (b *Backend) IconFromRGBA(rgba []byte, width, height uint32) (muda.PlatformIcon, muda.BadIcon) {
	return iconFromRGBA(b.sys, rgba, width, height)
}

// acceleratorTable is the accelerator table of a root menu, for all windows that have the menu. The
// items below the menu add and remove their own accelerators. The menu and every item in it own it.
type acceleratorTable struct {
	sys     Sys
	owners  int
	handle  HACCEL
	entries map[uint32]ACCEL
}

func (t *acceleratorTable) insert(id uint32, accel ACCEL) {
	t.entries[id] = accel
	t.rebuild()
}

func (t *acceleratorTable) remove(id uint32) {
	if _, ok := t.entries[id]; ok {
		delete(t.entries, id)
		t.rebuild()
	}
}

// rebuild puts older items first, so that of two items with the same accelerator the older one gets
// it. Upstream leaves that to the order of a HashMap.
func (t *acceleratorTable) rebuild() {
	if t.handle != 0 {
		t.sys.DestroyAcceleratorTable(t.handle)
	}
	t.handle = 0
	if len(t.entries) > 0 {
		var accels []ACCEL
		for _, id := range slices.Sorted(maps.Keys(t.entries)) {
			accels = append(accels, t.entries[id])
		}
		t.handle = t.sys.CreateAcceleratorTableW(accels)
	}
}

func (t *acceleratorTable) retain() *acceleratorTable {
	t.owners++
	return t
}

// release is the drop of an Rc. The last one is Drop.
func (t *acceleratorTable) release() {
	t.owners--
	if t.owners == 0 && t.handle != 0 {
		handle := t.handle
		t.handle = 0
		t.sys.DestroyAcceleratorTable(handle)
	}
}

// acceleratorTableRef is the membership of an item in the table of a root menu. count is the number of
// ways from that menu to the item, as an item can be in it several times, directly or through submenus.
// The ACCEL is inserted for the first and removed with the last.
type acceleratorTableRef struct {
	count uint
	table *acceleratorTable
}

// acceleratorTables is by the id of the root menu.
type acceleratorTables map[uint32]*acceleratorTableRef

// windowState is the state of a window that has a menu attached.
type windowState struct {
	window *window
	theme  muda.MenuTheme
}

// parentMenu is one place an item is in.
type parentMenu struct {
	menu *container
	// windows has the windows that show the menu. It is set only for the bar of a root menu, whose
	// items need a redraw after a change.
	windows *windowSet
}

// PlatformMenu is a root menu. It is a menu bar and a context menu, two menus with the same items.
type PlatformMenu struct {
	sys               Sys
	id                uint32
	hmenu             *container
	hpopupmenu        *container
	windows           *windowSet
	subclassedWindows subclassedWindows
	acceleratorTable  *acceleratorTable
	children          []muda.PlatformItemRef
	// data finds the menu again in the subclass procedure.
	data   uintptr
	closed bool
}

func newPlatformMenu(sys Sys) (*PlatformMenu, error) {
	hmenu, hpopupmenu, err := newContainers(sys)
	if err != nil {
		return nil, err
	}
	m := &PlatformMenu{
		sys:              sys,
		id:               counter.Next(),
		hmenu:            hmenu,
		hpopupmenu:       hpopupmenu,
		windows:          &windowSet{},
		acceleratorTable: &acceleratorTable{sys: sys, owners: 1, entries: map[uint32]ACCEL{}},
	}
	m.data = newSubclassTarget(m)
	return m, nil
}

// Close is Drop, and then the drop of the fields.
func (m *PlatformMenu) Close() {
	if m.closed {
		return
	}
	m.closed = true

	// 1. Remove the menu from all windows that have it.
	for _, w := range m.windows.drain() {
		if w.alive() {
			m.removeFromWindow(w)
		}
		w.release()
	}
	// 2. Detach the subclasses of context menus.
	for _, w := range m.subclassedWindows.drain() {
		if w.alive() {
			m.sys.RemoveWindowSubclass(w.hwnd, &menuSubclassProc, menuSubclassID)
		}
		w.release()
	}
	dropSubclassTarget(m.data)
	// 3. Remove the accelerator table from the children.
	removeAcceleratorTableFromChildren(m.id, m.children)
	// 4. Remove the items from both menus.
	for _, child := range m.children {
		id := platformItem(child).commandID()
		removeRow(m.hpopupmenu, id)
		removeRow(m.hmenu, id)
	}
	// 5. Forget both menus in the parents of the children.
	forgetContainer(m.hmenu, m.children)
	forgetContainer(m.hpopupmenu, m.children)
	// 6. Destroy both menus.
	m.hmenu.destroy()
	m.hpopupmenu.destroy()

	m.acceleratorTable.release()
	closeAll(&m.children)
}

func removeAcceleratorTableFromChildren(id uint32, children []muda.PlatformItemRef) {
	for _, ref := range children {
		child := platformItem(ref)
		if entry := child.acceleratorTables[id]; entry != nil {
			delete(child.acceleratorTables, id)
			entry.table.release()
		}
		removeAcceleratorTableFromChildren(id, child.children)
	}
}

func closeAll(refs *[]muda.PlatformItemRef) {
	all := *refs
	*refs = nil
	for _, ref := range all {
		ref.Close()
	}
}

// platformItem returns the native item of an open owner. Items of another backend cannot get here.
func platformItem(ref muda.PlatformItemRef) *PlatformMenuItem { return ref.Item().(*PlatformMenuItem) }

func (m *PlatformMenu) system() Sys { return m.sys }

// Haccel is haccel. Any change of an accelerator replaces the table, so ask for every message.
func (m *PlatformMenu) Haccel() HACCEL { return m.acceleratorTable.handle }

// Hpopupmenu is hpopupmenu.
func (m *PlatformMenu) Hpopupmenu() HMENU { return m.hpopupmenu.handle }

// InitForHwndWithTheme is init_for_hwnd_with_theme.
func (m *PlatformMenu) InitForHwndWithTheme(hwnd HWND, theme muda.MenuTheme) error {
	if m.windows.get(hwnd) != nil {
		return muda.ErrAlreadyInitialized
	}
	if err := m.hmenu.check(); err != nil {
		return err
	}
	w := watch(m.sys, hwnd)
	if w == nil {
		return ErrNotAWindowOfThisThread
	}
	defer w.release()
	m.windows.insert(w.retain(), windowState{theme: theme})
	m.AttachMenuSubclassForHwnd(hwnd)
	m.setMenu(w, m.hmenu)
	return nil
}

// InitForHwnd is init_for_hwnd.
func (m *PlatformMenu) InitForHwnd(hwnd HWND) error {
	return m.InitForHwndWithTheme(hwnd, muda.MenuThemeAuto)
}

// setMenu is SetMenu and DrawMenuBar, which upstream always calls together. menu is nil for none. Both
// calls send messages, in which the window may be destroyed. If the menu is changed again there,
// drawing once more does no harm. The caller has checked the menu.
func (m *PlatformMenu) setMenu(w *window, menu *container) {
	switch {
	case menu == nil:
		m.sys.SetMenu(w.hwnd, 0)
	case !menu.gone: // otherwise SetMenu would fail
		m.sys.SetMenu(w.hwnd, menu.handle)
	}
	if w.alive() {
		m.sys.DrawMenuBar(w.hwnd)
	}
}

// RemoveForHwnd is remove_for_hwnd.
func (m *PlatformMenu) RemoveForHwnd(hwnd HWND) error {
	w := m.windows.remove(hwnd)
	if w == nil {
		return muda.ErrNotInitialized
	}
	defer w.release()
	m.removeFromWindow(w)
	return nil
}

// removeFromWindow is remove_from_hwnd.
func (m *PlatformMenu) removeFromWindow(w *window) {
	m.DetachMenuSubclassFromHwnd(w.hwnd)
	m.setMenu(w, nil)
}

// AttachMenuSubclassForHwnd is attach_menu_subclass_for_hwnd. A window has one subclass for all root
// menus. A second menu takes it over, and the first gets no more messages from the window.
func (m *PlatformMenu) AttachMenuSubclassForHwnd(hwnd HWND) {
	attachSubclass(m.sys, hwnd, menuSubclassID, m.data, &m.subclassedWindows)
}

// DetachMenuSubclassFromHwnd is detach_menu_subclass_from_hwnd. It also detaches the subclass if
// another root menu has taken it over.
func (m *PlatformMenu) DetachMenuSubclassFromHwnd(hwnd HWND) {
	m.sys.RemoveWindowSubclass(hwnd, &menuSubclassProc, menuSubclassID)
	m.subclassedWindows.remove(hwnd)
}

func attachSubclass(sys Sys, hwnd HWND, id, data uintptr, subclassed *subclassedWindows) {
	w := watch(sys, hwnd)
	if w == nil {
		return // the subclass would be refused too
	}
	if sys.SetWindowSubclass(hwnd, &menuSubclassProc, id, data) {
		subclassed.insert(w)
	} else {
		w.release()
	}
}

// HideForHwnd is hide_for_hwnd.
func (m *PlatformMenu) HideForHwnd(hwnd HWND) error { return m.showOrHide(hwnd, nil) }

// ShowForHwnd is show_for_hwnd.
func (m *PlatformMenu) ShowForHwnd(hwnd HWND) error { return m.showOrHide(hwnd, m.hmenu) }

func (m *PlatformMenu) showOrHide(hwnd HWND, menu *container) error {
	state := m.windows.get(hwnd)
	if state == nil {
		return muda.ErrNotInitialized
	}
	if menu != nil {
		if err := menu.check(); err != nil {
			return err
		}
	}
	w := state.window.retain()
	defer w.release()
	m.setMenu(w, menu)
	return nil
}

// IsVisibleOnHwnd is is_visible_on_hwnd. It is also true if the window shows another menu.
func (m *PlatformMenu) IsVisibleOnHwnd(hwnd HWND) bool {
	return m.windows.get(hwnd) != nil && m.sys.GetMenu(hwnd) != 0
}

// ShowContextMenu is show_context_menu. It returns when the menu is closed again, with an owner of the
// selected item if there is one.
func (m *PlatformMenu) ShowContextMenu(w *window, position dpi.Position) (muda.PlatformItemRef, bool) {
	id, ok := showContextMenu(m.sys, w, m.hpopupmenu, position)
	if !ok {
		return muda.PlatformItemRef{}, false
	}
	return findByID(id, m.children)
}

// SetThemeForHwnd is set_theme_for_hwnd. The message goes to the menu that has the subclass of the
// window now.
func (m *PlatformMenu) SetThemeForHwnd(hwnd HWND, theme muda.MenuTheme) error {
	if m.windows.get(hwnd) == nil {
		return muda.ErrNotInitialized
	}
	m.sys.SendMessageW(hwnd, menuUpdateTheme, 0, uintptr(theme))
	return nil
}

// Attach is attach.
func (m *PlatformMenu) Attach(item muda.MenuItemKind, op muda.AddOp) error {
	return attachItem(m.sys, m.hmenu, m.hpopupmenu, m.windows, m.acceleratorTables(), &m.children, item, op)
}

// RemoveAt is remove_at.
func (m *PlatformMenu) RemoveAt(position int, _ muda.MenuItemKind) {
	ref := m.children[position]
	defer ref.Close()
	m.children = slices.Delete(m.children, position, position+1)
	child := platformItem(ref)
	child.removeRows(m.hmenu, m.hpopupmenu)

	m.redrawMenuBars()

	forgetOneParent(m.hmenu, &child.parents)
	forgetOneParent(m.hpopupmenu, &child.parents)
	unregisterAcceleratorTablesFromSubtree(child, m.acceleratorTables())
}

// Destroy does nothing: upstream has it on macOS and GTK only.
func (m *PlatformMenu) Destroy([]muda.MenuItemKind) {}

func (m *PlatformMenu) acceleratorTables() acceleratorTables {
	return acceleratorTables{m.id: {count: 1, table: m.acceleratorTable}}
}

func (m *PlatformMenu) redrawMenuBars() { redraw(m.sys, m.windows) }

func redraw(sys Sys, windows *windowSet) {
	windows.each(func(w *window) { sys.DrawMenuBar(w.hwnd) })
}

// removeRow removes the row of an item. Windows also looks in the submenus of menu, and before the rows
// that follow them. So if the item is in one of those too, it may be that row which disappears.
func removeRow(menu *container, id uint32) {
	if menu.alive() {
		menu.sys.RemoveMenu(menu.handle, id, MF_BYCOMMAND)
	}
}

// removeRows removes the rows of the item from the two menus. If Windows does not tell the tag of one, the
// row stays there until the menu is destroyed, and so does its bitmap, of which the menu is an owner then.
func (i *PlatformMenuItem) removeRows(menus ...*container) {
	for _, menu := range menus {
		if err := menu.check(); err != nil {
			slog.Error("muda: a row stays in a menu", "menu", menu.handle, "error", err)
			menu.bitmaps = append(menu.bitmaps, i.hbitmap.retain())
		} else if !menu.gone {
			i.sys.RemoveMenu(menu.handle, i.commandID(), MF_BYCOMMAND)
		}
	}
}

// PlatformMenuItem is an item or a submenu. It can be in several menus, and several times in one.
type PlatformMenuItem struct {
	sys Sys
	id  uint32
	// click is what a click does.
	click             muda.MenuItemAction
	parents           []parentMenu
	acceleratorTables acceleratorTables
	accel             *ACCEL
	hbitmap           *ownedBitmap
	subclassedWindows subclassedWindows
	closed            bool

	// The rest is for submenus. hmenu is what the row of this item opens, in every menu it is in.
	isSubmenu  bool
	hmenu      *container
	hpopupmenu *container
	children   []muda.PlatformItemRef
	data       uintptr
}

func newPlatformMenuItem(sys Sys, click muda.MenuItemAction) *PlatformMenuItem {
	return &PlatformMenuItem{sys: sys, id: counter.Next(), click: click, acceleratorTables: acceleratorTables{}}
}

func newPlatformSubmenu(sys Sys, click muda.MenuItemAction) (*PlatformMenuItem, error) {
	hmenu, hpopupmenu, err := newContainers(sys)
	if err != nil {
		return nil, err
	}
	i := newPlatformMenuItem(sys, click)
	i.isSubmenu, i.hmenu, i.hpopupmenu = true, hmenu, hpopupmenu
	i.data = newSubclassTarget(i)
	return i, nil
}

// Close is Drop, and then the drop of the fields.
func (i *PlatformMenuItem) Close() {
	if i.closed {
		return
	}
	i.closed = true

	// 1. Detach the subclasses.
	for _, w := range i.subclassedWindows.drain() {
		if w.alive() {
			i.sys.RemoveWindowSubclass(w.hwnd, &menuSubclassProc, submenuSubclassID)
		}
		w.release()
	}
	id := i.commandID()
	if i.isSubmenu {
		dropSubclassTarget(i.data)
		// 2. Remove the items from both menus.
		for _, child := range i.children {
			id := platformItem(child).commandID()
			removeRow(i.hmenu, id)
			removeRow(i.hpopupmenu, id)
		}
		// 3. Forget both menus in the parents of the children.
		forgetContainer(i.hmenu, i.children)
		forgetContainer(i.hpopupmenu, i.children)
		// 4. Destroy both menus.
		i.hmenu.destroy()
		i.hpopupmenu.destroy()
	}
	// 5. Remove the item from all accelerator tables it is in.
	tables := i.acceleratorTables
	i.acceleratorTables = nil
	for _, entry := range tables.sorted() {
		entry.table.remove(id)
	}

	for _, entry := range tables.sorted() {
		entry.table.release()
	}
	i.hbitmap.close()
	closeAll(&i.children)
}

func (t acceleratorTables) sorted() (out []*acceleratorTableRef) {
	for _, id := range slices.Sorted(maps.Keys(t)) {
		out = append(out, t[id])
	}
	return out
}

// commandID is id: how Windows finds the row of this item in a menu. That of a submenu is the menu it
// opens, because MF_POPUP takes that for the id.
func (i *PlatformMenuItem) commandID() uint32 {
	if i.hmenu == nil || i.hmenu.handle == 0 {
		return i.id
	}
	return uint32(i.hmenu.handle)
}

// menuItemString reads the text of a row, with what follows the tab. count is without the zero.
func menuItemString(sys Sys, menu HMENU, item uint32, byPosition bool) (text []uint16, count uint32, ok bool) {
	info := MENUITEMINFOW{CbSize: menuItemInfoSize, FMask: MIIM_STRING}
	if !sys.GetMenuItemInfoW(menu, item, byPosition, &info) {
		return nil, 0, false
	}
	info.Cch++
	text = make([]uint16, info.Cch)
	info.DwTypeData = &text[0]
	if !sys.GetMenuItemInfoW(menu, item, byPosition, &info) {
		return nil, 0, false
	}
	return text, info.Cch, true
}

const menuItemInfoSize = uint32(unsafe.Sizeof(MENUITEMINFOW{}))

// Text is text. The accelerator follows a tab, so a text with a tab ends there.
func (i *PlatformMenuItem) Text() (string, bool) {
	if len(i.parents) == 0 || !i.parents[0].menu.alive() {
		return "", false
	}
	text, _, ok := menuItemString(i.sys, i.parents[0].menu.handle, i.commandID(), false)
	if !ok {
		return "", false
	}
	label, _, _ := strings.Cut(decodeWide(text), "\t")
	return label, true
}

// label is what a row shows.
func label(text string, accelerator *muda.MenuAccelerator) []uint16 {
	if accelerator != nil {
		text += "\t" + displayAccelerator(accelerator)
	}
	return encodeWide(text)
}

// SetText is set_text.
func (i *PlatformMenuItem) SetText(text string, accelerator *muda.MenuAccelerator) {
	i.setItemInfo(&MENUITEMINFOW{CbSize: menuItemInfoSize, FMask: MIIM_STRING, DwTypeData: &label(text, accelerator)[0]})
	i.redrawMenuBars()
}

// eachParent calls fn for every menu the item is in. fn must not make a call that sends messages.
func (i *PlatformMenuItem) eachParent(fn func(menu HMENU)) {
	for _, parent := range i.parents {
		if parent.menu.alive() {
			fn(parent.menu.handle)
		}
	}
}

func (i *PlatformMenuItem) setItemInfo(info *MENUITEMINFOW) {
	i.eachParent(func(menu HMENU) { i.sys.SetMenuItemInfoW(menu, i.commandID(), false, info) })
}

// SetStyledText is set_styled_text. Windows menus have no styles.
func (i *PlatformMenuItem) SetStyledText(text string, _ []muda.StyledTextPart, accelerator *muda.MenuAccelerator) {
	i.SetText(text, accelerator)
}

func (i *PlatformMenuItem) state() (uint32, bool) {
	if len(i.parents) == 0 || !i.parents[0].menu.alive() {
		return 0, false
	}
	info := MENUITEMINFOW{CbSize: menuItemInfoSize, FMask: MIIM_STATE}
	if !i.sys.GetMenuItemInfoW(i.parents[0].menu.handle, i.commandID(), false, &info) {
		return 0, false
	}
	return info.FState, true
}

// IsEnabled is is_enabled.
func (i *PlatformMenuItem) IsEnabled() (bool, bool) {
	state, ok := i.state()
	return ok && state&MFS_DISABLED == 0, ok
}

// SetEnabled is set_enabled. A disabled item is not gray then, unlike one that was attached disabled.
func (i *PlatformMenuItem) SetEnabled(enabled bool) {
	flag := uint32(MF_ENABLED)
	if !enabled {
		flag = MF_DISABLED
	}
	i.eachParent(func(menu HMENU) { i.sys.EnableMenuItem(menu, i.commandID(), flag) })
	i.redrawMenuBars()
}

// IsChecked is is_checked.
func (i *PlatformMenuItem) IsChecked() (bool, bool) {
	state, ok := i.state()
	return state&MFS_CHECKED != 0, ok
}

// SetChecked is set_checked.
func (i *PlatformMenuItem) SetChecked(checked bool) {
	flag := uint32(MF_UNCHECKED)
	if checked {
		flag = MF_CHECKED
	}
	i.eachParent(func(menu HMENU) { i.sys.CheckMenuItem(menu, i.commandID(), flag) })
	i.redrawMenuBars()
}

// SetAccelerator is set_accelerator. An accelerator that Windows cannot have changes nothing.
func (i *PlatformMenuItem) SetAccelerator(text string, accelerator *muda.MenuAccelerator) error {
	id := i.commandID()
	accel, err := optionalAccel(i.sys, accelerator, id)
	if err != nil {
		return err
	}
	i.SetText(text, accelerator)
	i.accel = accel
	for _, entry := range i.acceleratorTables.sorted() {
		if accel != nil {
			entry.table.insert(id, *accel)
		} else {
			entry.table.remove(id)
		}
	}
	return nil
}

func optionalAccel(sys Sys, accelerator *muda.MenuAccelerator, id uint32) (*ACCEL, error) {
	if accelerator == nil {
		return nil, nil
	}
	accel, err := toAccel(sys, accelerator, uint16(id))
	if err != nil {
		return nil, err
	}
	return &accel, nil
}

func (i *PlatformMenuItem) redrawMenuBars() {
	for _, parent := range slices.Clone(i.parents) {
		if parent.windows != nil {
			redraw(i.sys, parent.windows)
		}
	}
}

// SetIcon is set_icon. An icon that Windows cannot use is not shown, without an error, as upstream. The
// menus refer to the old bitmap until they have the new one, so none may be left out: every menu is looked
// at before anything changes, and not again.
func (i *PlatformMenuItem) SetIcon(icon *muda.IconType) error {
	for _, parent := range i.parents {
		if err := parent.menu.check(); err != nil {
			return err
		}
	}
	bitmap := i.createHBITMAP(icon)
	info := createIconItemInfo(bitmap.get())
	for _, parent := range i.parents {
		if !parent.menu.gone {
			i.sys.SetMenuItemInfoW(parent.menu.handle, i.commandID(), false, info)
		}
	}
	old := i.hbitmap
	i.hbitmap = bitmap
	old.close()
	i.redrawMenuBars()
	return nil
}

func (i *PlatformMenuItem) createHBITMAP(icon *muda.IconType) *ownedBitmap {
	switch {
	case icon == nil:
	case icon.Custom != nil:
		if inner, ok := icon.Custom.Inner().(*PlatformIcon); ok {
			return newOwnedBitmap(i.sys, inner.toHBITMAP())
		}
	case icon.Native != nil:
		return newOwnedBitmap(i.sys, nativeIconHBITMAP(i.sys, *icon.Native))
	}
	return nil
}

// Attach is attach. The shared code calls it for submenus only.
func (i *PlatformMenuItem) Attach(item muda.MenuItemKind, op muda.AddOp) error {
	return attachItem(i.sys, i.hmenu, i.hpopupmenu, nil, i.acceleratorTables, &i.children, item, op)
}

// RemoveAt is remove_at.
func (i *PlatformMenuItem) RemoveAt(position int, _ muda.MenuItemKind) {
	if !i.isSubmenu {
		return
	}
	ref := i.children[position]
	defer ref.Close()
	i.children = slices.Delete(i.children, position, position+1)
	child := platformItem(ref)
	child.removeRows(i.hmenu, i.hpopupmenu)

	forgetOneParent(i.hmenu, &child.parents)
	forgetOneParent(i.hpopupmenu, &child.parents)
	unregisterAcceleratorTablesFromSubtree(child, i.acceleratorTables)
}

// Destroy does nothing: upstream has it on macOS and GTK only.
func (i *PlatformMenuItem) Destroy([]muda.MenuItemKind) {}

func (i *PlatformMenuItem) system() Sys { return i.sys }

// Hpopupmenu is hpopupmenu.
func (i *PlatformMenuItem) Hpopupmenu() HMENU { return i.hpopupmenu.handle }

// ShowContextMenu is show_context_menu. See PlatformMenu.ShowContextMenu.
func (i *PlatformMenuItem) ShowContextMenu(w *window, position dpi.Position) (muda.PlatformItemRef, bool) {
	id, ok := showContextMenu(i.sys, w, i.hpopupmenu, position)
	if !ok {
		return muda.PlatformItemRef{}, false
	}
	return findByID(id, i.children)
}

// AttachMenuSubclassForHwnd is attach_menu_subclass_for_hwnd. All submenus share one subclass of a
// window, another one than root menus.
func (i *PlatformMenuItem) AttachMenuSubclassForHwnd(hwnd HWND) {
	attachSubclass(i.sys, hwnd, submenuSubclassID, i.data, &i.subclassedWindows)
}

// DetachMenuSubclassFromHwnd is detach_menu_subclass_from_hwnd.
func (i *PlatformMenuItem) DetachMenuSubclassFromHwnd(hwnd HWND) {
	i.sys.RemoveWindowSubclass(hwnd, &menuSubclassProc, submenuSubclassID)
	i.subclassedWindows.remove(hwnd)
}

// attachItem is attach_item and the end of attach, which adds the child to the list. Upstream draws the
// menu bars before it knows the new parent. That is last here, because a handler may click on
// the item meanwhile.
func attachItem(sys Sys, hmenu, hpopupmenu *container, windows *windowSet, tables acceleratorTables, children *[]muda.PlatformItemRef, item muda.MenuItemKind, op muda.AddOp) error {
	ref := item.Platform()
	child := platformItem(ref)
	// Nothing sends a message before the redraw at the end, so one look at the menus is enough.
	for _, menu := range []*container{hmenu, hpopupmenu, child.hmenu} {
		if menu == nil { // of an item
			continue
		}
		if err := menu.check(); err != nil {
			ref.Close()
			return err
		}
	}
	args := item.PlatformAttachArgs()
	defer args.Close()

	id := child.commandID()
	flags := uint32(MF_STRING)
	switch item := item.(type) {
	case muda.MenuItemKindSubmenu:
		// With the number of a menu that is gone, Windows makes an ordinary row, unless another
		// menu has that number now. It would open that menu.
		if !child.hmenu.gone {
			flags = MF_POPUP
		}
	case muda.MenuItemKindPredefined:
		itemType := item.Item.ItemType()
		if itemType.Kind == muda.PredefinedSeparator {
			flags = MF_SEPARATOR
		}
		itemType.Close()
	}
	if !args.Enabled {
		flags |= MF_GRAYED
	}
	if args.Checked {
		flags |= MF_CHECKED
	}
	text := label(args.Text, args.Accelerator)

	accel, err := optionalAccel(sys, args.Accelerator, id)
	if err != nil {
		ref.Close()
		return err
	}
	child.accel = accel

	registerAcceleratorTablesForSubtree(child, tables)

	insertInto(hmenu, op, flags, id, text)
	insertInto(hpopupmenu, op, flags, id, text)

	if args.Icon != nil {
		if child.hbitmap == nil {
			child.hbitmap = child.createHBITMAP(args.Icon)
		}
		info := createIconItemInfo(child.hbitmap.get())
		for _, menu := range []*container{hmenu, hpopupmenu} {
			if !menu.gone {
				sys.SetMenuItemInfoW(menu.handle, id, false, info)
			}
		}
	}

	child.parents = append(child.parents, parentMenu{menu: hmenu, windows: windows}, parentMenu{menu: hpopupmenu})
	if op.Kind == muda.AddOpAppend {
		*children = append(*children, ref)
	} else {
		*children = slices.Insert(*children, op.Position, ref)
	}

	if windows != nil {
		redraw(sys, windows)
	}
	return nil
}

// insertInto inserts a row. The caller has checked the menu.
func insertInto(menu *container, op muda.AddOp, flags, id uint32, text []uint16) {
	switch {
	case menu.gone:
	case op.Kind == muda.AddOpAppend:
		menu.sys.AppendMenuW(menu.handle, flags, uintptr(id), text)
	default:
		menu.sys.InsertMenuW(menu.handle, uint32(op.Position), flags|MF_BYPOSITION, uintptr(id), text)
	}
}

func registerAcceleratorTablesForSubtree(child *PlatformMenuItem, tables acceleratorTables) {
	id := child.commandID()
	for menuID, parentEntry := range tables {
		entry := child.acceleratorTables[menuID]
		if entry == nil {
			entry = &acceleratorTableRef{table: parentEntry.table.retain()}
			child.acceleratorTables[menuID] = entry
		}
		if entry.count == 0 && child.accel != nil {
			parentEntry.table.insert(id, *child.accel)
		}
		entry.count += parentEntry.count
	}
	for _, grandchild := range child.children {
		registerAcceleratorTablesForSubtree(platformItem(grandchild), tables)
	}
}

func unregisterAcceleratorTablesFromSubtree(child *PlatformMenuItem, tables acceleratorTables) {
	id := child.commandID()
	for menuID, parentEntry := range tables {
		entry := child.acceleratorTables[menuID]
		if entry == nil {
			continue
		}
		entry.count -= min(entry.count, parentEntry.count)
		if entry.count == 0 {
			delete(child.acceleratorTables, menuID)
			entry.table.remove(id)
			entry.table.release()
		}
	}
	for _, grandchild := range child.children {
		unregisterAcceleratorTablesFromSubtree(platformItem(grandchild), tables)
	}
}

// forgetContainer removes all entries of menu from the parents of children.
func forgetContainer(menu *container, children []muda.PlatformItemRef) {
	for _, ref := range children {
		child := platformItem(ref)
		child.parents = slices.DeleteFunc(child.parents, func(p parentMenu) bool { return p.menu == menu })
	}
}

// forgetOneParent removes one entry of menu, because the item may be in it more than once.
func forgetOneParent(menu *container, parents *[]parentMenu) {
	if i := slices.IndexFunc(*parents, func(p parentMenu) bool { return p.menu == menu }); i >= 0 {
		*parents = slices.Delete(*parents, i, i+1)
	}
}

// findByID returns an owner of the item with the command id, looking into submenus on the way.
func findByID(id uint32, children []muda.PlatformItemRef) (muda.PlatformItemRef, bool) {
	for _, ref := range children {
		item := platformItem(ref)
		if item.id == id {
			return ref.Clone(), true
		}
		if found, ok := findByID(id, item.children); ok {
			return found, true
		}
	}
	return muda.PlatformItemRef{}, false
}

// showContextMenu shows menu at position, or where the cursor is if that is nil, and waits for a
// selection or the end.
//
// SetForegroundWindow and TrackPopupMenu dispatch messages, in which the window may be destroyed. The
// caller owns w and the menu.
func showContextMenu(sys Sys, w *window, menu *container, position dpi.Position) (uint32, bool) {
	hwnd := w.hwnd
	var pt POINT
	if position != nil {
		physical, err := position.ToPhysicalI32(dpiToScaleFactor(hwndDPI(sys, hwnd)))
		if err != nil { // upstream panics
			slog.Error("muda: no position for the context menu", "error", err)
			return 0, false
		}
		pt = POINT{X: physical.X, Y: physical.Y}
		sys.ClientToScreen(hwnd, &pt)
	} else {
		sys.GetCursorPos(&pt)
	}

	sys.SetForegroundWindow(hwnd)
	if !w.alive() || !menu.alive() {
		return 0, false
	}
	result := sys.TrackPopupMenu(menu.handle, TPM_LEFTALIGN|TPM_RETURNCMD, pt.X, pt.Y, hwnd)
	if result <= 0 {
		return 0, false
	}
	return uint32(result), true
}

func createIconItemInfo(bitmap HBITMAP) *MENUITEMINFOW {
	return &MENUITEMINFOW{CbSize: menuItemInfoSize, FMask: MIIM_BITMAP, HbmpItem: bitmap}
}

// LoadStockIcon implements muda::NativeIcon::to_hicon. The caller owns
// the returned HICON. Zero means the system has no stock equivalent.
func LoadStockIcon(sys interface {
	SHGetStockIconInfo(int32, uint32) (HICON, HRESULT)
}, icon muda.NativeIconValue) HICON {
	id, ok := stockIconID(icon)
	if !ok {
		return 0
	}
	handle, hr := sys.SHGetStockIconInfo(id, SHGSI_ICON|SHGSI_SMALLICON)
	if hr < 0 || handle == 0 {
		return 0
	}
	return handle
}

// nativeIconHBITMAP returns 0 for icons that Windows does not have.
func nativeIconHBITMAP(sys Sys, icon muda.NativeIconValue) HBITMAP {
	handle := LoadStockIcon(sys, icon)
	if handle == 0 {
		return 0
	}
	native := &PlatformIcon{sys: sys, handle: handle}
	defer native.Close()
	return native.toHBITMAP()
}

func stockIconID(icon muda.NativeIconValue) (int32, bool) {
	var id int32
	switch icon.Kind {
	case muda.NativeIconAdvanced, muda.NativeIconPreferencesGeneral:
		id = SIID_SETTINGS
	case muda.NativeIconCaution:
		id = SIID_WARNING
	case muda.NativeIconComputer:
		id = SIID_DESKTOPPC
	case muda.NativeIconEveryone, muda.NativeIconUser, muda.NativeIconUserAccounts,
		muda.NativeIconUserGroup, muda.NativeIconUserGuest:
		id = SIID_USERS
	case muda.NativeIconFolder:
		id = SIID_FOLDER
	case muda.NativeIconFolderBurnable:
		id = SIID_STUFFEDFOLDER
	case muda.NativeIconFolderSmart:
		id = SIID_FOLDER
	case muda.NativeIconFollowLinkFreestanding:
		id = SIID_LINK
	case muda.NativeIconHome:
		id = SIID_FOLDER
	case muda.NativeIconInfo:
		id = SIID_INFO
	case muda.NativeIconInvalidDataFreestanding:
		id = SIID_ERROR
	case muda.NativeIconLockLocked:
		id = SIID_LOCK
	case muda.NativeIconLockUnlocked:
		id = SIID_KEY
	case muda.NativeIconMobileMe:
		id = SIID_WORLD
	case muda.NativeIconMultipleDocuments:
		id = SIID_MIXEDFILES
	case muda.NativeIconNetwork:
		id = SIID_MYNETWORK
	case muda.NativeIconQuickLook:
		id = SIID_FIND
	case muda.NativeIconRemove:
		id = SIID_DELETE
	case muda.NativeIconRevealFreestanding:
		id = SIID_FOLDEROPEN
	case muda.NativeIconShare:
		id = SIID_SHARE
	case muda.NativeIconTrashEmpty:
		id = SIID_RECYCLER
	case muda.NativeIconTrashFull:
		id = SIID_RECYCLERFULL
	case muda.NativeIconRaw:
		id = icon.RawID
	default:
		return 0, false
	}
	return id, id >= 0 && id < SIID_MAX_ICONS
}

const (
	menuSubclassID    = 200
	menuUpdateTheme   = 201
	submenuSubclassID = 202
)

var menuSubclassProc SubclassProc

func init() { menuSubclassProc.Fn = menuSubclassProcFn }

// menuSubclassProcFn is menu_subclass_proc. Upstream gets the address of the menu. Here the menu may be
// closed in any call that sends a message, so it is looked up again after each.
func menuSubclassProcFn(sys Sys, hwnd HWND, msg uint32, wparam, lparam, uidSubclass, data uintptr) uintptr {
	forward := func() uintptr { return sys.DefSubclassProc(hwnd, msg, wparam, lparam) }
	target := subclassTarget(data)
	menu, _ := target.(*PlatformMenu)
	item, _ := target.(*PlatformMenuItem)

	switch {
	case target == nil:
		return forward()

	case msg == WM_NCDESTROY:
		if menu != nil {
			if w := menu.windows.remove(hwnd); w != nil {
				w.release()
			}
			menu.subclassedWindows.remove(hwnd)
		} else {
			item.subclassedWindows.remove(hwnd)
		}
		return forward()

	case msg == menuUpdateTheme && uidSubclass == menuSubclassID:
		if w := watch(sys, hwnd); w != nil {
			menu.windows.insert(w, windowState{theme: muda.MenuTheme(lparam)})
		}
		// Pretend that the window is activated or deactivated and back, so that Windows draws the
		// menu bar with the new theme.
		first, second := uintptr(1), uintptr(0)
		if sys.GetActiveWindow() == hwnd {
			first, second = 0, 1
		}
		sys.PostMessageW(hwnd, WM_NCACTIVATE, first, 0)
		sys.PostMessageW(hwnd, WM_NCACTIVATE, second, 0)
		return 0

	case msg == WM_COMMAND:
		id := uint32(loword(uint32(wparam)))
		children := item.childrenOrNil()
		if menu != nil {
			children = menu.children
		}
		selected, ok := findByID(id, children)
		if !ok {
			return forward()
		}
		defer selected.Close()
		w := watch(sys, hwnd)
		if w == nil {
			return forward()
		}
		defer w.release()
		handleItemActivate(w, selected)
		return 0

	case (msg == WM_UAHDRAWMENUITEM || msg == WM_UAHDRAWMENU) && uidSubclass == menuSubclassID:
		if !menu.shouldUseDark(hwnd) {
			return forward()
		}
		draw(sys, hwnd, msg, lparam)
		return 0

	case (msg == WM_NCACTIVATE || msg == WM_NCPAINT) && uidSubclass == menuSubclassID:
		w := watch(sys, hwnd)
		if w == nil {
			return forward()
		}
		defer w.release()
		result := forward() // draws the menu bar, so it comes first
		if menu, ok := subclassTarget(data).(*PlatformMenu); ok && w.alive() && menu.shouldUseDark(hwnd) {
			draw(sys, hwnd, msg, lparam)
		}
		return result
	}
	return forward()
}

func (i *PlatformMenuItem) childrenOrNil() []muda.PlatformItemRef {
	if i == nil {
		return nil
	}
	return i.children
}

// shouldUseDark is MenuTheme::should_use_dark for the theme of the window.
func (m *PlatformMenu) shouldUseDark(hwnd HWND) bool {
	theme := muda.MenuThemeAuto
	if state := m.windows.get(hwnd); state != nil {
		theme = state.theme
	}
	return theme == muda.MenuThemeDark || theme == muda.MenuThemeAuto && shouldUseDarkMode(m.sys, hwnd)
}

// dispatchSelection is dispatch_selection: it does what a click on the item does, and closes the owner.
// It is separate from ShowContextMenu, so that the menu is free by then.
func dispatchSelection(w *window, selected muda.PlatformItemRef, ok bool) bool {
	if ok {
		defer selected.Close()
		handleItemActivate(w, selected)
	}
	return ok
}

// handleItemActivate is handle_item_activate. The caller owns selected and w, which may be gone.
func handleItemActivate(w *window, selected muda.PlatformItemRef) {
	item := platformItem(selected)
	switch click := item.click; click.Kind {
	case muda.MenuItemActionEmit:
		muda.SendMenuEvent(muda.MenuEvent{Id: click.ID})
	case muda.MenuItemActionToggle:
		if state, ok := click.CheckState.Upgrade(); ok {
			err := selected.WithMut(func(muda.PlatformMenuItem) {
				var checked bool
				state.Mut(func(s *muda.CheckMenuItemState) {
					s.Checked = !s.Checked
					checked = s.Checked
				})
				item.SetChecked(checked)
			})
			state.Close()
			if err != nil { // upstream panics before it changes a row
				slog.Error("muda: a check item was clicked while it was being changed", "error", err)
				return
			}
		}
		muda.SendMenuEvent(muda.MenuEvent{Id: click.ID})
	case muda.MenuItemActionPredefined:
		if state, ok := click.Predef.Upgrade(); ok {
			var itemType muda.PredefinedMenuItemType
			state.Read(func(s *muda.PredefinedMenuItemState) { itemType = s.PredefinedItemType.Clone() })
			state.Close()
			defer itemType.Close()
			runPredefined(w, itemType)
		}
	}
}

// runPredefined is run_predefined. Predefined items send no MenuEvent.
func runPredefined(w *window, itemType muda.PredefinedMenuItemType) {
	sys, hwnd := w.sys, w.hwnd
	switch itemType.Kind {
	case muda.PredefinedMinimize, muda.PredefinedMaximize, muda.PredefinedHide, muda.PredefinedCloseWindow, muda.PredefinedAbout:
		if !w.alive() {
			return // these calls would fail, or reach a new window with the same number
		}
	}
	switch itemType.Kind {
	case muda.PredefinedCopy:
		runEditCommand(sys, VK_C)
	case muda.PredefinedCut:
		runEditCommand(sys, VK_X)
	case muda.PredefinedPaste:
		runEditCommand(sys, VK_V)
	case muda.PredefinedSelectAll:
		runEditCommand(sys, VK_A)
	case muda.PredefinedUndo:
		runEditCommand(sys, VK_Z)
	case muda.PredefinedRedo:
		runEditCommand(sys, VK_Y)
	case muda.PredefinedMinimize:
		sys.ShowWindow(hwnd, SW_MINIMIZE)
	case muda.PredefinedMaximize:
		sys.ShowWindow(hwnd, SW_MAXIMIZE)
	case muda.PredefinedHide:
		sys.ShowWindow(hwnd, SW_HIDE)
	case muda.PredefinedCloseWindow:
		sys.SendMessageW(hwnd, WM_CLOSE, 0, 0)
	case muda.PredefinedQuit:
		sys.PostQuitMessage(0)
	case muda.PredefinedAbout:
		if itemType.About != nil {
			showAboutDialog(w, *itemType.About)
		}
	}
}

// runEditCommand is EditCommand::run: it presses Ctrl and key.
func runEditCommand(sys Sys, key uint16) {
	sys.SendInput([]KEYBDINPUT{
		{Vk: VK_CONTROL},
		{Vk: key},
		{Vk: key, Flags: KEYEVENTF_KEYUP},
		{Vk: VK_CONTROL, Flags: KEYEVENTF_KEYUP},
	})
}

func aboutMessage(metadata muda.AboutMetadata) string {
	var out strings.Builder
	line := func(prefix string, text *string) {
		if text != nil {
			out.WriteString(prefix + *text + "\n")
		}
	}
	line("Name: ", metadata.Name)
	if version, ok := metadata.FullVersion(); ok {
		line("Version: ", &version)
	}
	if metadata.Authors != nil {
		authors := strings.Join(metadata.Authors, ", ")
		line("Authors: ", &authors)
	}
	line("License: ", metadata.License)
	if metadata.WebsiteLabel != nil && metadata.Website != nil {
		both := *metadata.WebsiteLabel + " " + *metadata.Website
		line("Website: ", &both)
	} else {
		line("Website: ", metadata.WebsiteLabel)
		line("Website: ", metadata.Website)
	}
	line("\n", metadata.Comments)
	line("\n", metadata.Copyright)
	return out.String()
}

// showAboutDialog is show_about_dialog, which returns at once: the dialog has a thread of its own.
// Upstream takes TaskDialogIndirect or MessageBoxW, depending on the feature common-controls-v6, which
// tauri enables. A program needs an entry in its manifest for the first, so it is tried here and the
// second is used without it.
func showAboutDialog(w *window, metadata muda.AboutMetadata) {
	message := encodeWide(aboutMessage(metadata))
	name := ""
	if metadata.Name != nil {
		name = *metadata.Name
	}
	title := encodeWide("About " + name)

	// The window has to be watched until the dialog is there, and only this thread can stop that. So
	// one owner is kept for the life of the window.
	w.keep()
	sys, hwnd := w.sys, w.hwnd
	sys.SpawnThread(func() {
		if w.alive() && !sys.TaskDialogIndirect(hwnd, title, message) && w.alive() {
			sys.MessageBoxW(hwnd, message, title, MB_ICONINFORMATION)
		}
	})
}
