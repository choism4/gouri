// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/mod.rs.

package tauri

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri/image"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Every menu, item and tray icon here is a counted handle, as the Arc upstream. Clone returns another
// handle, Close gives one up, and the methods can be called from any goroutine. A function borrows the
// handles it is given and clones what it keeps; a handle it returns belongs to the caller.
//
// The last Close releases the native object on the main thread, there also when the event loop has ended.
// From another thread upstream then drops it where it is, which the native types do not allow: here it is
// left to the end of the process.
//
// An error of muda reaches the caller as ErrKindMenu, muda.ErrBusy too, where upstream panics on the main
// thread and the caller gets FailedToReceiveMessage.

// Where a call of runMainThread stands.
const (
	mainQueued int32 = iota
	mainStarted
	mainAbandoned
)

// runMainThread is run_main_thread! and run_item_main_thread!: f runs on the main thread, at once if the
// caller is there, and the result is waited for.
//
// The runtime drops what is still queued when the loop ends, and upstream sees that by the sender that is
// dropped with it. Here a getter of the runtime is queued behind f. It fails if the loop has ended, and
// then f never runs.
func runMainThread[T any](h *AppHandle, f func() T) (T, error) {
	var out, none T
	var state atomic.Int32
	finished := false
	done := make(chan struct{})
	err := h.RunOnMainThread(func() {
		if !state.CompareAndSwap(mainQueued, mainStarted) {
			return
		}
		defer close(done) // also when f panics
		out = f()
		finished = true
	})
	if err != nil {
		return none, menuRuntimeError(err)
	}
	for state.Load() == mainQueued {
		if _, err := h.CursorPosition(); err != nil && isLoopEnded(err) && state.CompareAndSwap(mainQueued, mainAbandoned) {
			return none, &Error{Kind: ErrKindFailedToReceiveMessage}
		}
		if state.Load() == mainQueued {
			time.Sleep(time.Millisecond)
		}
	}
	<-done
	if !finished {
		return none, &Error{Kind: ErrKindFailedToReceiveMessage}
	}
	return out, nil
}

// releaseOnMain gives up a native object, which only the main thread may do.
func releaseOnMain(h *AppHandle, release func()) { _ = h.RuntimeHandle().ReleaseOnMainThread(release) }

func isLoopEnded(err error) bool {
	var send rt.FailedToSendMessageError
	var receive rt.FailedToReceiveMessageError
	return errors.As(err, &send) || errors.As(err, &receive)
}

func menuRuntimeError(err error) error {
	var known *Error
	if err == nil || errors.As(err, &known) {
		return err
	}
	return &Error{Kind: ErrKindRuntime, Cause: err}
}

// menuError is From<muda::Error>.
func menuError(err error) error {
	var known *Error
	var missing MissingSliceError
	if err == nil || errors.As(err, &known) || errors.As(err, &missing) {
		return err
	}
	return &Error{Kind: ErrKindMenu, Cause: err}
}

// MenuEvent is emitted when a menu item is activated.
type MenuEvent struct {
	ID string `json:"id"`
}

// AppHandle reaches menus and trays through the managers. Keep the native backends
// and their generic owners out of that type graph, including private method signatures.
// Helpers that need the concrete types are package functions.
type menuTarget interface{ targetOS() muda.TargetOS }

// menuSystem is what the target system adds to muda. The tests put their own into the state.
type menuSystem interface {
	muda.PlatformBackend
	muda.IconBackend
	menuTarget
	// popup is show_context_menu_for_*. It runs on the main thread and does nothing for a window without
	// the native handle. position may be nil.
	popup(menu muda.ContextMenu, w *Window, position dpi.Position) error
}

// windowMenuSystem has the menu bars of windows (Windows, Linux).
type windowMenuSystem interface {
	initForWindow(menu *muda.Menu, w rt.RawWindow, theme muda.MenuTheme) error
	removeForWindow(menu *muda.Menu, w *Window) error
	hideForWindow(menu *muda.Menu, w *Window) error
	showForWindow(menu *muda.Menu, w *Window) error
	isVisibleOnWindow(menu *muda.Menu, w *Window) bool
	setThemeForWindow(menu *muda.Menu, w *Window, theme muda.MenuTheme) error
	// withWindow lends the native window to f.
	withWindow(w *Window, f func(rt.RawWindow) error) error
	haccel(menu *muda.Menu) uintptr
	hpopupmenu(menu muda.ContextMenu) uintptr
}

// appMenuSystem has the menu bar of the application (macOS).
type appMenuSystem interface {
	initForApp(menu *muda.Menu) error
	removeForApp(menu *muda.Menu) error
	setAsWindowsMenu(submenu *muda.Submenu) error
	setAsHelpMenu(submenu *muda.Submenu) error
}

type menuSystemState struct{ menuSystem }

func menuSystemOf(h *AppHandle) (menuSystem, error) {
	if s, ok := TryState[menuSystemState](h); ok {
		return s.Get().menuSystem, nil
	}
	system, err := newMenuSystem(h)
	if err != nil {
		return nil, menuError(err)
	}
	Manage(h, menuSystemState{system}) // keeps the first if two goroutines come here
	return ManagedState[menuSystemState](h).Get().menuSystem, nil
}

// nativeObject is a handle of muda or tray-icon. It is used and closed on the main thread only.
type nativeObject interface{ Close() }

type nativeMenuObject interface {
	nativeObject
	ID() muda.MenuId
}

// Check the capabilities used by the shared handle methods at compile time.
var (
	_ nativeMenuList = (*muda.Menu)(nil)
	_ nativeMenuList = (*muda.Submenu)(nil)
	_ nativeText     = (*muda.Submenu)(nil)
	_ nativeIconItem = (*muda.Submenu)(nil)
	_ nativeLabel    = (*muda.PredefinedMenuItem)(nil)
	_ nativeTextItem = (*muda.MenuItem)(nil)
	_ nativeTextItem = (*muda.CheckMenuItem)(nil)
	_ nativeTextItem = (*muda.IconMenuItem)(nil)
	_ nativeIconItem = (*muda.IconMenuItem)(nil)
)

// menuInner is what the handles share, MenuInner and the like. Each constructor
// supplies the matching muda object. Clones share the same immutable native reference.
type menuInner struct {
	native nativeMenuObject
	id     string
	app    *AppHandle
	system menuTarget
	refs   atomic.Int64

	// Click registrations are released with the last owner.
	dropped []func(string)

	mu    sync.Mutex
	items []MenuItemKind // of a menu or submenu; changed on the main thread only
}

// menuHandle is one owner.
type menuHandle struct {
	inner  *menuInner
	closed atomic.Bool
}

func initMenuHandle(h *menuHandle, app *AppHandle, system menuSystem, native nativeMenuObject) {
	h.inner = &menuInner{native: native, id: native.ID().Value, app: app, system: system}
	h.inner.refs.Store(1)
}

// retain makes to another owner. It is false if this one is closed.
func (h *menuHandle) retain(to *menuHandle) bool {
	if h.inner == nil || h.closed.Load() {
		return false
	}
	return h.inner.retain(to)
}

// retain also upgrades the non-owning reference used by an item handler.
// A final Close that wins the race must never be undone.
func (inner *menuInner) retain(to *menuHandle) bool {
	for {
		n := inner.refs.Load()
		if n == 0 {
			return false
		}
		if inner.refs.CompareAndSwap(n, n+1) {
			to.inner = inner
			return true
		}
	}
}

// Close gives up this owner. Later calls do nothing.
func (h *menuHandle) Close() {
	if h.inner == nil || h.closed.Swap(true) || h.inner.refs.Add(-1) != 0 {
		return
	}
	inner := h.inner
	removeMenuChannel(inner.app, inner.id)
	for _, drop := range inner.dropped {
		drop(inner.id)
	}
	releaseOnMain(inner.app, inner.native.Close)
	inner.mu.Lock()
	items := inner.items
	inner.items = nil
	inner.mu.Unlock()
	for _, item := range items {
		item.Close()
	}
}

// ID returns the identifier. It works on a closed handle too.
func (h *menuHandle) ID() string {
	if h.inner == nil {
		return ""
	}
	// The manager uses the native menu id for the bar and its accelerators.
	if _, bar := h.inner.native.(*muda.Menu); bar {
		return h.inner.id
	}
	return menuPageID(h.inner.id)
}

// The adapter marks native ids with a byte a page cannot send. Keep it for
// clicks and channel cleanup, but never put it in a JSON string.
func menuPageID(id string) string { return strings.TrimPrefix(id, "\xff") }

// AppHandle returns the application this belongs to.
func (h *menuHandle) AppHandle() *AppHandle {
	if h.inner == nil {
		return nil
	}
	return h.inner.app
}

// onMain runs f on the main thread with the native object, which stays alive meanwhile.
func onMain[T any](h *menuHandle, f func(*menuInner) T) (T, error) {
	var hold menuHandle
	if !h.retain(&hold) {
		var none T
		return none, menuError(muda.ErrClosed)
	}
	defer hold.Close()
	return runMainThread(hold.inner.app, func() T { return f(hold.inner) })
}

// doMain is onMain for a function that can fail with an error of muda.
func doMain(h *menuHandle, f func(*menuInner) error) error {
	failed, err := onMain(h, f)
	if err != nil {
		return err
	}
	return menuError(failed)
}

// newOnMain makes a native object on the main thread and gives it to h.
func newOnMain[N nativeMenuObject](h *menuHandle, m Manager, f func(menuSystem) (N, error)) error {
	app := m.AppHandle()
	system, err := menuSystemOf(app)
	if err != nil {
		return err
	}
	type result struct {
		native nativeMenuObject
		err    error
	}
	r, err := runMainThread(app, func() result {
		native, err := f(system)
		return result{native, err}
	})
	if err == nil {
		err = menuError(r.err)
	}
	if err == nil {
		initMenuHandle(h, app, system, r.native)
	}
	return err
}

// checkIconSize is check_rgba_size, whose message has the prefix of the error already.
func checkIconSize(icon *image.Image) error {
	if err := image.CheckRGBASize(*icon); err != nil {
		return &Error{Kind: ErrKindInvalidIcon, Cause: errors.New(strings.TrimPrefix(err.Error(), "invalid icon: "))}
	}
	return nil
}

// menuIcon is TryFrom<Image> for muda::Icon, with nil for no icon. Close the result.
func menuIcon(m Manager, icon *image.Image) (*muda.Icon, error) {
	if icon == nil {
		return nil, nil
	}
	system, err := menuSystemOf(m.AppHandle())
	if err != nil {
		return nil, err
	}
	if err := checkIconSize(icon); err != nil {
		return nil, err
	}
	out, bad := muda.IconFromRGBA(system, icon.RGBA(), icon.Width(), icon.Height())
	if bad != nil {
		return nil, &Error{Kind: ErrKindBadMenuIcon, Cause: bad}
	}
	return &out, nil
}

func closeMenuIcon(icon *muda.Icon) {
	if icon != nil {
		icon.Close()
	}
}

func parseAccelerator(system menuTarget, accelerator *string) *muda.Accelerator {
	if accelerator == nil {
		return nil
	}
	a, err := muda.ParseAcceleratorFor(*accelerator, system.targetOS())
	if err != nil {
		return nil // as .ok()
	}
	return &a
}

// Menu is a menu bar on the window on Windows and Linux or the global menu in the menubar on macOS, and a
// context menu.
type Menu struct{ menuList }

// MenuItem is a menu item inside a Menu or Submenu that contains only text.
type MenuItem struct{ textItem }

// Submenu is a type that is a submenu inside a Menu or Submenu.
type Submenu struct{ menuList }

// PredefinedMenuItem is a predefined (native) menu item which has a predefined behavior by the OS or by
// this crate.
type PredefinedMenuItem struct {
	menuHandle
}

// CheckMenuItem is a menu item inside a Menu or Submenu that contains text and a check mark or a similar
// toggle that corresponds to a checked and unchecked states.
type CheckMenuItem struct{ textItem }

// IconMenuItem is a menu item inside a Menu or Submenu that contains an icon and optionally text.
type IconMenuItem struct{ textItem }

// ResourceName implements resources.Resource.
func (m *Menu) ResourceName() string { return "tauri::menu::Menu" }

// Clone returns another owner, or nil if this one is closed.
func (m *Menu) Clone() *Menu {
	c := new(Menu)
	if m == nil || !m.retain(&c.menuHandle) {
		return nil
	}
	return c
}

// ResourceName implements resources.Resource.
func (m *MenuItem) ResourceName() string { return "tauri::menu::MenuItem" }

// Clone returns another owner, or nil if this one is closed.
func (m *MenuItem) Clone() *MenuItem {
	c := new(MenuItem)
	if m == nil || !m.retain(&c.menuHandle) {
		return nil
	}
	return c
}

// ResourceName implements resources.Resource.
func (m *Submenu) ResourceName() string { return "tauri::menu::Submenu" }

// Clone returns another owner, or nil if this one is closed.
func (m *Submenu) Clone() *Submenu {
	c := new(Submenu)
	if m == nil || !m.retain(&c.menuHandle) {
		return nil
	}
	return c
}

// ResourceName implements resources.Resource.
func (m *PredefinedMenuItem) ResourceName() string { return "tauri::menu::PredefinedMenuItem" }

// Clone returns another owner, or nil if this one is closed.
func (m *PredefinedMenuItem) Clone() *PredefinedMenuItem {
	c := new(PredefinedMenuItem)
	if m == nil || !m.retain(&c.menuHandle) {
		return nil
	}
	return c
}

// ResourceName implements resources.Resource.
func (m *CheckMenuItem) ResourceName() string { return "tauri::menu::CheckMenuItem" }

// Clone returns another owner, or nil if this one is closed.
func (m *CheckMenuItem) Clone() *CheckMenuItem {
	c := new(CheckMenuItem)
	if m == nil || !m.retain(&c.menuHandle) {
		return nil
	}
	return c
}

// ResourceName implements resources.Resource.
func (m *IconMenuItem) ResourceName() string { return "tauri::menu::IconMenuItem" }

// Clone returns another owner, or nil if this one is closed.
func (m *IconMenuItem) Clone() *IconMenuItem {
	c := new(IconMenuItem)
	if m == nil || !m.retain(&c.menuHandle) {
		return nil
	}
	return c
}

// IsMenuItem is implemented by the items that can be added to a Menu or Submenu.
type IsMenuItem interface {
	// ID returns the id associated with this menu item.
	ID() string
	// Kind returns another owner of the item. It is empty if this one is closed.
	Kind() MenuItemKind
	Close()
	innerMuda() nativeMenuObject
}

func (h *menuHandle) innerMuda() nativeMenuObject { return h.inner.native }

func nativeItem(item IsMenuItem) muda.IsMenuItem { return item.innerMuda().(muda.IsMenuItem) }

// Kind returns another owner of the item, MenuItemKind::MenuItem.
func (m *MenuItem) Kind() MenuItemKind {
	if c := m.Clone(); c != nil {
		return MenuItemKind{c}
	}
	return MenuItemKind{}
}

// Kind returns another owner of the item, MenuItemKind::Submenu.
func (m *Submenu) Kind() MenuItemKind {
	if c := m.Clone(); c != nil {
		return MenuItemKind{c}
	}
	return MenuItemKind{}
}

// Kind returns another owner of the item, MenuItemKind::Predefined.
func (m *PredefinedMenuItem) Kind() MenuItemKind {
	if c := m.Clone(); c != nil {
		return MenuItemKind{c}
	}
	return MenuItemKind{}
}

// Kind returns another owner of the item, MenuItemKind::Check.
func (m *CheckMenuItem) Kind() MenuItemKind {
	if c := m.Clone(); c != nil {
		return MenuItemKind{c}
	}
	return MenuItemKind{}
}

// Kind returns another owner of the item, MenuItemKind::Icon.
func (m *IconMenuItem) Kind() MenuItemKind {
	if c := m.Clone(); c != nil {
		return MenuItemKind{c}
	}
	return MenuItemKind{}
}

// MenuItemKind is one of *MenuItem, *Submenu, *PredefinedMenuItem, *CheckMenuItem and *IconMenuItem, and
// owns it. The zero value is empty: its ID is "" and adding it is muda.ErrClosed.
type MenuItemKind struct{ item IsMenuItem }

// ID returns the id associated with this menu item.
func (k MenuItemKind) ID() string {
	if k.item == nil {
		return ""
	}
	return k.item.ID()
}

// Kind returns another owner.
func (k MenuItemKind) Kind() MenuItemKind {
	if k.item == nil {
		return MenuItemKind{}
	}
	return k.item.Kind()
}

// Clone returns another owner.
func (k MenuItemKind) Clone() MenuItemKind { return k.Kind() }

// Close gives up the item.
func (k MenuItemKind) Close() {
	if k.item != nil {
		k.item.Close()
	}
}

func (k MenuItemKind) innerMuda() nativeMenuObject { return k.item.innerMuda() }

// kindOf is item.kind() where the item is used.
func kindOf(item IsMenuItem) (MenuItemKind, error) {
	if item != nil {
		if k := item.Kind(); k.item != nil {
			return k, nil
		}
	}
	return MenuItemKind{}, menuError(muda.ErrClosed)
}

func asKind[T IsMenuItem](k MenuItemKind) (T, bool) {
	item, ok := k.item.(T)
	return item, ok
}

// asKindUnchecked returns an error where upstream panics.
func asKindUnchecked[T IsMenuItem](k MenuItemKind, name string) (T, error) {
	item, ok := k.item.(T)
	if !ok {
		return item, errors.New("Not " + name)
	}
	return item, nil
}

// AsMenuItem returns the item itself if it is a MenuItem.
func (k MenuItemKind) AsMenuItem() (*MenuItem, bool) { return asKind[*MenuItem](k) }

// AsMenuItemUnchecked returns the item itself, and an error if it is not a MenuItem.
func (k MenuItemKind) AsMenuItemUnchecked() (*MenuItem, error) {
	return asKindUnchecked[*MenuItem](k, "a MenuItem")
}

// AsSubmenu returns the item itself if it is a Submenu.
func (k MenuItemKind) AsSubmenu() (*Submenu, bool) { return asKind[*Submenu](k) }

// AsSubmenuUnchecked returns the item itself, and an error if it is not a Submenu.
func (k MenuItemKind) AsSubmenuUnchecked() (*Submenu, error) {
	return asKindUnchecked[*Submenu](k, "a Submenu")
}

// AsPredefinedMenuItem returns the item itself if it is a PredefinedMenuItem.
func (k MenuItemKind) AsPredefinedMenuItem() (*PredefinedMenuItem, bool) {
	return asKind[*PredefinedMenuItem](k)
}

// AsPredefinedMenuItemUnchecked returns the item itself, and an error if it is not a PredefinedMenuItem.
func (k MenuItemKind) AsPredefinedMenuItemUnchecked() (*PredefinedMenuItem, error) {
	return asKindUnchecked[*PredefinedMenuItem](k, "a PredefinedMenuItem")
}

// AsCheckMenuItem returns the item itself if it is a CheckMenuItem.
func (k MenuItemKind) AsCheckMenuItem() (*CheckMenuItem, bool) { return asKind[*CheckMenuItem](k) }

// AsCheckMenuItemUnchecked returns the item itself, and an error if it is not a CheckMenuItem.
func (k MenuItemKind) AsCheckMenuItemUnchecked() (*CheckMenuItem, error) {
	return asKindUnchecked[*CheckMenuItem](k, "a CheckMenuItem")
}

// AsIconMenuItem returns the item itself if it is an IconMenuItem.
func (k MenuItemKind) AsIconMenuItem() (*IconMenuItem, bool) { return asKind[*IconMenuItem](k) }

// AsIconMenuItemUnchecked returns the item itself, and an error if it is not an IconMenuItem.
func (k MenuItemKind) AsIconMenuItemUnchecked() (*IconMenuItem, error) {
	return asKindUnchecked[*IconMenuItem](k, "an IconMenuItem")
}

// ContextMenu is implemented by the menus that can be shown as a context menu.
type ContextMenu interface {
	// HPopupMenu returns the HMENU for this context menu, and errors.ErrUnsupported except on Windows. It
	// is valid as long as the menu.
	HPopupMenu() (uintptr, error)
	// Popup shows this menu as a context menu at the cursor position. It returns when the menu is gone.
	Popup(w *Window) error
	// PopupAt shows this menu as a context menu at a position relative to the window's top-left corner.
	PopupAt(w *Window, position dpi.Position) error

	popupInner(w *Window, position dpi.Position) error
	// innerContextOwned returns another owner of the native menu.
	innerContextOwned() (nativeObject, error)
}

var (
	_ ContextMenu = (*Menu)(nil)
	_ ContextMenu = (*Submenu)(nil)
)

// mapToMenuTheme is map_to_menu_theme; nil is what a window without a known theme has.
func mapToMenuTheme(theme *tauriutils.Theme) muda.MenuTheme {
	switch {
	case theme == nil:
	case *theme == tauriutils.ThemeLight:
		return muda.MenuThemeLight
	case *theme == tauriutils.ThemeDark:
		return muda.MenuThemeDark
	}
	return muda.MenuThemeAuto
}

// AboutMetadata is application metadata for the PredefinedMenuItem About. nil is None.
type AboutMetadata struct {
	Name *string
	// Version is the application version.
	Version *string
	// ShortVersion is the short version, e.g. "1.0". Unsupported on Windows and Linux.
	ShortVersion *string
	// Authors are the authors of the application. Unsupported on macOS.
	Authors []string
	// Comments are application comments. Unsupported on macOS.
	Comments  *string
	Copyright *string
	// License is the license of the application. Unsupported on macOS.
	License *string
	// Website is the application website. Unsupported on macOS.
	Website *string
	// WebsiteLabel is the website label. Unsupported on macOS.
	WebsiteLabel *string
	// Credits are the credits. Unsupported on Windows and Linux.
	Credits *string
	// Icon is the application icon. Unsupported on Windows.
	Icon *image.Image
}

// nativeAbout is TryFrom<AboutMetadata> for muda::AboutMetadata. Close its icon.
func nativeAbout(a *AboutMetadata, m Manager) (*muda.AboutMetadata, error) {
	if a == nil {
		return nil, nil
	}
	icon, err := menuIcon(m, a.Icon)
	if err != nil {
		return nil, err
	}
	return &muda.AboutMetadata{
		Name: a.Name, Version: a.Version, ShortVersion: a.ShortVersion, Authors: a.Authors,
		Comments: a.Comments, Copyright: a.Copyright, License: a.License, Website: a.Website,
		WebsiteLabel: a.WebsiteLabel, Credits: a.Credits, Icon: icon,
	}, nil
}

// AboutMetadataBuilder is a builder for AboutMetadata. It is a value: a setter returns a changed copy.
type AboutMetadataBuilder struct{ metadata AboutMetadata }

// NewAboutMetadataBuilder creates a new about metadata builder.
func NewAboutMetadataBuilder() AboutMetadataBuilder { return AboutMetadataBuilder{} }

// Build constructs the final AboutMetadata.
func (b AboutMetadataBuilder) Build() AboutMetadata { return b.metadata }

// Name sets the application name.
func (b AboutMetadataBuilder) Name(name *string) AboutMetadataBuilder {
	b.metadata.Name = name
	return b
}

// Version sets the application version.
func (b AboutMetadataBuilder) Version(version *string) AboutMetadataBuilder {
	b.metadata.Version = version
	return b
}

// ShortVersion sets the short version.
func (b AboutMetadataBuilder) ShortVersion(shortVersion *string) AboutMetadataBuilder {
	b.metadata.ShortVersion = shortVersion
	return b
}

// Authors sets the authors.
func (b AboutMetadataBuilder) Authors(authors []string) AboutMetadataBuilder {
	b.metadata.Authors = authors
	return b
}

// Comments sets the comments.
func (b AboutMetadataBuilder) Comments(comments *string) AboutMetadataBuilder {
	b.metadata.Comments = comments
	return b
}

// Copyright sets the copyright.
func (b AboutMetadataBuilder) Copyright(copyright *string) AboutMetadataBuilder {
	b.metadata.Copyright = copyright
	return b
}

// License sets the license.
func (b AboutMetadataBuilder) License(license *string) AboutMetadataBuilder {
	b.metadata.License = license
	return b
}

// Website sets the website.
func (b AboutMetadataBuilder) Website(website *string) AboutMetadataBuilder {
	b.metadata.Website = website
	return b
}

// WebsiteLabel sets the website label.
func (b AboutMetadataBuilder) WebsiteLabel(websiteLabel *string) AboutMetadataBuilder {
	b.metadata.WebsiteLabel = websiteLabel
	return b
}

// Credits sets the credits.
func (b AboutMetadataBuilder) Credits(credits *string) AboutMetadataBuilder {
	b.metadata.Credits = credits
	return b
}

// Icon sets the application icon.
func (b AboutMetadataBuilder) Icon(icon *image.Image) AboutMetadataBuilder {
	b.metadata.Icon = icon
	return b
}

// NativeIcon is a native icon to be used for the menu item. Only macOS has them.
type NativeIcon uint8

const (
	NativeIconAdd NativeIcon = iota
	NativeIconAdvanced
	NativeIconBluetooth
	NativeIconBookmarks
	NativeIconCaution
	NativeIconColorPanel
	NativeIconColumnView
	NativeIconComputer
	NativeIconEnterFullScreen
	NativeIconEveryone
	NativeIconExitFullScreen
	NativeIconFlowView
	NativeIconFolder
	NativeIconFolderBurnable
	NativeIconFolderSmart
	NativeIconFollowLinkFreestanding
	NativeIconFontPanel
	NativeIconGoLeft
	NativeIconGoRight
	NativeIconHome
	NativeIconIChatTheater
	NativeIconIconView
	NativeIconInfo
	NativeIconInvalidDataFreestanding
	NativeIconLeftFacingTriangle
	NativeIconListView
	NativeIconLockLocked
	NativeIconLockUnlocked
	NativeIconMenuMixedState
	NativeIconMenuOnState
	NativeIconMobileMe
	NativeIconMultipleDocuments
	NativeIconNetwork
	NativeIconPath
	NativeIconPreferencesGeneral
	NativeIconQuickLook
	NativeIconRefreshFreestanding
	NativeIconRefresh
	NativeIconRemove
	NativeIconRevealFreestanding
	NativeIconRightFacingTriangle
	NativeIconShare
	NativeIconSlideshow
	NativeIconSmartBadge
	NativeIconStatusAvailable
	NativeIconStatusNone
	NativeIconStatusPartiallyAvailable
	NativeIconStatusUnavailable
	NativeIconStopProgressFreestanding
	NativeIconStopProgress
	NativeIconTrashEmpty
	NativeIconTrashFull
	NativeIconUser
	NativeIconUserAccounts
	NativeIconUserGroup
	NativeIconUserGuest
)

// nativeIcons has the name and the icon of muda for each.
var nativeIcons = [...]struct {
	name string
	icon muda.NativeIcon
}{
	NativeIconAdd:                      {"Add", muda.NativeIconAdd},
	NativeIconAdvanced:                 {"Advanced", muda.NativeIconAdvanced},
	NativeIconBluetooth:                {"Bluetooth", muda.NativeIconBluetooth},
	NativeIconBookmarks:                {"Bookmarks", muda.NativeIconBookmarks},
	NativeIconCaution:                  {"Caution", muda.NativeIconCaution},
	NativeIconColorPanel:               {"ColorPanel", muda.NativeIconColorPanel},
	NativeIconColumnView:               {"ColumnView", muda.NativeIconColumnView},
	NativeIconComputer:                 {"Computer", muda.NativeIconComputer},
	NativeIconEnterFullScreen:          {"EnterFullScreen", muda.NativeIconEnterFullScreen},
	NativeIconEveryone:                 {"Everyone", muda.NativeIconEveryone},
	NativeIconExitFullScreen:           {"ExitFullScreen", muda.NativeIconExitFullScreen},
	NativeIconFlowView:                 {"FlowView", muda.NativeIconFlowView},
	NativeIconFolder:                   {"Folder", muda.NativeIconFolder},
	NativeIconFolderBurnable:           {"FolderBurnable", muda.NativeIconFolderBurnable},
	NativeIconFolderSmart:              {"FolderSmart", muda.NativeIconFolderSmart},
	NativeIconFollowLinkFreestanding:   {"FollowLinkFreestanding", muda.NativeIconFollowLinkFreestanding},
	NativeIconFontPanel:                {"FontPanel", muda.NativeIconFontPanel},
	NativeIconGoLeft:                   {"GoLeft", muda.NativeIconGoLeft},
	NativeIconGoRight:                  {"GoRight", muda.NativeIconGoRight},
	NativeIconHome:                     {"Home", muda.NativeIconHome},
	NativeIconIChatTheater:             {"IChatTheater", muda.NativeIconIChatTheater},
	NativeIconIconView:                 {"IconView", muda.NativeIconIconView},
	NativeIconInfo:                     {"Info", muda.NativeIconInfo},
	NativeIconInvalidDataFreestanding:  {"InvalidDataFreestanding", muda.NativeIconInvalidDataFreestanding},
	NativeIconLeftFacingTriangle:       {"LeftFacingTriangle", muda.NativeIconLeftFacingTriangle},
	NativeIconListView:                 {"ListView", muda.NativeIconListView},
	NativeIconLockLocked:               {"LockLocked", muda.NativeIconLockLocked},
	NativeIconLockUnlocked:             {"LockUnlocked", muda.NativeIconLockUnlocked},
	NativeIconMenuMixedState:           {"MenuMixedState", muda.NativeIconMenuMixedState},
	NativeIconMenuOnState:              {"MenuOnState", muda.NativeIconMenuOnState},
	NativeIconMobileMe:                 {"MobileMe", muda.NativeIconMobileMe},
	NativeIconMultipleDocuments:        {"MultipleDocuments", muda.NativeIconMultipleDocuments},
	NativeIconNetwork:                  {"Network", muda.NativeIconNetwork},
	NativeIconPath:                     {"Path", muda.NativeIconPath},
	NativeIconPreferencesGeneral:       {"PreferencesGeneral", muda.NativeIconPreferencesGeneral},
	NativeIconQuickLook:                {"QuickLook", muda.NativeIconQuickLook},
	NativeIconRefreshFreestanding:      {"RefreshFreestanding", muda.NativeIconRefreshFreestanding},
	NativeIconRefresh:                  {"Refresh", muda.NativeIconRefresh},
	NativeIconRemove:                   {"Remove", muda.NativeIconRemove},
	NativeIconRevealFreestanding:       {"RevealFreestanding", muda.NativeIconRevealFreestanding},
	NativeIconRightFacingTriangle:      {"RightFacingTriangle", muda.NativeIconRightFacingTriangle},
	NativeIconShare:                    {"Share", muda.NativeIconShare},
	NativeIconSlideshow:                {"Slideshow", muda.NativeIconSlideshow},
	NativeIconSmartBadge:               {"SmartBadge", muda.NativeIconSmartBadge},
	NativeIconStatusAvailable:          {"StatusAvailable", muda.NativeIconStatusAvailable},
	NativeIconStatusNone:               {"StatusNone", muda.NativeIconStatusNone},
	NativeIconStatusPartiallyAvailable: {"StatusPartiallyAvailable", muda.NativeIconStatusPartiallyAvailable},
	NativeIconStatusUnavailable:        {"StatusUnavailable", muda.NativeIconStatusUnavailable},
	NativeIconStopProgressFreestanding: {"StopProgressFreestanding", muda.NativeIconStopProgressFreestanding},
	NativeIconStopProgress:             {"StopProgress", muda.NativeIconStopProgress},
	NativeIconTrashEmpty:               {"TrashEmpty", muda.NativeIconTrashEmpty},
	NativeIconTrashFull:                {"TrashFull", muda.NativeIconTrashFull},
	NativeIconUser:                     {"User", muda.NativeIconUser},
	NativeIconUserAccounts:             {"UserAccounts", muda.NativeIconUserAccounts},
	NativeIconUserGroup:                {"UserGroup", muda.NativeIconUserGroup},
	NativeIconUserGuest:                {"UserGuest", muda.NativeIconUserGuest},
}

// String returns the name of the variant.
func (n NativeIcon) String() string {
	if int(n) >= len(nativeIcons) {
		return "NativeIcon(" + strconv.Itoa(int(n)) + ")"
	}
	return nativeIcons[n].name
}

// inner is From<NativeIcon> for muda::NativeIcon.
func (n *NativeIcon) inner() *muda.NativeIconValue {
	if n == nil || int(*n) >= len(nativeIcons) {
		return nil
	}
	v := muda.NativeIconFromKind(nativeIcons[*n].icon)
	return &v
}

// UnmarshalJSON reads the name of a variant.
func (n *NativeIcon) UnmarshalJSON(data []byte) error {
	names := make([]string, len(nativeIcons))
	for i, x := range nativeIcons {
		names[i] = x.name
	}
	i, err := unitVariant(data, names)
	if err == nil {
		*n = NativeIcon(i)
	}
	return err
}

// gtkReference is a GTK object of the runtime that belongs to the caller. Both methods are for the main
// thread.
type gtkReference interface {
	Get() uintptr
	Release()
}

// lendGTK gives f the object that v, an answer of Window.GTKWindow or Window.DefaultVBox, refers to, and
// releases it afterwards.
func lendGTK(v any, f func(uintptr) error) error {
	r, ok := v.(gtkReference)
	if !ok {
		return errors.ErrUnsupported
	}
	defer r.Release()
	p := r.Get()
	if p == 0 {
		return errors.ErrUnsupported
	}
	return f(p)
}

// lendGTKWindow asks for the window only, as upstream does except where it puts a menu bar into the box.
// popup is true if a window without a native handle is no error.
func lendGTKWindow(w *Window, popup bool, f func(uintptr) error) error {
	v, err := w.GTKWindow()
	if err != nil {
		if popup {
			return nil
		}
		return err
	}
	return lendGTK(v, f)
}

// lendGTKBox gives f the window and its box.
func lendGTKBox(w *Window, f func(window, box uintptr) error) error {
	return lendGTKWindow(w, false, func(window uintptr) error {
		v, err := w.DefaultVBox()
		if err != nil {
			return err
		}
		return lendGTK(v, func(box uintptr) error { return f(window, box) })
	})
}

// popupError leaves out that the window has no native handle, as upstream does.
func popupError(found bool, err error) error {
	if !found {
		return nil
	}
	return err
}
