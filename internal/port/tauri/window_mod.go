// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/window/mod.rs.
//
// Ownership and locking contract:
//   - WindowBuilder holds its mutable state behind a shared *windowBuilderState
//     pointer. Every consuming setter marks the previous wrapper used and
//     returns a fresh *WindowBuilder; Build() takes ownership of the state and
//     invalidates all copies even on failure. Close() releases any untransferred
//     rt.WindowBuilder and clears the menu event closure once (idempotent).
//   - WindowBuilder.FromConfig closes the newly allocated rt.WindowBuilder if
//     parent lookup or Parent() fails.
//   - WindowBuilder.buildInternal defers pending.Close() so failures in
//     PrepareWindow or PrepareWindowMenuCreationHandler always release pending.
//     CreateWindow consumes pending even on error. If AttachWindow fails after
//     CreateWindow succeeded, detached.Dispatcher.Destroy() is called so no
//     orphan runtime window leaks.
//   - No lock (w.menuMu or m.Menu.mu) is ever held while entering a runtime
//     dispatcher, RunOnMainThread, or a user closure.
//   - Platform-specific window handles (HWND, NSWindow, NSView, GTKWindow,
//     DefaultVBox) come through rt.WindowDispatch and follow the runtime
//     ownership rules in port/ARCHITECTURE.md.

package tauri

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Type aliases matching src/window/mod.rs re-exports.
type (
	Effect            = tauriutils.WindowEffect
	EffectState       = tauriutils.WindowEffectState
	Color             = tauriutils.Color
	ProgressBarStatus = rt.ProgressBarStatus
)

// Monitor mirrors tauri::window::Monitor (src/window/mod.rs:58-103).
type Monitor struct {
	Name        *string              `json:"name"`
	Size        dpi.PhysicalSize     `json:"size"`
	Position    dpi.PhysicalPosition `json:"position"`
	WorkArea    rt.PhysicalRect      `json:"workArea"`
	ScaleFactor float64              `json:"scaleFactor"`
}

// MonitorFromRuntime converts tauriruntime::monitor::Monitor to tauri::window::Monitor.
func MonitorFromRuntime(m rt.Monitor) Monitor {
	return Monitor{
		Name:        m.Name,
		Size:        m.Size,
		Position:    m.Position,
		WorkArea:    m.WorkArea,
		ScaleFactor: m.ScaleFactor,
	}
}

type physicalSizeJSON struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

type physicalPositionJSON struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

type physicalPositionF64JSON struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// MarshalJSON serializes Monitor in camelCase using serdejson.
func (m Monitor) MarshalJSON() ([]byte, error) {
	s, err := serdejson.Marshal(struct {
		Name        *string              `json:"name"`
		Size        physicalSizeJSON     `json:"size"`
		Position    physicalPositionJSON `json:"position"`
		WorkArea    rt.PhysicalRect      `json:"workArea"`
		ScaleFactor float64              `json:"scaleFactor"`
	}{
		Name:        m.Name,
		Size:        physicalSizeJSON{Width: m.Size.Width, Height: m.Size.Height},
		Position:    physicalPositionJSON{X: m.Position.X, Y: m.Position.Y},
		WorkArea:    m.WorkArea,
		ScaleFactor: m.ScaleFactor,
	})
	return []byte(s), err
}

// ProgressBarState mirrors tauri::window::ProgressBarState (src/window/mod.rs:2451-2457).
type ProgressBarState struct {
	Status   *ProgressBarStatus `json:"status,omitempty"`
	Progress *uint64            `json:"progress,omitempty"`
}

// WindowMenu mirrors crate::window::WindowMenu (src/window/mod.rs:977-980).
type WindowMenu struct {
	Menu      *Menu
	IsAppWide bool
}

// windowMenuHooks is the optional interface implemented by Menu once the menu
// slice fills menu_mod.go, avoiding edits to menu_mod.go in this slice.
type windowMenuHooks interface {
	initForWindowNative(w *Window, theme *tauriutils.Theme)
	removeForWindowNative(w *Window)
	hideForWindowNative(w *Window)
	showForWindowNative(w *Window)
	isVisibleOnWindowNative(w *Window) bool
	setThemeForWindowNative(w *Window, theme *tauriutils.Theme)
}

// appMenuProvider is the optional interface implemented by AppHandle once the
// application/menu slice adds Menu() *Menu.
type appMenuProvider interface {
	Menu() *Menu
}

// windowGOOS mirrors cfg(target_os) checks; tests may temporarily override it.
var windowGOOS = runtime.GOOS

func isDesktopOS(osName string) bool {
	switch osName {
	case "windows", "darwin", "linux", "dragonfly", "freebsd", "netbsd", "openbsd":
		return true
	default:
		return false
	}
}

// Package-level indirections over AppManager methods so unit tests can exercise
// ownership cleanup on every buildWithWebview path without editing manager_*.go.
var (
	prepareWindowFn = func(m *AppManager, p *rt.PendingWindow) error {
		return m.PrepareWindow(p)
	}
	prepareWindowMenuHandlerFn = func(m *MenuManager, menu *WindowMenu, theme *tauriutils.Theme) (func(rt.RawWindow), error) {
		return m.PrepareWindowMenuCreationHandler(menu, theme)
	}
	attachWindowFn = func(m *AppManager, h *AppHandle, d rt.DetachedWindow, menu *WindowMenu) (*Window, error) {
		return m.AttachWindow(h, d, menu)
	}
	attachWebviewFn = func(m *AppManager, w *Window, d rt.DetachedWebview, https bool) (*Webview, error) {
		return m.AttachWebview(w, d, https)
	}
)

// windowEffectsHandler is an optional hook for vibrancy::set_window_effects.
// When nil (vibrancy not yet wired), applying effects is a documented no-op.
var windowEffectsHook func(w *Window, effects *tauriutils.WindowEffectsConfig) error

// windowRuntimeProvider is an optional interface on Manager/AppHandle when a
// main-thread rt.Runtime is available instead of rt.RuntimeHandle.
type windowRuntimeProvider interface {
	Runtime() rt.Runtime
}

// rawWindowHandleProvider is an optional interface on rt.WindowDispatch values
// that return a structured raw handle wrapper.
type windowRawHandleWin32 interface {
	HWND() uintptr
}
type windowRawHandleAppKit interface {
	NSWindow() uintptr
	NSView() uintptr
}

func wrapRuntimeErr(err error) error {
	if err == nil {
		return nil
	}
	var te *Error
	if errors.As(err, &te) {
		return err
	}
	return &Error{Kind: ErrKindRuntime, Cause: err}
}

// Window is a window managed by Tauri (src/window/mod.rs:986-996).
type Window struct {
	managerRef
	detached rt.DetachedWindow
	menuMu   sync.Mutex
	menu     *WindowMenu
}

// newWindow validates inputs before constructing a Window (src/window/mod.rs:1096-1110).
func newWindow(h *AppHandle, d rt.DetachedWindow, menu *WindowMenu) (*Window, error) {
	if h == nil || h.core == nil {
		return nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "app handle is nil"})
	}
	if d.Dispatcher == nil {
		return nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "window dispatcher is nil"})
	}
	return &Window{
		managerRef: managerRef{
			app:    h,
			table:  resources.NewTable(),
			target: event.TargetOfWindow(d.Label),
		},
		detached: d,
		menu:     menu,
	}, nil
}

// Label returns the label of this window (src/window/mod.rs:1245-1247).
func (w *Window) Label() string { return w.detached.Label }

// Dispatcher returns the runtime WindowDispatch handle.
func (w *Window) Dispatcher() rt.WindowDispatch { return w.detached.Dispatcher }

// ID returns the runtime WindowID.
func (w *Window) ID() rt.WindowID { return w.detached.ID }

// Equal compares windows by label only, matching upstream PartialEq / Hash.
func (w *Window) Equal(other *Window) bool {
	if w == nil || other == nil {
		return w == other
	}
	return w.detached.Label == other.detached.Label
}

// SameIdentity reports pointer identity (used after label reuse).
func (w *Window) SameIdentity(other *Window) bool {
	return w == other
}

// String implements fmt.Stringer / Debug summary.
func (w *Window) String() string {
	if w == nil {
		return "Window(nil)"
	}
	return fmt.Sprintf("Window { label: %q, id: %d }", w.detached.Label, w.detached.ID)
}

// RunOnMainThread runs f on the main thread (src/window/mod.rs:1237-1242).
func (w *Window) RunOnMainThread(f func()) error {
	return wrapRuntimeErr(w.detached.Dispatcher.RunOnMainThread(f))
}

// OnWindowEvent registers a window event listener (src/window/mod.rs:1250-1255).
func (w *Window) OnWindowEvent(f func(WindowEvent)) rt.WindowEventID {
	return w.detached.Dispatcher.OnWindowEvent(func(ev rt.WindowEvent) {
		if f != nil {
			f(ev)
		}
	})
}

// WindowWebviews returns all webviews associated with this window (src/window/mod.rs:1221-1229).
// Named WindowWebviews so managerRef.Webviews() map[string]*Webview remains intact for Manager.
func (w *Window) WindowWebviews() []*Webview {
	all := w.manager().Webviews()
	label := w.Label()
	var out []*Webview
	for _, wv := range all {
		if wv != nil && wv.Window() != nil && wv.Window().Label() == label {
			out = append(out, wv)
		}
	}
	return out
}

func (w *Window) isWebviewWindow() bool {
	label := w.Label()
	for _, wv := range w.WindowWebviews() {
		if wv.Label() != label {
			return false
		}
	}
	return true
}

// --- Menu APIs (src/window/mod.rs:1260-1565) ---

// OnMenuEvent registers a global menu event listener keyed by this window's label.
func (w *Window) OnMenuEvent(f func(*Window, MenuEvent)) {
	m := &w.manager().Menu
	m.mu.Lock()
	if m.windows == nil {
		m.windows = make(map[string]func(*Window, MenuEvent))
	}
	m.windows[w.Label()] = f
	m.mu.Unlock()
}

func (w *Window) hasAppWideMenu() bool {
	w.menuMu.Lock()
	defer w.menuMu.Unlock()
	return w.menu != nil && w.menu.IsAppWide
}

func (w *Window) markAppWideMenu() {
	w.menuMu.Lock()
	defer w.menuMu.Unlock()
	if w.menu != nil {
		w.menu.IsAppWide = true
	}
}

func (w *Window) isMenuInUse(id string) bool {
	w.menuMu.Lock()
	defer w.menuMu.Unlock()
	return w.menu != nil && w.menu.Menu != nil && w.menu.Menu.ID() == id
}

// windowMenuLifecycle is the optional interface implemented by Menu once
// choism4/port-tauri-menu-tray lands (refcounted Clone/Close handles).
type windowMenuLifecycle interface {
	Clone() *Menu
	Close()
}

func windowCloneMenu(m *Menu) *Menu {
	if m == nil {
		return nil
	}
	if lc, ok := any(m).(windowMenuLifecycle); ok {
		return lc.Clone()
	}
	return m
}

func windowCloseMenu(m *Menu) {
	if m == nil {
		return
	}
	if lc, ok := any(m).(windowMenuLifecycle); ok {
		lc.Close()
	}
}

type mainThreadDropToken struct {
	dropped chan struct{}
	ran     atomic.Bool
}

// Menu returns a cloned handle for this window's current menu, or nil.
func (w *Window) Menu() *Menu {
	w.menuMu.Lock()
	var m *Menu
	if w.menu != nil {
		m = windowCloneMenu(w.menu.Menu)
	}
	w.menuMu.Unlock()
	return m
}

func (w *Window) insertMenuIntoStash(menu *Menu) {
	if menu == nil {
		return
	}
	cloned := windowCloneMenu(menu)
	mm := &w.manager().Menu
	mm.mu.Lock()
	if mm.stash == nil {
		mm.stash = make(map[string]*Menu)
	}
	prev := mm.stash[menu.ID()]
	mm.stash[menu.ID()] = cloned
	mm.mu.Unlock()
	windowCloseMenu(prev)
}

func (w *Window) removeMenuFromStashByID(id string) {
	if id == "" {
		return
	}
	mm := &w.manager().Menu
	mm.mu.Lock()
	prev := mm.stash[id]
	delete(mm.stash, id)
	mm.mu.Unlock()
	windowCloseMenu(prev)
}

// SetMenu removes any previous menu, stashes a clone of menu, initializes it
// on the main thread (non-macOS), and stores a clone as this window's menu.
// menu is borrowed; the returned previous menu is owned by the caller.
// No lock is held while calling RunOnMainThread or closing a menu.
func (w *Window) SetMenu(menu *Menu) (*Menu, error) {
	prev, err := w.RemoveMenu()
	if err != nil {
		return nil, err
	}
	if menu == nil {
		return prev, nil
	}
	w.insertMenuIntoStash(menu)

	var theme *tauriutils.Theme
	if windowGOOS == "windows" {
		if th, err := w.Theme(); err == nil {
			theme = &th
		}
	}
	mainMenu := windowCloneMenu(menu)
	if err := w.RunOnMainThread(func() {
		defer windowCloseMenu(mainMenu)
		if windowGOOS == "darwin" || mainMenu == nil {
			return
		}
		if hooks, ok := any(mainMenu).(windowMenuHooks); ok {
			hooks.initForWindowNative(w, theme)
		}
	}); err != nil {
		windowCloseMenu(mainMenu)
		w.removeMenuFromStashByID(menu.ID())
		return nil, err
	}

	stored := windowCloneMenu(menu)
	w.menuMu.Lock()
	var replaced *Menu
	if w.menu != nil {
		replaced = w.menu.Menu
	}
	w.menu = &WindowMenu{Menu: stored, IsAppWide: false}
	w.menuMu.Unlock()
	windowCloseMenu(replaced)
	return prev, nil
}

// RemoveMenu removes and returns this window's menu (owned by the caller).
// No lock is held while calling RunOnMainThread or closing a menu.
func (w *Window) RemoveMenu() (*Menu, error) {
	w.menuMu.Lock()
	var prev *Menu
	if w.menu != nil {
		prev = w.menu.Menu
		w.menu = nil
	}
	w.menuMu.Unlock()

	if windowGOOS != "darwin" && prev != nil {
		m := windowCloneMenu(prev)
		if err := w.RunOnMainThread(func() {
			defer windowCloseMenu(m)
			if hooks, ok := any(m).(windowMenuHooks); ok {
				hooks.removeForWindowNative(w)
			}
		}); err != nil {
			windowCloseMenu(m)
			return nil, err
		}
	}
	if prev != nil {
		w.removeMenuFromStashByID(prev.ID())
	}
	return prev, nil
}

// HideMenu hides this window's menu (no-op on macOS).
func (w *Window) HideMenu() error {
	if windowGOOS == "darwin" {
		return nil
	}
	menu := w.Menu()
	if menu == nil {
		return nil
	}
	if err := w.RunOnMainThread(func() {
		defer windowCloseMenu(menu)
		if hooks, ok := any(menu).(windowMenuHooks); ok {
			hooks.hideForWindowNative(w)
		}
	}); err != nil {
		windowCloseMenu(menu)
		return err
	}
	return nil
}

// ShowMenu shows this window's menu (no-op on macOS).
func (w *Window) ShowMenu() error {
	if windowGOOS == "darwin" {
		return nil
	}
	menu := w.Menu()
	if menu == nil {
		return nil
	}
	if err := w.RunOnMainThread(func() {
		defer windowCloseMenu(menu)
		if hooks, ok := any(menu).(windowMenuHooks); ok {
			hooks.showForWindowNative(w)
		}
	}); err != nil {
		windowCloseMenu(menu)
		return err
	}
	return nil
}

// IsMenuVisible reports whether this window's menu is visible (false on macOS or when absent).
// If the main-thread closure is dropped without running (e.g. loop ended while queued),
// returns (false, nil) matching upstream rx.recv().unwrap_or(false) without hanging.
func (w *Window) IsMenuVisible() (bool, error) {
	if windowGOOS == "darwin" {
		return false, nil
	}
	menu := w.Menu()
	if menu == nil {
		return false, nil
	}
	ch := make(chan bool, 1)
	tok := &mainThreadDropToken{dropped: make(chan struct{})}
	runtime.SetFinalizer(tok, func(t *mainThreadDropToken) {
		if !t.ran.Load() {
			close(t.dropped)
		}
	})
	if err := w.RunOnMainThread(func() {
		defer windowCloseMenu(menu)
		tok.ran.Store(true)
		runtime.SetFinalizer(tok, nil)
		if hooks, ok := any(menu).(windowMenuHooks); ok {
			ch <- hooks.isVisibleOnWindowNative(w)
		} else {
			ch <- false
		}
	}); err != nil {
		tok.ran.Store(true)
		runtime.SetFinalizer(tok, nil)
		windowCloseMenu(menu)
		return false, err
	}
	select {
	case v := <-ch:
		return v, nil
	case <-tok.dropped:
		return false, nil
	}
}

// ContextMenu is implemented by Menu / Submenu once the menu slice provides popup.
type ContextMenu interface {
	Popup(w *Window) error
	PopupAt(w *Window, pos dpi.Position) error
}

// PopupMenu shows menu as a context menu at the cursor position.
func (w *Window) PopupMenu(menu ContextMenu) error {
	if menu == nil {
		return wrapRuntimeErr(rt.InvalidArgumentError{What: "context menu is nil"})
	}
	return menu.Popup(w)
}

// PopupMenuAt shows menu as a context menu at position relative to the window.
func (w *Window) PopupMenuAt(menu ContextMenu, position dpi.Position) error {
	if menu == nil {
		return wrapRuntimeErr(rt.InvalidArgumentError{What: "context menu is nil"})
	}
	return menu.PopupAt(w, position)
}

// --- Window getters (src/window/mod.rs:1570-1830) ---

func (w *Window) ScaleFactor() (float64, error) {
	v, err := w.detached.Dispatcher.ScaleFactor()
	return v, wrapRuntimeErr(err)
}
func (w *Window) InnerPosition() (dpi.PhysicalPosition, error) {
	v, err := w.detached.Dispatcher.InnerPosition()
	return v, wrapRuntimeErr(err)
}
func (w *Window) OuterPosition() (dpi.PhysicalPosition, error) {
	v, err := w.detached.Dispatcher.OuterPosition()
	return v, wrapRuntimeErr(err)
}
func (w *Window) InnerSize() (dpi.PhysicalSize, error) {
	v, err := w.detached.Dispatcher.InnerSize()
	return v, wrapRuntimeErr(err)
}
func (w *Window) OuterSize() (dpi.PhysicalSize, error) {
	v, err := w.detached.Dispatcher.OuterSize()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsFullscreen() (bool, error) {
	v, err := w.detached.Dispatcher.IsFullscreen()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsMinimized() (bool, error) {
	v, err := w.detached.Dispatcher.IsMinimized()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsMaximized() (bool, error) {
	v, err := w.detached.Dispatcher.IsMaximized()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsFocused() (bool, error) {
	v, err := w.detached.Dispatcher.IsFocused()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsDecorated() (bool, error) {
	v, err := w.detached.Dispatcher.IsDecorated()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsResizable() (bool, error) {
	v, err := w.detached.Dispatcher.IsResizable()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsEnabled() (bool, error) {
	v, err := w.detached.Dispatcher.IsEnabled()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsAlwaysOnTop() (bool, error) {
	v, err := w.detached.Dispatcher.IsAlwaysOnTop()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsMaximizable() (bool, error) {
	v, err := w.detached.Dispatcher.IsMaximizable()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsMinimizable() (bool, error) {
	v, err := w.detached.Dispatcher.IsMinimizable()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsClosable() (bool, error) {
	v, err := w.detached.Dispatcher.IsClosable()
	return v, wrapRuntimeErr(err)
}
func (w *Window) IsVisible() (bool, error) {
	v, err := w.detached.Dispatcher.IsVisible()
	return v, wrapRuntimeErr(err)
}
func (w *Window) Title() (string, error) {
	v, err := w.detached.Dispatcher.Title()
	return v, wrapRuntimeErr(err)
}
func (w *Window) CurrentMonitor() (*Monitor, error) {
	m, err := w.detached.Dispatcher.CurrentMonitor()
	if err != nil {
		return nil, wrapRuntimeErr(err)
	}
	if m == nil {
		return nil, nil
	}
	out := MonitorFromRuntime(*m)
	return &out, nil
}
func (w *Window) MonitorFromPoint(x, y float64) (*Monitor, error) {
	m, err := w.detached.Dispatcher.MonitorFromPoint(x, y)
	if err != nil {
		return nil, wrapRuntimeErr(err)
	}
	if m == nil {
		return nil, nil
	}
	out := MonitorFromRuntime(*m)
	return &out, nil
}
func (w *Window) PrimaryMonitor() (*Monitor, error) {
	m, err := w.detached.Dispatcher.PrimaryMonitor()
	if err != nil {
		return nil, wrapRuntimeErr(err)
	}
	if m == nil {
		return nil, nil
	}
	out := MonitorFromRuntime(*m)
	return &out, nil
}
func (w *Window) AvailableMonitors() ([]Monitor, error) {
	ms, err := w.detached.Dispatcher.AvailableMonitors()
	if err != nil {
		return nil, wrapRuntimeErr(err)
	}
	out := make([]Monitor, len(ms))
	for i, m := range ms {
		out[i] = MonitorFromRuntime(m)
	}
	return out, nil
}
func (w *Window) WindowHandle() (any, error) {
	h, err := w.detached.Dispatcher.WindowHandle()
	return h, wrapRuntimeErr(err)
}
func (w *Window) HWND() (uintptr, error) {
	h, err := w.detached.Dispatcher.WindowHandle()
	if err != nil {
		return 0, wrapRuntimeErr(err)
	}
	if wh, ok := h.(windowRawHandleWin32); ok {
		return wh.HWND(), nil
	}
	if p, ok := h.(uintptr); ok {
		return p, nil
	}
	return 0, &Error{Kind: ErrKindInvalidWindowHandle}
}
func (w *Window) NSWindow() (uintptr, error) {
	h, err := w.detached.Dispatcher.WindowHandle()
	if err != nil {
		return 0, wrapRuntimeErr(err)
	}
	if wh, ok := h.(windowRawHandleAppKit); ok {
		return wh.NSWindow(), nil
	}
	return 0, &Error{Kind: ErrKindInvalidWindowHandle}
}
func (w *Window) NSView() (uintptr, error) {
	h, err := w.detached.Dispatcher.WindowHandle()
	if err != nil {
		return 0, wrapRuntimeErr(err)
	}
	if wh, ok := h.(windowRawHandleAppKit); ok {
		return wh.NSView(), nil
	}
	return 0, &Error{Kind: ErrKindInvalidWindowHandle}
}
func (w *Window) GTKWindow() (any, error) {
	v, err := w.detached.Dispatcher.GTKWindow()
	return v, wrapRuntimeErr(err)
}
func (w *Window) DefaultVBox() (any, error) {
	v, err := w.detached.Dispatcher.DefaultVBox()
	return v, wrapRuntimeErr(err)
}
func (w *Window) ActivityName() (string, error) {
	v, err := w.detached.Dispatcher.ActivityName()
	return v, wrapRuntimeErr(err)
}
func (w *Window) SceneIdentifier() (string, error) {
	v, err := w.detached.Dispatcher.SceneIdentifier()
	return v, wrapRuntimeErr(err)
}
func (w *Window) Theme() (tauriutils.Theme, error) {
	v, err := w.detached.Dispatcher.Theme()
	return v, wrapRuntimeErr(err)
}
func (w *Window) CursorPosition() (dpi.PhysicalPositionF64, error) {
	v, err := w.app.RuntimeHandle().CursorPosition()
	return v, wrapRuntimeErr(err)
}

// --- Window setters and actions (src/window/mod.rs:1840-2450) ---

func (w *Window) SetResizable(resizable bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetResizable(resizable))
}
func (w *Window) SetTitle(title string) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetTitle(title))
}
func (w *Window) SetEnabled(enabled bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetEnabled(enabled))
}
func (w *Window) Show() error {
	return wrapRuntimeErr(w.detached.Dispatcher.Show())
}
func (w *Window) Hide() error {
	return wrapRuntimeErr(w.detached.Dispatcher.Hide())
}

// Close requests closing the window (emits CloseRequested first; may be prevented).
func (w *Window) Close() error {
	return wrapRuntimeErr(w.detached.Dispatcher.Close())
}

// Destroy force-destroys the window without emitting CloseRequested.
func (w *Window) Destroy() error {
	return wrapRuntimeErr(w.detached.Dispatcher.Destroy())
}
func (w *Window) SetBackgroundColor(color *Color) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetBackgroundColor(color))
}
func (w *Window) SetContentProtected(protected bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetContentProtected(protected))
}
func (w *Window) SetSize(size dpi.Size) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetSize(size))
}
func (w *Window) SetMinSize(size dpi.Size) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetMinSize(size))
}
func (w *Window) SetMaxSize(size dpi.Size) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetMaxSize(size))
}
func (w *Window) SetSizeConstraints(constraints rt.WindowSizeConstraints) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetSizeConstraints(constraints))
}
func (w *Window) SetPosition(position dpi.Position) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetPosition(position))
}
func (w *Window) SetFocus() error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetFocus())
}
func (w *Window) SetFocusable(focusable bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetFocusable(focusable))
}
func (w *Window) SetTheme(theme *tauriutils.Theme) error {
	if err := w.detached.Dispatcher.SetTheme(theme); err != nil {
		return wrapRuntimeErr(err)
	}
	if windowGOOS == "windows" {
		if menu := w.Menu(); menu != nil {
			th := theme
			if err := w.RunOnMainThread(func() {
				defer windowCloseMenu(menu)
				if hooks, ok := any(menu).(windowMenuHooks); ok {
					hooks.setThemeForWindowNative(w, th)
				}
			}); err != nil {
				windowCloseMenu(menu)
				return err
			}
		}
	}
	return nil
}
func (w *Window) Center() error {
	return wrapRuntimeErr(w.detached.Dispatcher.Center())
}
func (w *Window) RequestUserAttention(requestType *rt.UserAttentionType) error {
	return wrapRuntimeErr(w.detached.Dispatcher.RequestUserAttention(requestType))
}
func (w *Window) SetMaximizable(maximizable bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetMaximizable(maximizable))
}
func (w *Window) SetMinimizable(minimizable bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetMinimizable(minimizable))
}
func (w *Window) SetClosable(closable bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetClosable(closable))
}
func (w *Window) Maximize() error {
	return wrapRuntimeErr(w.detached.Dispatcher.Maximize())
}
func (w *Window) Unmaximize() error {
	return wrapRuntimeErr(w.detached.Dispatcher.Unmaximize())
}
func (w *Window) Minimize() error {
	return wrapRuntimeErr(w.detached.Dispatcher.Minimize())
}
func (w *Window) Unminimize() error {
	return wrapRuntimeErr(w.detached.Dispatcher.Unminimize())
}
func (w *Window) SetDecorations(decorations bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetDecorations(decorations))
}
func (w *Window) SetShadow(enable bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetShadow(enable))
}
func (w *Window) SetEffects(effects *tauriutils.WindowEffectsConfig) error {
	cp := cloneWindowEffects(effects)
	return w.RunOnMainThread(func() {
		if windowEffectsHook != nil {
			_ = windowEffectsHook(w, cp)
		}
	})
}
func (w *Window) SetAlwaysOnBottom(alwaysOnBottom bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetAlwaysOnBottom(alwaysOnBottom))
}
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetAlwaysOnTop(alwaysOnTop))
}
func (w *Window) SetVisibleOnAllWorkspaces(visibleOnAllWorkspaces bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetVisibleOnAllWorkspaces(visibleOnAllWorkspaces))
}
func (w *Window) SetFullscreen(fullscreen bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetFullscreen(fullscreen))
}
func (w *Window) SetFullscreenOnMonitor(position dpi.PhysicalPositionF64) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetFullscreenOnMonitor(position))
}
func (w *Window) SetSimpleFullscreen(enable bool) error {
	if windowGOOS == "darwin" {
		return wrapRuntimeErr(w.detached.Dispatcher.SetSimpleFullscreen(enable))
	}
	return w.SetFullscreen(enable)
}
func (w *Window) SetIcon(icon image.Image) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetIcon(imageToRuntimeIcon(icon)))
}
func (w *Window) SetSkipTaskbar(skip bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetSkipTaskbar(skip))
}
func (w *Window) SetCursorGrab(grab bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetCursorGrab(grab))
}
func (w *Window) SetCursorVisible(visible bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetCursorVisible(visible))
}
func (w *Window) SetCursorIcon(icon rt.CursorIcon) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetCursorIcon(icon))
}
func (w *Window) SetCursorPosition(position dpi.Position) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetCursorPosition(position))
}
func (w *Window) SetIgnoreCursorEvents(ignore bool) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetIgnoreCursorEvents(ignore))
}
func (w *Window) StartDragging() error {
	return wrapRuntimeErr(w.detached.Dispatcher.StartDragging())
}
func (w *Window) StartResizeDragging(direction rt.ResizeDirection) error {
	return wrapRuntimeErr(w.detached.Dispatcher.StartResizeDragging(direction))
}
func (w *Window) SetOverlayIcon(icon *image.Image) error {
	var ri *rt.Icon
	if icon != nil {
		v := imageToRuntimeIcon(*icon)
		ri = &v
	}
	return wrapRuntimeErr(w.detached.Dispatcher.SetOverlayIcon(ri))
}
func (w *Window) SetBadgeCount(count *int64) error {
	desktop := w.desktopFilename()
	return wrapRuntimeErr(w.detached.Dispatcher.SetBadgeCount(count, &desktop))
}
func (w *Window) SetBadgeLabel(label *string) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetBadgeLabel(label))
}
func (w *Window) SetProgressBar(progressState ProgressBarState) error {
	desktop := w.desktopFilename()
	return wrapRuntimeErr(w.detached.Dispatcher.SetProgressBar(rt.ProgressBarState{
		Status:          progressState.Status,
		Progress:        progressState.Progress,
		DesktopFilename: &desktop,
	}))
}
func (w *Window) SetTitleBarStyle(style tauriutils.TitleBarStyle) error {
	return wrapRuntimeErr(w.detached.Dispatcher.SetTitleBarStyle(style))
}

func (w *Window) desktopFilename() string {
	if w.app != nil && w.app.core != nil && w.app.core.context != nil {
		return w.app.core.context.PackageInfo.Name + ".desktop"
	}
	return ".desktop"
}

func imageToRuntimeIcon(img image.Image) rt.Icon {
	return rt.Icon{
		RGBA:   img.RGBA(),
		Width:  img.Width(),
		Height: img.Height(),
	}
}

// --- WindowBuilder (src/window/mod.rs:117-970) ---

type windowBuilderState struct {
	manager       Manager
	label         string
	rtBuilder     rt.WindowBuilder // owned until moved into PendingWindow or closed
	menu          *Menu
	onMenuEvent   func(*Window, MenuEvent)
	windowEffects *tauriutils.WindowEffectsConfig
	setterErr     error
	used          atomic.Bool

	createdByActivityNameSet bool
	requestedBySceneIDSet    bool
}

// WindowBuilder is a consuming builder for a Tauri Window.
// State lives behind *windowBuilderState so taking invalidates all copies.
type WindowBuilder struct {
	state *windowBuilderState
}

// NewWindowBuilder mirrors WindowBuilder::new.
func NewWindowBuilder(manager Manager, label string) *WindowBuilder {
	if manager == nil || manager.AppHandle() == nil || manager.AppHandle().RuntimeType() == nil {
		return &WindowBuilder{state: &windowBuilderState{
			manager:   manager,
			label:     label,
			setterErr: wrapRuntimeErr(rt.InvalidArgumentError{What: "manager runtime type is nil"}),
		}}
	}
	return &WindowBuilder{state: &windowBuilderState{
		manager:   manager,
		label:     label,
		rtBuilder: manager.AppHandle().RuntimeType().NewWindowBuilder(),
	}}
}

// WindowBuilderFromConfig mirrors WindowBuilder::from_config (src/window/mod.rs:249-280).
func WindowBuilderFromConfig(manager Manager, config *tauriutils.WindowConfig) (*WindowBuilder, error) {
	if manager == nil || manager.AppHandle() == nil || manager.AppHandle().RuntimeType() == nil {
		return nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "manager runtime type is nil"})
	}
	if config == nil {
		return nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "window config is nil"})
	}
	rtb := manager.AppHandle().RuntimeType().NewWindowBuilderWithConfig(config)
	b := &WindowBuilder{state: &windowBuilderState{
		manager:                  manager,
		label:                    config.Label,
		rtBuilder:                rtb,
		windowEffects:            cloneWindowEffects(config.WindowEffects),
		createdByActivityNameSet: config.CreatedByActivityName != nil,
		requestedBySceneIDSet:    config.RequestedBySceneIdentifier != nil,
	}}
	if isDesktopOS(windowGOOS) && config.Parent != nil {
		parent := manager.GetWindow(*config.Parent)
		if parent == nil {
			b.Close()
			return nil, &Error{Kind: ErrKindWindowNotFound}
		}
		b, err := b.Parent(parent)
		if err != nil {
			return nil, err
		}
		return b, nil
	}
	return b, nil
}

func cloneWindowEffects(in *tauriutils.WindowEffectsConfig) *tauriutils.WindowEffectsConfig {
	if in == nil {
		return nil
	}
	cp := *in
	if in.Effects != nil {
		cp.Effects = append([]tauriutils.WindowEffect(nil), in.Effects...)
	}
	return &cp
}

func (b *WindowBuilder) take() (*windowBuilderState, error) {
	if b == nil || b.state == nil {
		return nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "window builder is nil"})
	}
	if b.state.used.Swap(true) {
		return nil, wrapRuntimeErr(rt.AlreadyUsedError{What: "window builder"})
	}
	return b.state, nil
}

// mutate takes ownership of b's state, applies fn, and returns a fresh *WindowBuilder.
func (b *WindowBuilder) mutate(fn func(s *windowBuilderState)) *WindowBuilder {
	s, err := b.take()
	if err != nil {
		return &WindowBuilder{state: &windowBuilderState{setterErr: err}}
	}
	if s.setterErr == nil && s.rtBuilder != nil {
		fn(s)
	}
	s.used.Store(false)
	return &WindowBuilder{state: s}
}

// Close releases any untransferred native WindowBuilder and clears callbacks once.
func (b *WindowBuilder) Close() {
	if b == nil || b.state == nil || b.state.used.Swap(true) {
		return
	}
	if b.state.rtBuilder != nil {
		b.state.rtBuilder.Close()
		b.state.rtBuilder = nil
	}
	m := b.state.menu
	b.state.onMenuEvent = nil
	b.state.menu = nil
	windowCloseMenu(m)
}

// --- Consuming setters (exact upstream order) ---

func (b *WindowBuilder) Menu(menu *Menu) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) {
		prev := s.menu
		s.menu = windowCloneMenu(menu)
		windowCloseMenu(prev)
	})
}
func (b *WindowBuilder) OnMenuEvent(f func(*Window, MenuEvent)) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.onMenuEvent = f })
}
func (b *WindowBuilder) Center() *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Center() })
}
func (b *WindowBuilder) Position(x, y float64) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Position(x, y) })
}
func (b *WindowBuilder) InnerSize(width, height float64) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.InnerSize(width, height) })
}
func (b *WindowBuilder) MinInnerSize(minWidth, minHeight float64) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.MinInnerSize(minWidth, minHeight) })
}
func (b *WindowBuilder) MaxInnerSize(maxWidth, maxHeight float64) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.MaxInnerSize(maxWidth, maxHeight) })
}
func (b *WindowBuilder) InnerSizeConstraints(constraints rt.WindowSizeConstraints) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.InnerSizeConstraints(constraints) })
}
func (b *WindowBuilder) PreventOverflow() *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.PreventOverflow() })
}
func (b *WindowBuilder) PreventOverflowWithMargin(margin dpi.Size) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.PreventOverflowWithMargin(margin) })
}
func (b *WindowBuilder) Resizable(resizable bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Resizable(resizable) })
}
func (b *WindowBuilder) Maximizable(maximizable bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Maximizable(maximizable) })
}
func (b *WindowBuilder) Minimizable(minimizable bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Minimizable(minimizable) })
}
func (b *WindowBuilder) Closable(closable bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Closable(closable) })
}
func (b *WindowBuilder) Title(title string) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Title(title) })
}
func (b *WindowBuilder) Fullscreen(fullscreen bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Fullscreen(fullscreen) })
}
func (b *WindowBuilder) Focus() *WindowBuilder { return b.Focused(true) }
func (b *WindowBuilder) Focused(focused bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Focused(focused) })
}
func (b *WindowBuilder) Focusable(focusable bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Focusable(focusable) })
}
func (b *WindowBuilder) Maximized(maximized bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Maximized(maximized) })
}
func (b *WindowBuilder) Visible(visible bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Visible(visible) })
}
func (b *WindowBuilder) Transparent(transparent bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Transparent(transparent) })
}
func (b *WindowBuilder) Decorations(decorations bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Decorations(decorations) })
}
func (b *WindowBuilder) AlwaysOnBottom(alwaysOnBottom bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.AlwaysOnBottom(alwaysOnBottom) })
}
func (b *WindowBuilder) AlwaysOnTop(alwaysOnTop bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.AlwaysOnTop(alwaysOnTop) })
}
func (b *WindowBuilder) VisibleOnAllWorkspaces(visible bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.VisibleOnAllWorkspaces(visible) })
}
func (b *WindowBuilder) ContentProtected(protected bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.ContentProtected(protected) })
}
func (b *WindowBuilder) Icon(icon image.Image) (*WindowBuilder, error) {
	s, err := b.take()
	if err != nil {
		return nil, err
	}
	if s.setterErr != nil {
		if s.rtBuilder != nil {
			s.rtBuilder.Close()
		}
		return nil, s.setterErr
	}
	if s.rtBuilder == nil {
		return nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "runtime window builder is nil"})
	}
	next, err := s.rtBuilder.Icon(imageToRuntimeIcon(icon))
	if err != nil {
		// Contract: Icon closes the receiver on error.
		s.rtBuilder = nil
		s.onMenuEvent = nil
		return nil, wrapRuntimeErr(err)
	}
	s.rtBuilder = next
	s.used.Store(false)
	return &WindowBuilder{state: s}, nil
}
func (b *WindowBuilder) SkipTaskbar(skip bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.SkipTaskbar(skip) })
}
func (b *WindowBuilder) BackgroundColor(color Color) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.BackgroundColor(color) })
}
func (b *WindowBuilder) Shadow(enable bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Shadow(enable) })
}
func (b *WindowBuilder) WindowClassname(classname string) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.WindowClassname(classname) })
}
func (b *WindowBuilder) NoRedirectionBitmap(enable bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.NoRedirectionBitmap(enable) })
}
func (b *WindowBuilder) DragAndDrop(enabled bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.DragAndDrop(enabled) })
}
func (b *WindowBuilder) TitleBarStyle(style tauriutils.TitleBarStyle) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.TitleBarStyle(style) })
}
func (b *WindowBuilder) HiddenTitle(hidden bool) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.HiddenTitle(hidden) })
}
func (b *WindowBuilder) TabbingIdentifier(id string) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.TabbingIdentifier(id) })
}
func (b *WindowBuilder) Theme(theme *tauriutils.Theme) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Theme(theme) })
}
func (b *WindowBuilder) Effects(effects tauriutils.WindowEffectsConfig) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.windowEffects = cloneWindowEffects(&effects) })
}
func (b *WindowBuilder) OwnerRaw(owner uintptr) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Owner(owner) })
}
func (b *WindowBuilder) ParentRaw(parent uintptr) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.Parent(parent) })
}
func (b *WindowBuilder) TransientForRaw(parent any) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.TransientFor(parent) })
}
func (b *WindowBuilder) Parent(parent *Window) (*WindowBuilder, error) {
	s, err := b.take()
	if err != nil {
		return nil, err
	}
	if s.setterErr != nil {
		if s.rtBuilder != nil {
			s.rtBuilder.Close()
		}
		return nil, s.setterErr
	}
	if parent == nil {
		s.rtBuilder.Close()
		s.rtBuilder = nil
		return nil, &Error{Kind: ErrKindWindowNotFound}
	}
	switch windowGOOS {
	case "windows":
		hwnd, err := parent.HWND()
		if err != nil {
			s.rtBuilder.Close()
			s.rtBuilder = nil
			return nil, err
		}
		s.rtBuilder = s.rtBuilder.Owner(hwnd)
	case "darwin":
		nsWin, err := parent.NSWindow()
		if err != nil {
			s.rtBuilder.Close()
			s.rtBuilder = nil
			return nil, err
		}
		s.rtBuilder = s.rtBuilder.Parent(nsWin)
	case "linux", "dragonfly", "freebsd", "netbsd", "openbsd":
		gtkWin, err := parent.GTKWindow()
		if err != nil {
			s.rtBuilder.Close()
			s.rtBuilder = nil
			return nil, err
		}
		s.rtBuilder = s.rtBuilder.TransientFor(gtkWin)
	}
	s.used.Store(false)
	return &WindowBuilder{state: s}, nil
}
func (b *WindowBuilder) Owner(owner *Window) (*WindowBuilder, error) {
	return b.Parent(owner)
}
func (b *WindowBuilder) TransientFor(parent *Window) (*WindowBuilder, error) {
	return b.Parent(parent)
}
func (b *WindowBuilder) ActivityName(className string) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) { s.rtBuilder = s.rtBuilder.ActivityName(className) })
}
func (b *WindowBuilder) CreatedByActivityName(className string) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) {
		s.createdByActivityNameSet = true
		s.rtBuilder = s.rtBuilder.CreatedByActivityName(className)
	})
}
func (b *WindowBuilder) RequestedBySceneIdentifier(id string) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) {
		s.requestedBySceneIDSet = true
		s.rtBuilder = s.rtBuilder.RequestedBySceneIdentifier(id)
	})
}

// Build creates a new Window (src/window/mod.rs:344-346).
func (b *WindowBuilder) Build() (*Window, error) {
	return b.buildInternal(nil)
}

func (b *WindowBuilder) buildInternal(webview *rt.PendingWebview) (*Window, error) {
	win, _, err := b.buildWithWebview(webview)
	return win, err
}

// buildWithWebview mirrors WindowBuilder::build_internal while also returning
// any DetachedWindowWebview produced by runtime CreateWindow so WebviewWindow
// can attach it without editing manager_*.go. webview is always consumed
// (closed on every error path via pending.Close).
func (b *WindowBuilder) buildWithWebview(webview *rt.PendingWebview) (*Window, *rt.DetachedWindowWebview, error) {
	s, err := b.take()
	if err != nil {
		if webview != nil {
			webview.Close()
		}
		return nil, nil, err
	}
	defer func() {
		m := s.menu
		s.onMenuEvent = nil
		s.menu = nil
		windowCloseMenu(m)
	}()
	if s.setterErr == nil && s.rtBuilder != nil {
		s.setterErr = s.inheritMobileOwner(windowGOOS)
	}
	if s.setterErr != nil {
		if s.rtBuilder != nil {
			s.rtBuilder.Close()
			s.rtBuilder = nil
		}
		if webview != nil {
			webview.Close()
		}
		return nil, nil, s.setterErr
	}
	if s.rtBuilder == nil {
		if webview != nil {
			webview.Close()
		}
		return nil, nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "runtime window builder is nil"})
	}

	var theme *tauriutils.Theme
	if isDesktopOS(windowGOOS) {
		theme = s.rtBuilder.GetTheme()
	}
	pending, err := rt.NewPendingWindow(s.rtBuilder, s.label)
	s.rtBuilder = nil // ownership transferred to NewPendingWindow (even on error)
	if err != nil {
		if webview != nil {
			webview.Close()
		}
		return nil, nil, wrapRuntimeErr(err)
	}
	defer pending.Close()

	if webview != nil {
		pending.SetWebview(webview)
	}

	appManager := s.manager.manager()
	if err := prepareWindowFn(appManager, pending); err != nil {
		return nil, nil, err
	}

	var windowMenu *WindowMenu
	if isDesktopOS(windowGOOS) {
		if s.menu != nil {
			windowMenu = &WindowMenu{Menu: windowCloneMenu(s.menu), IsAppWide: false}
		} else if mp, ok := any(s.manager.AppHandle()).(appMenuProvider); ok {
			if appMenu := mp.Menu(); appMenu != nil {
				windowMenu = &WindowMenu{Menu: windowCloneMenu(appMenu), IsAppWide: true}
			}
		} else {
			appManager.Menu.mu.Lock()
			appMenu := windowCloneMenu(appManager.Menu.menu)
			appManager.Menu.mu.Unlock()
			if appMenu != nil {
				windowMenu = &WindowMenu{Menu: appMenu, IsAppWide: true}
			}
		}
	}
	attachedMenu := false
	defer func() {
		if !attachedMenu && windowMenu != nil {
			windowCloseMenu(windowMenu.Menu)
		}
	}()

	var handler func(rt.RawWindow)
	if isDesktopOS(windowGOOS) {
		handler, err = prepareWindowMenuHandlerFn(&appManager.Menu, windowMenu, theme)
		if err != nil {
			return nil, nil, err
		}
	}

	var detached rt.DetachedWindow
	if rp, ok := s.manager.(windowRuntimeProvider); ok && rp.Runtime() != nil {
		detached, err = rp.Runtime().CreateWindow(pending, handler)
	} else if d, ok := s.manager.(*Window); ok {
		detached, err = d.detached.Dispatcher.CreateWindow(pending, handler)
	} else {
		detached, err = s.manager.AppHandle().RuntimeHandle().CreateWindow(pending, handler)
	}
	if err != nil {
		return nil, nil, wrapRuntimeErr(err)
	}

	win, err := attachWindowFn(appManager, s.manager.AppHandle(), detached, windowMenu)
	if err != nil {
		// Release the runtime-owned window if attachment fails so it cannot leak.
		_ = detached.Dispatcher.Destroy()
		return nil, nil, err
	}
	attachedMenu = true

	if detached.Webview != nil {
		if _, err := attachWebviewFn(appManager, win, detached.Webview.Webview, detached.Webview.UseHTTPSScheme); err != nil {
			_ = detached.Dispatcher.Destroy()
			appManager.OnWindowClose(win.Label())
			return nil, nil, err
		}
	}

	if isDesktopOS(windowGOOS) && s.onMenuEvent != nil {
		win.OnMenuEvent(s.onMenuEvent)
	}

	effects := s.windowEffects
	label := win.Label()
	_ = win.RunOnMainThread(func() {
		if effects != nil && windowEffectsHook != nil {
			_ = windowEffectsHook(win, effects)
		}
		_ = win.Emit("tauri://window-created", struct {
			Label string `json:"label"`
		}{Label: label})
	})
	return win, detached.Webview, nil
}

// --- EffectsBuilder (src/window/mod.rs:2559-2611) ---

// EffectsBuilder builds a tauriutils.WindowEffectsConfig.
type EffectsBuilder struct {
	cfg tauriutils.WindowEffectsConfig
}

// NewEffectsBuilder mirrors EffectsBuilder::new.
func NewEffectsBuilder() *EffectsBuilder { return &EffectsBuilder{} }

// EffectsBuilderFrom mirrors From<WindowEffectsConfig> for EffectsBuilder.
func EffectsBuilderFrom(cfg tauriutils.WindowEffectsConfig) *EffectsBuilder {
	var cp tauriutils.WindowEffectsConfig
	if c := cloneWindowEffects(&cfg); c != nil {
		cp = *c
	}
	return &EffectsBuilder{cfg: cp}
}

func (e *EffectsBuilder) Effect(effect Effect) *EffectsBuilder {
	e.cfg.Effects = append(e.cfg.Effects, effect)
	return e
}
func (e *EffectsBuilder) Effects(effects ...Effect) *EffectsBuilder {
	e.cfg.Effects = append(e.cfg.Effects, effects...)
	return e
}
func (e *EffectsBuilder) ClearEffects() *EffectsBuilder {
	e.cfg.Effects = nil
	return e
}
func (e *EffectsBuilder) State(state EffectState) *EffectsBuilder {
	s := state
	e.cfg.State = &s
	return e
}
func (e *EffectsBuilder) Radius(radius float64) *EffectsBuilder {
	r := radius
	e.cfg.Radius = &r
	return e
}
func (e *EffectsBuilder) Color(color Color) *EffectsBuilder {
	c := color
	e.cfg.Color = &c
	return e
}
func (e *EffectsBuilder) Interactive(interactive bool) *EffectsBuilder {
	e.cfg.Interactive = interactive
	return e
}
func (e *EffectsBuilder) Build() tauriutils.WindowEffectsConfig {
	if c := cloneWindowEffects(&e.cfg); c != nil {
		return *c
	}
	return tauriutils.WindowEffectsConfig{}
}

// App and AppHandle return None. A window-backed manager provides Some,
// including an empty identifier and errors from its dispatcher.
func (s *windowBuilderState) inheritMobileOwner(os string) error {
	switch s.manager.(type) {
	case *App, *AppHandle:
		return nil
	}
	switch os {
	case "android":
		if !s.createdByActivityNameSet {
			if owner, ok := s.manager.(interface{ ActivityName() (string, error) }); ok {
				name, err := owner.ActivityName()
				if err != nil {
					return err
				}
				s.rtBuilder = s.rtBuilder.CreatedByActivityName(name)
			}
		}
	case "ios":
		if !s.requestedBySceneIDSet {
			if owner, ok := s.manager.(interface{ SceneIdentifier() (string, error) }); ok {
				id, err := owner.SceneIdentifier()
				if err != nil {
					return err
				}
				s.rtBuilder = s.rtBuilder.RequestedBySceneIdentifier(id)
			}
		}
	}
	return nil
}
