// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/tray/mod.rs.

package tauri

import (
	"errors"
	"slices"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// MouseButtonState describes the mouse button state.
type MouseButtonState = trayicon.MouseButtonState

const (
	MouseButtonStateUp   = trayicon.MouseButtonStateUp
	MouseButtonStateDown = trayicon.MouseButtonStateDown
)

// MouseButton describes which mouse button triggered the event.
type MouseButton = trayicon.MouseButton

const (
	MouseButtonLeft   = trayicon.MouseButtonLeft
	MouseButtonRight  = trayicon.MouseButtonRight
	MouseButtonMiddle = trayicon.MouseButtonMiddle
)

// TrayIconEventType is the variant of a TrayIconEvent.
type TrayIconEventType = trayicon.TrayIconEventKind

const (
	// TrayIconEventClick is a click on the tray icon.
	TrayIconEventClick = trayicon.TrayIconEventClick
	// TrayIconEventDoubleClick is a double click on the tray icon. Windows only.
	TrayIconEventDoubleClick = trayicon.TrayIconEventDoubleClick
	// TrayIconEventEnter means that the mouse entered the tray icon region.
	TrayIconEventEnter = trayicon.TrayIconEventEnter
	// TrayIconEventMove means that the mouse moved over the tray icon region.
	TrayIconEventMove = trayicon.TrayIconEventMove
	// TrayIconEventLeave means that the mouse left the tray icon region.
	TrayIconEventLeave = trayicon.TrayIconEventLeave
)

// TrayIconEvent describes a tray icon event.
//
// Linux: Unsupported. The event is not emitted even though the icon is shown and will still show a context
// menu on right click.
type TrayIconEvent struct {
	Type TrayIconEventType
	// ID is the id of the tray icon which triggered this event.
	ID string
	// Position is the physical position of the mouse.
	Position dpi.PhysicalPositionF64
	// Rect is the position and size of the tray icon.
	Rect rt.Rect
	// Button is the mouse button of a click and a double click.
	Button MouseButton
	// ButtonState is the state of the mouse button of a click.
	ButtonState MouseButtonState
}

// MarshalJSON writes what the derived Serialize writes: the variant is the member type.
func (e TrayIconEvent) MarshalJSON() ([]byte, error) {
	o := &serdejson.Object{}
	add := func(key string, v any) { o.Pairs = append(o.Pairs, serdejson.Pair{Key: key, Val: v}) }
	add("type", string(e.Type))
	add("id", e.ID)
	add("position", &serdejson.Object{Pairs: []serdejson.Pair{{Key: "x", Val: e.Position.X}, {Key: "y", Val: e.Position.Y}}})
	add("rect", e.Rect)
	if e.Type == TrayIconEventClick || e.Type == TrayIconEventDoubleClick {
		add("button", e.Button.String())
	}
	if e.Type == TrayIconEventClick {
		add("buttonState", e.ButtonState.String())
	}
	text, err := serdejson.Marshal(o)
	return []byte(text), err
}

// trayRect is Rect { position: rect.position.into(), size: rect.size.into() }.
func trayRect(r trayicon.Rect) rt.Rect { return rt.Rect{Position: r.Position.CastI32(), Size: r.Size} }

func trayIconEventFrom(e trayicon.TrayIconEvent) TrayIconEvent {
	return TrayIconEvent{
		Type: e.Kind, ID: e.Id.Value, Position: e.Position, Rect: trayRect(e.Rect),
		Button: e.Button, ButtonState: e.ButtonState,
	}
}

func (TrayIconEvent) fromNative(e trayicon.TrayIconEvent) TrayIconEvent { return trayIconEventFrom(e) }

// traySystem makes the native tray icons. The tests put their own into the state.
type traySystem interface {
	trayicon.PlatformBackend
	trayicon.IconBackend
	menuTarget
}

type traySystemState struct{ traySystem }

func traySystemOf(h *AppHandle) (traySystem, error) {
	if s, ok := TryState[traySystemState](h); ok {
		return s.Get().traySystem, nil
	}
	system, err := newTraySystem(h)
	if err != nil {
		return nil, trayError(err)
	}
	Manage(h, traySystemState{system}) // keeps the first if two goroutines come here
	return ManagedState[traySystemState](h).Get().traySystem, nil
}

// trayError is From<tray_icon::Error>.
func trayError(err error) error {
	var known *Error
	var missing MissingSliceError
	if err == nil || errors.As(err, &known) || errors.As(err, &missing) {
		return err
	}
	return &Error{Kind: ErrKindTray, Cause: err}
}

// trayImage is TryFrom<Image> for tray_icon::Icon, with nil for no icon. Close the result.
func trayImage(h *AppHandle, icon *image.Image) (*trayicon.Icon, error) {
	if icon == nil {
		return nil, nil
	}
	system, err := traySystemOf(h)
	if err != nil {
		return nil, err
	}
	if err := checkIconSize(icon); err != nil {
		return nil, err
	}
	out, bad := trayicon.IconFromRGBA(system, icon.RGBA(), icon.Width(), icon.Height())
	if bad != nil {
		return nil, &Error{Kind: ErrKindBadTrayIcon, Cause: bad}
	}
	return &out, nil
}

func closeTrayImage(icon *trayicon.Icon) {
	if icon != nil {
		icon.Close()
	}
}

// Keep the native menu and icon types local to buildInner. A builder is also
// used by desktop adapters that never access the platform objects themselves.
type trayOptions struct {
	AutosaveName                                      *string
	NativeIcon                                        *NativeIcon
	Tooltip, Title, TempDirPath                       *string
	IconIsTemplate, MenuOnLeftClick, MenuOnRightClick bool
}

// TrayIconBuilder is a TrayIcon builder. The setters return the builder itself. Build uses it up, and
// Build again is an error. A builder that is not built has to be closed.
type TrayIconBuilder struct {
	onMenuEvent     func(*AppHandle, MenuEvent)
	onTrayIconEvent func(*TrayIcon, TrayIconEvent)
	drop            func() // releases what onTrayIconEvent holds
	id              string
	attrs           trayOptions
	menu            nativeObject
	icon            *image.Image
	err             error
	used            bool
}

// NewTrayIconBuilder creates a new tray icon builder with a unique id.
func NewTrayIconBuilder() *TrayIconBuilder {
	id := trayicon.NewTrayIconBuilder().ID().Value
	attrs := trayicon.DefaultTrayIconAttributes()
	return &TrayIconBuilder{id: id, attrs: trayOptions{
		MenuOnLeftClick: attrs.MenuOnLeftClick, MenuOnRightClick: attrs.MenuOnRightClick,
	}}
}

// NewTrayIconBuilderWithID creates a new tray icon builder with the specified id.
func NewTrayIconBuilderWithID(id string) *TrayIconBuilder {
	b := NewTrayIconBuilder()
	b.id = id
	return b
}

// Close releases what a builder holds that is not built.
func (b *TrayIconBuilder) Close() {
	b.used = true
	b.setMenu(nil)
	b.setListener(nil, nil)
}

func (b *TrayIconBuilder) setMenu(menu nativeObject) {
	old := b.menu
	b.menu = menu
	if old != nil {
		old.Close()
	}
}

func (b *TrayIconBuilder) setListener(f func(*TrayIcon, TrayIconEvent), drop func()) {
	old := b.drop
	b.onTrayIconEvent, b.drop = f, drop
	if old != nil {
		old()
	}
}

// Menu sets a menu for this tray icon. The builder keeps another owner of the native menu, as upstream.
//
// Linux: once a menu is set, it cannot be removed or replaced but you can change its content.
func (b *TrayIconBuilder) Menu(menu ContextMenu) *TrayIconBuilder {
	if b.used {
		return b
	}
	native, err := menu.innerContextOwned()
	if err != nil {
		b.err = errors.Join(b.err, err)
		return b
	}
	b.setMenu(native)
	return b
}

// Icon sets an icon for this tray icon. As upstream one that is not valid changes nothing.
func (b *TrayIconBuilder) Icon(icon image.Image) *TrayIconBuilder {
	return b.customIcon(icon, false)
}

func (b *TrayIconBuilder) IconTemplated(icon image.Image) *TrayIconBuilder {
	return b.customIcon(icon, true)
}

func (b *TrayIconBuilder) customIcon(icon image.Image, template bool) *TrayIconBuilder {
	if checkIconSize(&icon) == nil {
		icon = icon.ToOwned()
		b.icon = &icon
		b.attrs.NativeIcon = nil
		// Selecting the image does not reset a preceding template option.
		if template {
			b.attrs.IconIsTemplate = true
		}
	}
	return b
}

func (b *TrayIconBuilder) NativeIcon(icon NativeIcon) *TrayIconBuilder {
	b.icon = nil
	b.attrs.NativeIcon = &icon
	return b
}

func (b *TrayIconBuilder) AutosaveName(name string) *TrayIconBuilder {
	b.attrs.AutosaveName = &name
	return b
}

func (b *TrayIconBuilder) ShowMenuOnRightClick(enable bool) *TrayIconBuilder {
	b.attrs.MenuOnRightClick = enable
	return b
}

// Tooltip sets a tooltip for this tray icon. Linux: Unsupported.
func (b *TrayIconBuilder) Tooltip(s string) *TrayIconBuilder { b.attrs.Tooltip = &s; return b }

// Title sets the tray icon title. Linux: the title will not be shown unless there is an icon as well.
// Windows: Unsupported.
func (b *TrayIconBuilder) Title(title string) *TrayIconBuilder { b.attrs.Title = &title; return b }

// TempDirPath sets the tray icon temp dir path. Linux only.
func (b *TrayIconBuilder) TempDirPath(path string) *TrayIconBuilder {
	b.attrs.TempDirPath = &path
	return b
}

// IconAsTemplate uses the icon as a template. macOS only.
func (b *TrayIconBuilder) IconAsTemplate(isTemplate bool) *TrayIconBuilder {
	b.attrs.IconIsTemplate = isTemplate
	return b
}

// MenuOnLeftClick is ShowMenuOnLeftClick.
//
// Deprecated: use ShowMenuOnLeftClick.
func (b *TrayIconBuilder) MenuOnLeftClick(enable bool) *TrayIconBuilder {
	return b.ShowMenuOnLeftClick(enable)
}

// ShowMenuOnLeftClick sets whether to show the tray menu on left click or not, default is true. Linux:
// Unsupported.
func (b *TrayIconBuilder) ShowMenuOnLeftClick(enable bool) *TrayIconBuilder {
	b.attrs.MenuOnLeftClick = enable
	return b
}

// OnMenuEvent sets a handler for menu events. It is called for any menu event, whether it is coming from
// this window, another window or from the tray icon menu.
func (b *TrayIconBuilder) OnMenuEvent(f func(*AppHandle, MenuEvent)) *TrayIconBuilder {
	b.onMenuEvent = f
	return b
}

// OnTrayIconEvent sets a handler for this tray icon events.
func (b *TrayIconBuilder) OnTrayIconEvent(f func(*TrayIcon, TrayIconEvent)) *TrayIconBuilder {
	b.setListener(f, nil)
	return b
}

// ID accesses the unique id that will be assigned to the tray icon.
func (b *TrayIconBuilder) ID() string { return b.id }

// buildInner returns the tray icon and its resource id in the table of the application.
func (b *TrayIconBuilder) buildInner(h *AppHandle) (*TrayIcon, resources.ResourceId, error) {
	if b.used {
		return nil, 0, errMoved
	}
	defer b.Close()
	if b.err != nil {
		return nil, 0, b.err
	}
	system, err := traySystemOf(h)
	if err != nil {
		return nil, 0, err
	}
	icon, _ := trayImage(h, b.icon) // as upstream, see Icon
	defer closeTrayImage(icon)
	attrs := trayicon.TrayIconAttributes{
		Icon: icon, IconIsTemplate: b.attrs.IconIsTemplate,
		NativeIcon: b.attrs.NativeIcon.inner(), AutosaveName: b.attrs.AutosaveName,
		Title: b.attrs.Title, Tooltip: b.attrs.Tooltip, TempDirPath: b.attrs.TempDirPath,
		MenuOnLeftClick: b.attrs.MenuOnLeftClick, MenuOnRightClick: b.attrs.MenuOnRightClick,
	}
	if ctx := h.manager().context; ctx != nil && coreAtLeast13(ctx.TauriCrateVersion) {
		attrs.Version = trayicon.Version027
	}
	attrs.Menu = nativeContextMenu(b.menu)

	type result struct {
		native *trayicon.TrayIcon
		err    error
	}
	r, err := runMainThread(h, func() result {
		native, err := trayicon.NewTrayIconWithID(system, trayicon.NewTrayIconId(b.id), attrs)
		return result{native, err}
	})
	if err == nil {
		err = trayError(nativeTrayError(r.err, b.attrs.NativeIcon))
	}
	if err != nil {
		return nil, 0, err
	}
	t := &TrayIcon{inner: &trayInner{id: b.id, native: r.native, app: h, system: system}}
	t.inner.refs.Store(1)
	if attrs.Version == trayicon.Version027 {
		t.inner.listener = &iconListener{}
	}
	rid := t.register(b.onMenuEvent, b.onTrayIconEvent, b.drop)
	b.drop = nil
	return t, rid, nil
}

// Build builds and adds a new TrayIcon to the system tray.
func (b *TrayIconBuilder) Build(manager Manager) (*TrayIcon, error) {
	t, _, err := b.buildInner(manager.AppHandle())
	return t, err
}

type trayInner struct {
	id       string
	native   nativeObject
	app      *AppHandle
	system   menuTarget
	listener *iconListener // shared with clones in 2.13
	refs     atomic.Int64
}

// TrayIcon is one owner of a tray icon, as the handles of the menus are; see menu_mod.go. The table of the
// application has one too, so the tray icon goes away when that is removed and every other owner is closed.
type TrayIcon struct {
	inner      *trayInner
	registered bool // the owner in the table
	closed     atomic.Bool
}

// Clone returns another owner, or nil if this one is closed.
func (t *TrayIcon) Clone() *TrayIcon {
	if t == nil || t.inner == nil || t.closed.Load() {
		return nil
	}
	for {
		n := t.inner.refs.Load()
		if n == 0 {
			return nil
		}
		if t.inner.refs.CompareAndSwap(n, n+1) {
			return &TrayIcon{inner: t.inner}
		}
	}
}

// ResourceName implements resources.Resource.
func (t *TrayIcon) ResourceName() string { return "tauri::tray::TrayIcon" }

// Close gives up this owner. Later calls do nothing. That of the table takes the tray icon out of the list
// of the application, Resource::close.
func (t *TrayIcon) Close() {
	if t == nil || t.inner == nil || t.closed.Swap(true) {
		return
	}
	i := t.inner
	if t.registered {
		m := &i.app.manager().Tray
		m.mu.Lock()
		for n, entry := range m.icons {
			if entry.id == i.id {
				last := len(m.icons) - 1
				m.icons[n] = m.icons[last] // swap_remove
				m.icons = m.icons[:last]
				break
			}
		}
		m.mu.Unlock()
	}
	if i.refs.Add(-1) == 0 {
		// Upstream drops it on the thread it is on.
		releaseOnMain(i.app, i.native.Close)
		if i.listener != nil {
			i.listener.replace(nil)
		}
	}
}

func (t *TrayIcon) register(onMenuEvent func(*AppHandle, MenuEvent), onTrayIconEvent func(*TrayIcon, TrayIconEvent), drop func()) resources.ResourceId {
	h := t.inner.app
	if onMenuEvent != nil {
		h.OnMenuEvent(onMenuEvent)
	}
	owner := t.Clone()
	owner.registered = true
	rid := h.ResourcesTable().Add(owner)
	if l := t.inner.listener; l != nil && onTrayIconEvent != nil {
		l.replace(newTrayListener(onTrayIconEvent, drop))
		onTrayIconEvent, drop = nil, nil
	}
	h.manager().Tray.Register(t.inner.id, rid, onTrayIconEvent, drop)
	return rid
}

// AppHandle returns the application this tray icon belongs to.
func (t *TrayIcon) AppHandle() *AppHandle { return t.inner.app }

// OnMenuEvent registers a handler for menu events; see TrayIconBuilder.OnMenuEvent.
func (t *TrayIcon) OnMenuEvent(f func(*AppHandle, MenuEvent)) { t.inner.app.OnMenuEvent(f) }

// OnTrayIconEvent registers a handler for this tray icon events, in place of the one before.
func (t *TrayIcon) OnTrayIconEvent(f func(*TrayIcon, TrayIconEvent)) {
	if l := t.inner.listener; l != nil {
		// Keep the last owner alive across a concurrent Close.
		v := t.Clone()
		if v == nil {
			return
		}
		defer v.Close()
		l.replace(newTrayListener(f, nil))
		return
	}
	t.inner.app.manager().Tray.setListener(t.inner.id, f, nil)
}

// ID returns the id associated with this tray icon.
func (t *TrayIcon) ID() string {
	if t == nil || t.inner == nil {
		return ""
	}
	return t.inner.id
}

// WithInnerTrayIcon calls f on the main thread with the native tray icon, which f may not close.
func WithInnerTrayIcon[T any](t *TrayIcon, f func(*trayicon.TrayIcon) T) (T, error) {
	hold := t.Clone()
	if hold == nil {
		var none T
		return none, trayError(trayicon.ErrClosed)
	}
	defer hold.Close()
	return runMainThread(hold.inner.app, func() T { return f(hold.inner.native.(*trayicon.TrayIcon)) })
}

func doTray(t *TrayIcon, f func(*trayicon.TrayIcon) error) error {
	failed, err := WithInnerTrayIcon(t, f)
	if err != nil {
		return err
	}
	return trayError(failed)
}

func (t *TrayIcon) onlyOn(systems ...muda.TargetOS) bool {
	return t.inner == nil || slices.Contains(systems, t.inner.system.targetOS())
}

// SetIcon sets a new tray icon. If nil is provided, it will remove the icon.
func (t *TrayIcon) SetIcon(icon *image.Image) error {
	native, err := trayImage(t.AppHandle(), icon)
	if err != nil {
		return err
	}
	defer closeTrayImage(native)
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetIcon(native) })
}

func nativeTrayError(err error, icon *NativeIcon) error {
	if icon != nil && errors.Is(err, trayicon.ErrStockIconUnavailable) {
		return errors.New(err.Error() + " for " + icon.String())
	}
	return err
}

func (t *TrayIcon) SetNativeIcon(icon *NativeIcon) error {
	return doTray(t, func(n *trayicon.TrayIcon) error { return nativeTrayError(n.SetNativeIcon(icon.inner()), icon) })
}

func (t *TrayIcon) SetIconTemplated(icon *image.Image) error {
	return t.SetIconWithAsTemplate(icon, true)
}

// SetMenu sets a new tray menu, nil for none. Upstream has no error of tray-icon here, because its own
// function returns none.
//
// Linux: once a menu is set it cannot be removed, so nil has no effect.
func (t *TrayIcon) SetMenu(menu ContextMenu) error {
	var native muda.ContextMenu
	if menu != nil {
		owner, err := menu.innerContextOwned()
		if err != nil {
			return err
		}
		defer owner.Close()
		native = nativeContextMenu(owner)
	}
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetMenu(native) })
}

// SetTooltip sets the tooltip for this tray icon. Linux: Unsupported.
func (t *TrayIcon) SetTooltip(tooltip *string) error {
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetTooltip(tooltip) })
}

// SetTitle sets the title for this tray icon. Linux: the title will not be shown unless there is an icon as
// well. Windows: Unsupported.
func (t *TrayIcon) SetTitle(title *string) error {
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetTitle(title) })
}

// SetVisible shows or hides this tray icon.
func (t *TrayIcon) SetVisible(visible bool) error {
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetVisible(visible) })
}

// SetTempDirPath sets the tray icon temp dir path, nil for the default. It does nothing except on Linux.
func (t *TrayIcon) SetTempDirPath(path *string) error {
	if !t.onlyOn(muda.TargetOSLinux) {
		return nil
	}
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetTempDirPath(path) })
}

// IconIsTemplate reads the current macOS template setting. Other targets
// have no template images, even if the builder requested one.
func (t *TrayIcon) IconIsTemplate() (bool, error) {
	if !t.onlyOn(muda.TargetOSMacOS) {
		return false, nil
	}
	var template bool
	err := doTray(t, func(n *trayicon.TrayIcon) (err error) {
		template, err = n.IconIsTemplate()
		return err
	})
	return template, err
}

// SetIconAsTemplate sets the current icon as a template. It does nothing except on macOS.
func (t *TrayIcon) SetIconAsTemplate(isTemplate bool) error {
	if !t.onlyOn(muda.TargetOSMacOS) {
		return nil
	}
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetIconAsTemplate(isTemplate) })
}

// SetIconWithAsTemplate sets the icon and whether it is a template in one step, without flickering. Except
// on macOS it is SetIcon.
func (t *TrayIcon) SetIconWithAsTemplate(icon *image.Image, isTemplate bool) error {
	if !t.onlyOn(muda.TargetOSMacOS) {
		return t.SetIcon(icon)
	}
	native, err := trayImage(t.AppHandle(), icon)
	if err != nil {
		return err
	}
	defer closeTrayImage(native)
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetIconWithAsTemplate(native, isTemplate) })
}

// SetShowMenuOnLeftClick disables or enables showing the tray menu on left click. It does nothing on Linux.
func (t *TrayIcon) SetShowMenuOnLeftClick(enable bool) error {
	if !t.onlyOn(muda.TargetOSMacOS, muda.TargetOSWindows) {
		return nil
	}
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetShowMenuOnLeftClick(enable) })
}

// Rect gets the tray icon rect, nil if there is none. Linux: Unsupported, always nil.
func (t *TrayIcon) SetShowMenuOnRightClick(enable bool) error {
	if !t.onlyOn(muda.TargetOSMacOS, muda.TargetOSWindows) {
		return nil
	}
	return doTray(t, func(n *trayicon.TrayIcon) error { return n.SetShowMenuOnRightClick(enable) })
}

func (t *TrayIcon) ShowMenu() error {
	return doTray(t, (*trayicon.TrayIcon).ShowMenu)
}

func (t *TrayIcon) Rect() (*rt.Rect, error) {
	var out *rt.Rect
	err := doTray(t, func(n *trayicon.TrayIcon) error {
		r, ok, err := n.Rect()
		if ok {
			rect := trayRect(r)
			out = &rect
		}
		return err
	})
	return out, err
}
