// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/window/mod.rs.
//
// Ownership and locking:
//   - A WindowBuilder is a handle that every setter and Build move on, see owned. A setter or a Build
//     that fails closes the runtime builder, the menu and the callback.
//   - A pending window and its webview are closed unless the runtime took them, and what fails after
//     the window exists destroys it.
//   - A window owns its menu until OnWindowClose. From then on it takes no other one. Upstream drops
//     the menu with the last handle of the window, which Go cannot see. The listener for menu events
//     belongs to the label and stays, as upstream: the next window with the label has it.
//   - Work for the main thread that owns a menu goes through AppManager.jobs, which releases it also
//     if the event loop ends first.
//   - No lock is held while the runtime, a menu's drop or a function of the user runs.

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
	"github.com/choism4/gouri/internal/port/wry/wkwebview"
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

type monitorJSON struct {
	Name        *string              `json:"name"`
	Size        physicalSizeJSON     `json:"size"`
	Position    physicalPositionJSON `json:"position"`
	WorkArea    *rt.PhysicalRect     `json:"workArea,omitempty"`
	ScaleFactor float64              `json:"scaleFactor"`
}

func (m Monitor) wire(withWorkArea bool) monitorJSON {
	v := monitorJSON{
		Name:        m.Name,
		Size:        physicalSizeJSON{Width: m.Size.Width, Height: m.Size.Height},
		Position:    physicalPositionJSON{X: m.Position.X, Y: m.Position.Y},
		ScaleFactor: m.ScaleFactor,
	}
	if withWorkArea {
		v.WorkArea = &m.WorkArea
	}
	return v
}

// MarshalJSON serializes Monitor in camelCase using serdejson.
func (m Monitor) MarshalJSON() ([]byte, error) {
	s, err := serdejson.Marshal(m.wire(true))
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

// windowMenuHooks is what Menu does with the native menu of a window, on the main thread.
type windowMenuHooks interface {
	initForWindowNative(w *Window, theme *tauriutils.Theme)
	removeForWindowNative(w *Window)
	hideForWindowNative(w *Window)
	showForWindowNative(w *Window)
	isVisibleOnWindowNative(w *Window) bool
	setThemeForWindowNative(w *Window, theme *tauriutils.Theme)
}

// windowGOOS mirrors cfg(target_os) checks; tests may temporarily override it.
var windowGOOS = runtime.GOOS

// windowOfNSView is [view window], or 0. A test replaces it, since only macOS has one.
var windowOfNSView = nsViewWindow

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

// appKitWindowHandle is what the runtime gives on macOS: raw_window_handle::AppKitWindowHandle.
type appKitWindowHandle = wkwebview.AppKitWindowHandle

// windowRawHandleWin32 is one form of the handle that the runtime gives on Windows. The other is a uintptr.
type windowRawHandleWin32 interface {
	HWND() uintptr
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
	closed   bool // under menuMu: the window is gone and owns no menu any more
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

// AddChild adds a webview as a child of this window (src/window/mod.rs:1226-1243).
// It runs WebviewBuilder.Build on the main thread and waits for the result.
// Using AppManager.jobs guarantees webviewBuilder is closed and the caller
// unblocks if posting fails, the closure panics, or the event loop ends first.
func (w *Window) AddChild(webviewBuilder *WebviewBuilder, position dpi.Position, size dpi.Size) (*Webview, error) {
	if w == nil || w.detached.Dispatcher == nil {
		webviewBuilder.Close()
		return nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "window dispatcher is nil"})
	}
	type result struct {
		webview *Webview
		err     error
	}
	ch := make(chan result, 1)
	var sent atomic.Bool
	postErr := w.manager().jobs.run(
		w.detached.Dispatcher.RunOnMainThread,
		func() {
			v, err := webviewBuilder.Build(w, position, size)
			sent.Store(true)
			ch <- result{webview: v, err: err}
		},
		func() {
			webviewBuilder.Close()
			if !sent.Load() {
				ch <- result{err: wrapRuntimeErr(rt.FailedToSendMessageError{})}
			}
		},
	)
	if postErr != nil {
		return nil, wrapRuntimeErr(postErr)
	}
	res := <-ch
	return res.webview, res.err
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

// OnMenuEvent registers a global menu event listener keyed by this window's label, in place of the one
// before. As upstream it stays when the window is closed, and a closed window can register one too: it
// runs for the window that has the label at the time of the event.
func (w *Window) OnMenuEvent(f func(*Window, MenuEvent)) {
	m := &w.manager().Menu
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.windows == nil {
		m.windows = make(map[string]func(*Window, MenuEvent))
	}
	m.windows[w.Label()] = f
}

// releaseMenu is the drop of the menu, when the window is closed.
func (w *Window) releaseMenu() {
	w.menuMu.Lock()
	if w.closed {
		w.menuMu.Unlock()
		return
	}
	w.closed = true
	old := w.menu
	w.menu = nil
	w.menuMu.Unlock()
	if old != nil {
		closeMenu(old.Menu)
	}
}

func (w *Window) isClosed() bool {
	w.menuMu.Lock()
	defer w.menuMu.Unlock()
	return w.closed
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

// Menu returns a handle of its own for this window's current menu, or nil.
func (w *Window) Menu() *Menu {
	w.menuMu.Lock()
	defer w.menuMu.Unlock()
	if w.menu == nil {
		return nil
	}
	return cloneMenu(w.menu.Menu)
}

// onMain runs f with the native part of menu on the main thread, and closes menu after that or if f
// never runs.
func (w *Window) onMain(menu *Menu, f func(windowMenuHooks)) error {
	return wrapRuntimeErr(w.manager().jobs.run(w.detached.Dispatcher.RunOnMainThread, func() {
		if hooks, ok := any(menu).(windowMenuHooks); ok {
			f(hooks)
		}
	}, func() { closeMenu(menu) }))
}

// withMenu is onMain for the menu that the window has. macOS has no menus on windows.
func (w *Window) withMenu(f func(windowMenuHooks)) error {
	if windowGOOS == "darwin" {
		return nil
	}
	menu := w.Menu()
	if menu == nil {
		return nil
	}
	return w.onMain(menu, f)
}

// SetMenu removes any previous menu and gives the window a handle of its own for menu, which the
// caller keeps. The caller also owns the previous menu that it returns.
func (w *Window) SetMenu(menu *Menu) (*Menu, error) {
	prev, err := w.RemoveMenu()
	if err != nil || menu == nil {
		return prev, err
	}
	w.manager().Menu.insert(menu)
	if err := w.installMenu(menu); err != nil {
		closeMenu(prev)
		w.manager().RemoveMenuFromStashByID(menu.ID())
		return nil, err
	}
	return prev, nil
}

func (w *Window) installMenu(menu *Menu) error {
	if windowGOOS != "darwin" {
		var theme *tauriutils.Theme
		if windowGOOS == "windows" {
			if th, err := w.Theme(); err == nil {
				theme = &th
			}
		}
		if err := w.onMain(cloneMenu(menu), func(h windowMenuHooks) { h.initForWindowNative(w, theme) }); err != nil {
			return err
		}
	}
	// The window may have been closed on the main thread, or have got another menu there.
	next := &WindowMenu{Menu: cloneMenu(menu)}
	w.menuMu.Lock()
	closed, old := w.closed, w.menu
	if closed {
		old = next
	} else {
		w.menu = next
	}
	w.menuMu.Unlock()
	if old != nil {
		closeMenu(old.Menu)
	}
	if closed {
		return &Error{Kind: ErrKindWindowNotFound}
	}
	return nil
}

// RemoveMenu removes and returns this window's menu, which the caller then owns.
func (w *Window) RemoveMenu() (*Menu, error) {
	w.menuMu.Lock()
	old := w.menu
	w.menu = nil
	w.menuMu.Unlock()
	if old == nil {
		return nil, nil
	}
	var err error
	if windowGOOS != "darwin" {
		err = w.onMain(cloneMenu(old.Menu), func(h windowMenuHooks) { h.removeForWindowNative(w) })
	}
	// Another window or the application may use the same menu, and then it stays in the stash.
	w.manager().RemoveMenuFromStashByID(old.Menu.ID())
	if err != nil {
		closeMenu(old.Menu)
		return nil, err
	}
	return old.Menu, nil
}

// HideMenu hides this window's menu (no-op on macOS).
func (w *Window) HideMenu() error {
	return w.withMenu(func(h windowMenuHooks) { h.hideForWindowNative(w) })
}

// ShowMenu shows this window's menu (no-op on macOS).
func (w *Window) ShowMenu() error {
	return w.withMenu(func(h windowMenuHooks) { h.showForWindowNative(w) })
}

// IsMenuVisible reports whether this window's menu is visible (false on macOS or when absent). It is
// also false if the event loop ends before it could look, like rx.recv().unwrap_or(false).
func (w *Window) IsMenuVisible() (bool, error) {
	if windowGOOS == "darwin" {
		return false, nil
	}
	menu := w.Menu()
	if menu == nil {
		return false, nil
	}
	visible := false
	done := make(chan struct{})
	if err := w.manager().jobs.run(w.detached.Dispatcher.RunOnMainThread, func() {
		if hooks, ok := any(menu).(windowMenuHooks); ok {
			visible = hooks.isVisibleOnWindowNative(w)
		}
	}, func() {
		defer close(done)
		closeMenu(menu)
	}); err != nil {
		return false, wrapRuntimeErr(err)
	}
	<-done
	return visible, nil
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

// DisplayHandle is raw_window_handle::HasDisplayHandle for a Window.
func (w *Window) DisplayHandle() (any, error) { return w.AppHandle().DisplayHandle() }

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

// NSWindow is ns_window. The window is borrowed. A view that is in no window is ErrKindInvalidWindowHandle, where
// upstream panics.
func (w *Window) NSWindow() (uintptr, error) {
	h, err := w.detached.Dispatcher.WindowHandle()
	if err != nil {
		return 0, wrapRuntimeErr(err)
	}
	if wh, ok := h.(interface{ NSWindow() uintptr }); ok && wh.NSWindow() != 0 {
		return wh.NSWindow(), nil
	}
	if h, ok := h.(appKitWindowHandle); ok && h.NSView != 0 {
		if window := windowOfNSView(uintptr(h.NSView)); window != 0 {
			return window, nil
		}
	}
	return 0, &Error{Kind: ErrKindInvalidWindowHandle}
}

// NSView is ns_view. The view is borrowed.
func (w *Window) NSView() (uintptr, error) {
	h, err := w.detached.Dispatcher.WindowHandle()
	if err != nil {
		return 0, wrapRuntimeErr(err)
	}
	if wh, ok := h.(interface{ NSView() uintptr }); ok && wh.NSView() != 0 {
		return wh.NSView(), nil
	}
	if h, ok := h.(appKitWindowHandle); ok && h.NSView != 0 {
		return uintptr(h.NSView), nil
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
		return w.withMenu(func(h windowMenuHooks) { h.setThemeForWindowNative(w, theme) })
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
	menu          *Menu            // owned
	onMenuEvent   func(*Window, MenuEvent)
	windowEffects *tauriutils.WindowEffectsConfig
	setterErr     error

	createdByActivityNameSet bool
	requestedBySceneIDSet    bool
}

// discard is the drop of the builder.
func (s *windowBuilderState) discard() {
	b, m := s.rtBuilder, s.menu
	s.rtBuilder, s.menu, s.onMenuEvent = nil, nil, nil
	defer closeMenu(m)
	if b != nil {
		b.Close()
	}
}

// ready says why the runtime builder cannot be used.
func (s *windowBuilderState) ready() error {
	if s.setterErr == nil && s.rtBuilder == nil {
		return wrapRuntimeErr(rt.InvalidArgumentError{What: "runtime window builder is nil"})
	}
	return s.setterErr
}

// WindowBuilder is a consuming builder for a Tauri Window. Every setter returns the next handle and
// leaves this one and its copies empty, also for Close.
type WindowBuilder struct {
	state owned[windowBuilderState]
}

// NewWindowBuilder mirrors WindowBuilder::new.
func NewWindowBuilder(manager Manager, label string) *WindowBuilder {
	if manager == nil || manager.AppHandle() == nil || manager.AppHandle().RuntimeType() == nil {
		return &WindowBuilder{newOwned(&windowBuilderState{
			manager:   manager,
			label:     label,
			setterErr: wrapRuntimeErr(rt.InvalidArgumentError{What: "manager runtime type is nil"}),
		})}
	}
	return &WindowBuilder{newOwned(&windowBuilderState{
		manager:   manager,
		label:     label,
		rtBuilder: manager.AppHandle().RuntimeType().NewWindowBuilder(),
	})}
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
	b := &WindowBuilder{newOwned(&windowBuilderState{
		manager:                  manager,
		label:                    config.Label,
		rtBuilder:                rtb,
		windowEffects:            cloneWindowEffects(config.WindowEffects),
		createdByActivityNameSet: config.CreatedByActivityName != nil,
		requestedBySceneIDSet:    config.RequestedBySceneIdentifier != nil,
	})}
	if isDesktopOS(windowGOOS) && config.Parent != nil {
		parent := manager.GetWindow(*config.Parent)
		if parent == nil {
			b.Close()
			return nil, &Error{Kind: ErrKindWindowNotFound}
		}
		return b.Parent(parent)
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
	if b == nil || b.state.p == nil {
		return nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "window builder is nil"})
	}
	if s := b.state.take(); s != nil {
		return s, nil
	}
	return nil, wrapRuntimeErr(rt.AlreadyUsedError{What: "window builder"})
}

// try moves the builder through fn, which may fail. The builder is dropped then, and if fn panics.
func (b *WindowBuilder) try(fn func(s *windowBuilderState) error) (*WindowBuilder, error) {
	s, err := b.take()
	if err != nil {
		return nil, err
	}
	kept := false
	defer func() {
		if !kept {
			s.discard()
		}
	}()
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := fn(s); err != nil {
		return nil, err
	}
	kept = true
	return &WindowBuilder{newOwned(s)}, nil
}

// mutate is try for a setter that returns no error. The next one that can, or Build, returns it.
func (b *WindowBuilder) mutate(fn func(s *windowBuilderState)) *WindowBuilder {
	next, err := b.try(func(s *windowBuilderState) error { fn(s); return nil })
	if err != nil {
		return &WindowBuilder{newOwned(&windowBuilderState{setterErr: err})}
	}
	return next
}

// Close is the drop of a builder that is not built.
func (b *WindowBuilder) Close() {
	if b == nil {
		return
	}
	if s := b.state.take(); s != nil {
		s.discard()
	}
}

// --- Consuming setters (exact upstream order) ---

func (b *WindowBuilder) Menu(menu *Menu) *WindowBuilder {
	return b.mutate(func(s *windowBuilderState) {
		prev := s.menu
		s.menu = cloneMenu(menu)
		closeMenu(prev)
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
	return b.try(func(s *windowBuilderState) error {
		// The runtime builder is moved, and closed if it returns an error.
		rtb := s.rtBuilder
		s.rtBuilder = nil
		next, err := rtb.Icon(imageToRuntimeIcon(icon))
		if err != nil {
			return wrapRuntimeErr(err)
		}
		s.rtBuilder = next
		return nil
	})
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
	return b.try(func(s *windowBuilderState) error {
		if parent == nil {
			return &Error{Kind: ErrKindWindowNotFound}
		}
		switch windowGOOS {
		case "windows":
			hwnd, err := parent.HWND()
			if err != nil {
				return err
			}
			s.rtBuilder = s.rtBuilder.Owner(hwnd)
		case "darwin":
			nsWin, err := parent.NSWindow()
			if err != nil {
				return err
			}
			s.rtBuilder = s.rtBuilder.Parent(nsWin)
		case "linux", "dragonfly", "freebsd", "netbsd", "openbsd":
			gtkWin, err := parent.GTKWindow()
			if err != nil {
				return err
			}
			if r, ok := gtkWin.(interface{ Release() }); ok { // the reference is ours, and TransientFor borrows it
				defer func() { _ = parent.AppHandle().RuntimeHandle().ReleaseOnMainThread(r.Release) }()
			}
			s.rtBuilder = s.rtBuilder.TransientFor(gtkWin)
		}
		return nil
	})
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
// can attach it without editing manager_*.go. It takes webview in all cases.
func (b *WindowBuilder) buildWithWebview(webview *rt.PendingWebview) (*Window, *rt.DetachedWindowWebview, error) {
	defer func() { webview.Close() }() // until the pending window has it
	s, err := b.take()
	if err != nil {
		return nil, nil, err
	}
	defer s.discard()
	if err := s.ready(); err != nil {
		return nil, nil, err
	}

	var theme *tauriutils.Theme
	if isDesktopOS(windowGOOS) {
		theme = s.rtBuilder.GetTheme()
	}
	if windowGOOS == "android" && !s.createdByActivityNameSet {
		if name, ok, err := managerActivityName(s.manager); err != nil {
			return nil, nil, wrapRuntimeErr(err)
		} else if ok {
			s.rtBuilder = s.rtBuilder.CreatedByActivityName(name)
		}
	}
	if windowGOOS == "ios" && !s.requestedBySceneIDSet {
		if id, ok, err := managerSceneIdentifier(s.manager); err != nil {
			return nil, nil, wrapRuntimeErr(err)
		} else if ok {
			s.rtBuilder = s.rtBuilder.RequestedBySceneIdentifier(id)
		}
	}

	rtBuilder := s.rtBuilder
	s.rtBuilder = nil // NewPendingWindow takes it, also if it fails
	pending, err := rt.NewPendingWindow(rtBuilder, s.label)
	if err != nil {
		return nil, nil, wrapRuntimeErr(err)
	}
	defer pending.Close()
	if webview != nil {
		pending.SetWebview(webview)
		webview = nil // the runtime may take it from the pending window later than this function runs
	}

	appManager := s.manager.manager()
	if err := prepareWindowFn(appManager, pending); err != nil {
		return nil, nil, err
	}

	var windowMenu *WindowMenu // owned until the window has it
	var handler func(rt.RawWindow)
	if isDesktopOS(windowGOOS) {
		if s.menu != nil {
			windowMenu = &WindowMenu{Menu: s.menu}
			s.menu = nil
		} else if appMenu := s.manager.AppHandle().Menu(); appMenu != nil {
			windowMenu = &WindowMenu{Menu: appMenu, IsAppWide: true}
		}
		attached := windowMenu
		defer func() {
			if windowMenu != nil {
				id := attached.Menu.ID()
				closeMenu(attached.Menu)
				appManager.RemoveMenuFromStashByID(id)
			}
		}()
		if handler, err = prepareWindowMenuHandlerFn(&appManager.Menu, windowMenu, theme); err != nil {
			return nil, nil, err
		}
	}

	detached, err := managerRuntime(s.manager).createWindow(pending, handler)
	if err != nil {
		return nil, nil, wrapRuntimeErr(err)
	}
	win, err := attachWindowFn(appManager, s.manager.AppHandle(), detached, windowMenu)
	if err != nil {
		// Upstream cannot fail here. AttachWindow does if the runtime gave no dispatcher, so there is
		// nothing to destroy.
		return nil, nil, err
	}
	windowMenu = nil

	if detached.Webview != nil {
		wv, err := attachWebviewFn(appManager, win, detached.Webview.Webview, detached.Webview.UseHTTPSScheme)
		if err != nil {
			// The window keeps its label until its Destroyed event, which would else remove the next one.
			if win.Destroy() != nil {
				appManager.closeWindow(win)
				win.table.CloseAll()
			}
			return nil, nil, err
		}
		// A callback may have destroyed the window before it had its webview.
		if win.isClosed() {
			appManager.closeWebview(wv)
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

// createWindow is RuntimeOrDispatch::create_window: the runtime while the application is not running,
// the window that is the manager, or else the handle.
func (r runtimeOrDispatch) createWindow(p *rt.PendingWindow, handler func(rt.RawWindow)) (rt.DetachedWindow, error) {
	switch {
	case r.loop != nil:
		return r.loop.CreateWindow(p, handler)
	case r.dispatcher != nil:
		return r.dispatcher.CreateWindow(p, handler)
	default:
		return r.handle.CreateWindow(p, handler)
	}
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
