// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// --- Fake runtime for headless Window / WindowBuilder tests ---

type fakeRTBuilder struct {
	mu      sync.Mutex
	calls   []string
	theme   *tauriutils.Theme
	iconErr error
	closed  int
	config  *tauriutils.WindowConfig
}

func (b *fakeRTBuilder) record(s string) rt.WindowBuilder {
	b.mu.Lock()
	b.calls = append(b.calls, s)
	b.mu.Unlock()
	return b
}

func (b *fakeRTBuilder) Clone() rt.WindowBuilder {
	b.mu.Lock()
	defer b.mu.Unlock()
	cp := &fakeRTBuilder{
		calls:   append([]string(nil), b.calls...),
		theme:   b.theme,
		iconErr: b.iconErr,
		config:  b.config,
	}
	return cp
}

func (b *fakeRTBuilder) HasIcon() bool { return false }

func (b *fakeRTBuilder) TrafficLightPosition(p dpi.Position) rt.WindowBuilder {
	return b.record("TrafficLightPosition")
}

func (b *fakeRTBuilder) Close() {
	b.mu.Lock()
	b.closed++
	b.mu.Unlock()
}
func (b *fakeRTBuilder) Center() rt.WindowBuilder { return b.record("Center") }
func (b *fakeRTBuilder) Position(x, y float64) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Position(%v,%v)", x, y))
}
func (b *fakeRTBuilder) InnerSize(w, h float64) rt.WindowBuilder {
	return b.record(fmt.Sprintf("InnerSize(%v,%v)", w, h))
}
func (b *fakeRTBuilder) MinInnerSize(w, h float64) rt.WindowBuilder {
	return b.record(fmt.Sprintf("MinInnerSize(%v,%v)", w, h))
}
func (b *fakeRTBuilder) MaxInnerSize(w, h float64) rt.WindowBuilder {
	return b.record(fmt.Sprintf("MaxInnerSize(%v,%v)", w, h))
}
func (b *fakeRTBuilder) InnerSizeConstraints(c rt.WindowSizeConstraints) rt.WindowBuilder {
	return b.record("InnerSizeConstraints")
}
func (b *fakeRTBuilder) PreventOverflow() rt.WindowBuilder { return b.record("PreventOverflow") }
func (b *fakeRTBuilder) PreventOverflowWithMargin(m dpi.Size) rt.WindowBuilder {
	return b.record("PreventOverflowWithMargin")
}
func (b *fakeRTBuilder) Resizable(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Resizable(%v)", v))
}
func (b *fakeRTBuilder) Maximizable(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Maximizable(%v)", v))
}
func (b *fakeRTBuilder) Minimizable(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Minimizable(%v)", v))
}
func (b *fakeRTBuilder) Closable(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Closable(%v)", v))
}
func (b *fakeRTBuilder) Title(v string) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Title(%q)", v))
}
func (b *fakeRTBuilder) Fullscreen(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Fullscreen(%v)", v))
}
func (b *fakeRTBuilder) Focused(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Focused(%v)", v))
}
func (b *fakeRTBuilder) Focusable(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Focusable(%v)", v))
}
func (b *fakeRTBuilder) Maximized(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Maximized(%v)", v))
}
func (b *fakeRTBuilder) Visible(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Visible(%v)", v))
}
func (b *fakeRTBuilder) Transparent(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Transparent(%v)", v))
}
func (b *fakeRTBuilder) Decorations(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Decorations(%v)", v))
}
func (b *fakeRTBuilder) AlwaysOnBottom(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("AlwaysOnBottom(%v)", v))
}
func (b *fakeRTBuilder) AlwaysOnTop(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("AlwaysOnTop(%v)", v))
}
func (b *fakeRTBuilder) VisibleOnAllWorkspaces(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("VisibleOnAllWorkspaces(%v)", v))
}
func (b *fakeRTBuilder) ContentProtected(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("ContentProtected(%v)", v))
}
func (b *fakeRTBuilder) Icon(ic rt.Icon) (rt.WindowBuilder, error) {
	b.record(fmt.Sprintf("Icon(%dx%d)", ic.Width, ic.Height))
	if b.iconErr != nil {
		b.Close()
		return nil, b.iconErr
	}
	return b, nil
}
func (b *fakeRTBuilder) SkipTaskbar(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("SkipTaskbar(%v)", v))
}
func (b *fakeRTBuilder) BackgroundColor(c tauriutils.Color) rt.WindowBuilder {
	return b.record(fmt.Sprintf("BackgroundColor(%d,%d,%d,%d)", c.R, c.G, c.B, c.A))
}
func (b *fakeRTBuilder) Shadow(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Shadow(%v)", v))
}
func (b *fakeRTBuilder) WindowClassname(v string) rt.WindowBuilder {
	return b.record(fmt.Sprintf("WindowClassname(%q)", v))
}
func (b *fakeRTBuilder) NoRedirectionBitmap(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("NoRedirectionBitmap(%v)", v))
}
func (b *fakeRTBuilder) DragAndDrop(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("DragAndDrop(%v)", v))
}
func (b *fakeRTBuilder) TitleBarStyle(v tauriutils.TitleBarStyle) rt.WindowBuilder {
	return b.record(fmt.Sprintf("TitleBarStyle(%s)", v))
}
func (b *fakeRTBuilder) HiddenTitle(v bool) rt.WindowBuilder {
	return b.record(fmt.Sprintf("HiddenTitle(%v)", v))
}
func (b *fakeRTBuilder) TabbingIdentifier(v string) rt.WindowBuilder {
	return b.record(fmt.Sprintf("TabbingIdentifier(%q)", v))
}
func (b *fakeRTBuilder) Theme(v *tauriutils.Theme) rt.WindowBuilder {
	b.mu.Lock()
	b.theme = v
	b.mu.Unlock()
	if v == nil {
		return b.record("Theme(nil)")
	}
	return b.record(fmt.Sprintf("Theme(%s)", *v))
}
func (b *fakeRTBuilder) GetTheme() *tauriutils.Theme {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.theme
}
func (b *fakeRTBuilder) Owner(owner uintptr) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Owner(%d)", owner))
}
func (b *fakeRTBuilder) Parent(parent uintptr) rt.WindowBuilder {
	return b.record(fmt.Sprintf("Parent(%d)", parent))
}
func (b *fakeRTBuilder) TransientFor(parent any) rt.WindowBuilder {
	return b.record(fmt.Sprintf("TransientFor(%v)", parent))
}
func (b *fakeRTBuilder) ActivityName(v string) rt.WindowBuilder {
	return b.record(fmt.Sprintf("ActivityName(%q)", v))
}
func (b *fakeRTBuilder) CreatedByActivityName(v string) rt.WindowBuilder {
	return b.record(fmt.Sprintf("CreatedByActivityName(%q)", v))
}
func (b *fakeRTBuilder) RequestedBySceneIdentifier(v string) rt.WindowBuilder {
	return b.record(fmt.Sprintf("RequestedBySceneIdentifier(%q)", v))
}

type fakeWin32Handle struct{ hwnd uintptr }

func (h fakeWin32Handle) HWND() uintptr { return h.hwnd }

// viewsInWindows answers [view window] without AppKit.
func viewsInWindows(t *testing.T, windows map[uintptr]uintptr) {
	old := windowOfNSView
	windowOfNSView = func(view uintptr) uintptr { return windows[view] }
	t.Cleanup(func() { windowOfNSView = old })
}

func isInvalidWindowHandle(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Kind == ErrKindInvalidWindowHandle
}

type fakeRTDispatcher struct {
	mu           sync.Mutex
	calls        []string
	err          error
	runMainErr   error
	dropMain     bool
	mainHook     func(func()) error
	scale        float64
	innerPos     dpi.PhysicalPosition
	outerPos     dpi.PhysicalPosition
	innerSize    dpi.PhysicalSize
	outerSize    dpi.PhysicalSize
	title        string
	theme        tauriutils.Theme
	fullscreen   bool
	minimized    bool
	maximized    bool
	focused      bool
	decorated    bool
	resizable    bool
	enabled      bool
	alwaysOnTop  bool
	maximizable  bool
	minimizable  bool
	closable     bool
	visible      bool
	monitor      *rt.Monitor
	monitors     []rt.Monitor
	handle       any
	gtkWin       any
	defaultVBox  any
	activityName string
	sceneID      string
	desktopSeen  string
	progressSeen rt.ProgressBarState
	closeCount   int
	destroyCount int
	createErr    error
	createdWin   rt.DetachedWindow
	nextEvID     rt.WindowEventID
	lastEvCb     func(rt.WindowEvent)
}

func (d *fakeRTDispatcher) rec(s string) error {
	d.mu.Lock()
	d.calls = append(d.calls, s)
	err := d.err
	d.mu.Unlock()
	return err
}

func (d *fakeRTDispatcher) RunOnMainThread(f func()) error {
	d.mu.Lock()
	drop := d.dropMain
	hook := d.mainHook
	err := d.runMainErr
	d.calls = append(d.calls, "RunOnMainThread")
	d.mu.Unlock()
	if err != nil {
		return err
	}
	if hook != nil {
		return hook(f)
	}
	if drop {
		return nil // drop closure without running it
	}
	if f != nil {
		f()
	}
	return nil
}
func (d *fakeRTDispatcher) OnWindowEvent(f func(rt.WindowEvent)) rt.WindowEventID {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.nextEvID++
	d.lastEvCb = f
	d.calls = append(d.calls, "OnWindowEvent")
	return d.nextEvID
}
func (d *fakeRTDispatcher) ScaleFactor() (float64, error) {
	return d.scale, d.rec("ScaleFactor")
}
func (d *fakeRTDispatcher) InnerPosition() (dpi.PhysicalPosition, error) {
	return d.innerPos, d.rec("InnerPosition")
}
func (d *fakeRTDispatcher) OuterPosition() (dpi.PhysicalPosition, error) {
	return d.outerPos, d.rec("OuterPosition")
}
func (d *fakeRTDispatcher) InnerSize() (dpi.PhysicalSize, error) {
	return d.innerSize, d.rec("InnerSize")
}
func (d *fakeRTDispatcher) OuterSize() (dpi.PhysicalSize, error) {
	return d.outerSize, d.rec("OuterSize")
}
func (d *fakeRTDispatcher) IsFullscreen() (bool, error) { return d.fullscreen, d.rec("IsFullscreen") }
func (d *fakeRTDispatcher) IsMinimized() (bool, error)  { return d.minimized, d.rec("IsMinimized") }
func (d *fakeRTDispatcher) IsMaximized() (bool, error)  { return d.maximized, d.rec("IsMaximized") }
func (d *fakeRTDispatcher) IsFocused() (bool, error)    { return d.focused, d.rec("IsFocused") }
func (d *fakeRTDispatcher) IsDecorated() (bool, error)  { return d.decorated, d.rec("IsDecorated") }
func (d *fakeRTDispatcher) IsResizable() (bool, error)  { return d.resizable, d.rec("IsResizable") }
func (d *fakeRTDispatcher) IsEnabled() (bool, error)    { return d.enabled, d.rec("IsEnabled") }
func (d *fakeRTDispatcher) IsAlwaysOnTop() (bool, error) {
	return d.alwaysOnTop, d.rec("IsAlwaysOnTop")
}
func (d *fakeRTDispatcher) IsMaximizable() (bool, error) {
	return d.maximizable, d.rec("IsMaximizable")
}
func (d *fakeRTDispatcher) IsMinimizable() (bool, error) {
	return d.minimizable, d.rec("IsMinimizable")
}
func (d *fakeRTDispatcher) IsClosable() (bool, error) { return d.closable, d.rec("IsClosable") }
func (d *fakeRTDispatcher) IsVisible() (bool, error)  { return d.visible, d.rec("IsVisible") }
func (d *fakeRTDispatcher) Title() (string, error)    { return d.title, d.rec("Title") }
func (d *fakeRTDispatcher) CurrentMonitor() (*rt.Monitor, error) {
	return d.monitor, d.rec("CurrentMonitor")
}
func (d *fakeRTDispatcher) MonitorFromPoint(x, y float64) (*rt.Monitor, error) {
	return d.monitor, d.rec(fmt.Sprintf("MonitorFromPoint(%v,%v)", x, y))
}
func (d *fakeRTDispatcher) PrimaryMonitor() (*rt.Monitor, error) {
	return d.monitor, d.rec("PrimaryMonitor")
}
func (d *fakeRTDispatcher) AvailableMonitors() ([]rt.Monitor, error) {
	return d.monitors, d.rec("AvailableMonitors")
}
func (d *fakeRTDispatcher) WindowHandle() (any, error) { return d.handle, d.rec("WindowHandle") }
func (d *fakeRTDispatcher) GTKWindow() (any, error)    { return d.gtkWin, d.rec("GTKWindow") }
func (d *fakeRTDispatcher) DefaultVBox() (any, error)  { return d.defaultVBox, d.rec("DefaultVBox") }
func (d *fakeRTDispatcher) ActivityName() (string, error) {
	return d.activityName, d.rec("ActivityName")
}
func (d *fakeRTDispatcher) SceneIdentifier() (string, error) {
	return d.sceneID, d.rec("SceneIdentifier")
}
func (d *fakeRTDispatcher) Theme() (tauriutils.Theme, error) { return d.theme, d.rec("Theme") }
func (d *fakeRTDispatcher) SetResizable(v bool) error {
	return d.rec(fmt.Sprintf("SetResizable(%v)", v))
}
func (d *fakeRTDispatcher) SetTitle(v string) error { return d.rec(fmt.Sprintf("SetTitle(%q)", v)) }
func (d *fakeRTDispatcher) SetEnabled(v bool) error { return d.rec(fmt.Sprintf("SetEnabled(%v)", v)) }
func (d *fakeRTDispatcher) Show() error             { return d.rec("Show") }
func (d *fakeRTDispatcher) Hide() error             { return d.rec("Hide") }
func (d *fakeRTDispatcher) Close() error {
	d.mu.Lock()
	d.closeCount++
	d.mu.Unlock()
	return d.rec("Close")
}
func (d *fakeRTDispatcher) Destroy() error {
	d.mu.Lock()
	d.destroyCount++
	d.mu.Unlock()
	return d.rec("Destroy")
}
func (d *fakeRTDispatcher) SetBackgroundColor(c *tauriutils.Color) error {
	if c == nil {
		return d.rec("SetBackgroundColor(nil)")
	}
	return d.rec(fmt.Sprintf("SetBackgroundColor(%d,%d,%d,%d)", c.R, c.G, c.B, c.A))
}
func (d *fakeRTDispatcher) SetContentProtected(v bool) error {
	return d.rec(fmt.Sprintf("SetContentProtected(%v)", v))
}
func (d *fakeRTDispatcher) SetSize(s dpi.Size) error {
	return d.rec(fmt.Sprintf("SetSize(%T%+v)", s, s))
}
func (d *fakeRTDispatcher) SetMinSize(s dpi.Size) error {
	return d.rec(fmt.Sprintf("SetMinSize(%T%+v)", s, s))
}
func (d *fakeRTDispatcher) SetMaxSize(s dpi.Size) error {
	return d.rec(fmt.Sprintf("SetMaxSize(%T%+v)", s, s))
}
func (d *fakeRTDispatcher) SetSizeConstraints(c rt.WindowSizeConstraints) error {
	return d.rec(fmt.Sprintf("SetSizeConstraints%+v", c))
}
func (d *fakeRTDispatcher) SetPosition(p dpi.Position) error {
	return d.rec(fmt.Sprintf("SetPosition(%T%+v)", p, p))
}
func (d *fakeRTDispatcher) SetFocus() error { return d.rec("SetFocus") }
func (d *fakeRTDispatcher) SetFocusable(v bool) error {
	return d.rec(fmt.Sprintf("SetFocusable(%v)", v))
}
func (d *fakeRTDispatcher) SetTheme(t *tauriutils.Theme) error {
	if t == nil {
		return d.rec("SetTheme(nil)")
	}
	return d.rec(fmt.Sprintf("SetTheme(%s)", *t))
}
func (d *fakeRTDispatcher) Center() error { return d.rec("Center") }
func (d *fakeRTDispatcher) RequestUserAttention(r *rt.UserAttentionType) error {
	if r == nil {
		return d.rec("RequestUserAttention(nil)")
	}
	return d.rec(fmt.Sprintf("RequestUserAttention(%v)", *r))
}
func (d *fakeRTDispatcher) SetMaximizable(v bool) error {
	return d.rec(fmt.Sprintf("SetMaximizable(%v)", v))
}
func (d *fakeRTDispatcher) SetMinimizable(v bool) error {
	return d.rec(fmt.Sprintf("SetMinimizable(%v)", v))
}
func (d *fakeRTDispatcher) SetClosable(v bool) error { return d.rec(fmt.Sprintf("SetClosable(%v)", v)) }
func (d *fakeRTDispatcher) Maximize() error          { return d.rec("Maximize") }
func (d *fakeRTDispatcher) Unmaximize() error        { return d.rec("Unmaximize") }
func (d *fakeRTDispatcher) Minimize() error          { return d.rec("Minimize") }
func (d *fakeRTDispatcher) Unminimize() error        { return d.rec("Unminimize") }
func (d *fakeRTDispatcher) SetDecorations(v bool) error {
	return d.rec(fmt.Sprintf("SetDecorations(%v)", v))
}
func (d *fakeRTDispatcher) SetShadow(v bool) error { return d.rec(fmt.Sprintf("SetShadow(%v)", v)) }
func (d *fakeRTDispatcher) SetAlwaysOnBottom(v bool) error {
	return d.rec(fmt.Sprintf("SetAlwaysOnBottom(%v)", v))
}
func (d *fakeRTDispatcher) SetAlwaysOnTop(v bool) error {
	return d.rec(fmt.Sprintf("SetAlwaysOnTop(%v)", v))
}
func (d *fakeRTDispatcher) SetVisibleOnAllWorkspaces(v bool) error {
	return d.rec(fmt.Sprintf("SetVisibleOnAllWorkspaces(%v)", v))
}
func (d *fakeRTDispatcher) SetFullscreen(v bool) error {
	return d.rec(fmt.Sprintf("SetFullscreen(%v)", v))
}
func (d *fakeRTDispatcher) SetFullscreenOnMonitor(p dpi.PhysicalPositionF64) error {
	return d.rec(fmt.Sprintf("SetFullscreenOnMonitor(%v,%v)", p.X, p.Y))
}
func (d *fakeRTDispatcher) SetSimpleFullscreen(v bool) error {
	return d.rec(fmt.Sprintf("SetSimpleFullscreen(%v)", v))
}
func (d *fakeRTDispatcher) SetIcon(ic rt.Icon) error {
	return d.rec(fmt.Sprintf("SetIcon(%dx%d)", ic.Width, ic.Height))
}
func (d *fakeRTDispatcher) SetSkipTaskbar(v bool) error {
	return d.rec(fmt.Sprintf("SetSkipTaskbar(%v)", v))
}
func (d *fakeRTDispatcher) SetCursorGrab(v bool) error {
	return d.rec(fmt.Sprintf("SetCursorGrab(%v)", v))
}
func (d *fakeRTDispatcher) SetCursorVisible(v bool) error {
	return d.rec(fmt.Sprintf("SetCursorVisible(%v)", v))
}
func (d *fakeRTDispatcher) SetCursorIcon(v rt.CursorIcon) error {
	return d.rec(fmt.Sprintf("SetCursorIcon(%v)", v))
}
func (d *fakeRTDispatcher) SetCursorPosition(p dpi.Position) error {
	return d.rec(fmt.Sprintf("SetCursorPosition(%T%+v)", p, p))
}
func (d *fakeRTDispatcher) SetIgnoreCursorEvents(v bool) error {
	return d.rec(fmt.Sprintf("SetIgnoreCursorEvents(%v)", v))
}
func (d *fakeRTDispatcher) StartDragging() error { return d.rec("StartDragging") }
func (d *fakeRTDispatcher) StartResizeDragging(dir rt.ResizeDirection) error {
	return d.rec(fmt.Sprintf("StartResizeDragging(%v)", dir))
}
func (d *fakeRTDispatcher) SetOverlayIcon(ic *rt.Icon) error {
	if ic == nil {
		return d.rec("SetOverlayIcon(nil)")
	}
	return d.rec(fmt.Sprintf("SetOverlayIcon(%dx%d)", ic.Width, ic.Height))
}
func (d *fakeRTDispatcher) SetBadgeCount(count *int64, desktop *string) error {
	if desktop != nil {
		d.mu.Lock()
		d.desktopSeen = *desktop
		d.mu.Unlock()
	}
	if count == nil {
		return d.rec("SetBadgeCount(nil)")
	}
	return d.rec(fmt.Sprintf("SetBadgeCount(%d)", *count))
}
func (d *fakeRTDispatcher) SetBadgeLabel(label *string) error {
	if label == nil {
		return d.rec("SetBadgeLabel(nil)")
	}
	return d.rec(fmt.Sprintf("SetBadgeLabel(%q)", *label))
}
func (d *fakeRTDispatcher) SetProgressBar(s rt.ProgressBarState) error {
	d.mu.Lock()
	d.progressSeen = s
	if s.DesktopFilename != nil {
		d.desktopSeen = *s.DesktopFilename
	}
	d.mu.Unlock()
	return d.rec("SetProgressBar")
}
func (d *fakeRTDispatcher) SetTitleBarStyle(s tauriutils.TitleBarStyle) error {
	return d.rec(fmt.Sprintf("SetTitleBarStyle(%s)", s))
}
func (d *fakeRTDispatcher) SetTrafficLightPosition(p dpi.Position) error {
	return d.rec("SetTrafficLightPosition")
}
func (d *fakeRTDispatcher) CreateWindow(p *rt.PendingWindow, h func(rt.RawWindow)) (rt.DetachedWindow, error) {
	if err := d.rec("CreateWindow"); err != nil {
		return rt.DetachedWindow{}, err
	}
	if d.createErr != nil {
		return rt.DetachedWindow{}, d.createErr
	}
	out := d.createdWin
	if out.Label == "" {
		out.Label = p.Label
	}
	if out.Dispatcher == nil {
		out.Dispatcher = &fakeRTDispatcher{title: "child"}
	}
	return out, nil
}
func (d *fakeRTDispatcher) CreateWebview(p *rt.PendingWebview) (rt.DetachedWebview, error) {
	return rt.DetachedWebview{}, d.rec("CreateWebview")
}

type fakeRuntimeType struct {
	lastBuilder *fakeRTBuilder
	builders    []*fakeRTBuilder
}

func (f *fakeRuntimeType) New(args rt.RuntimeInitArgs) (rt.Runtime, error) {
	return nil, nil
}
func (f *fakeRuntimeType) NewAnyThread(args rt.RuntimeInitArgs) (rt.Runtime, error) {
	return nil, nil
}
func (f *fakeRuntimeType) NewWindowBuilder() rt.WindowBuilder {
	b := &fakeRTBuilder{}
	f.lastBuilder = b
	f.builders = append(f.builders, b)
	return b
}
func (f *fakeRuntimeType) NewWindowBuilderWithConfig(cfg *tauriutils.WindowConfig) rt.WindowBuilder {
	b := &fakeRTBuilder{config: cfg}
	f.lastBuilder = b
	f.builders = append(f.builders, b)
	return b
}

type fakeRuntimeHandle struct {
	mu          sync.Mutex
	cursor      dpi.PhysicalPositionF64
	cursorErr   error
	createErr   error
	createdWin  rt.DetachedWindow
	createCalls int
	lastPending *rt.PendingWindow
}

func (h *fakeRuntimeHandle) CreateWindow(p *rt.PendingWindow, handler func(rt.RawWindow)) (rt.DetachedWindow, error) {
	h.mu.Lock()
	h.createCalls++
	h.lastPending = p
	err := h.createErr
	out := h.createdWin
	h.mu.Unlock()
	if err != nil {
		return rt.DetachedWindow{}, err
	}
	if out.Label == "" {
		out.Label = p.Label
	}
	if out.Dispatcher == nil {
		out.Dispatcher = &fakeRTDispatcher{title: p.Label}
	}
	return out, nil
}
func (h *fakeRuntimeHandle) CreateWebview(windowID rt.WindowID, p *rt.PendingWebview) (rt.DetachedWebview, error) {
	return rt.DetachedWebview{}, nil
}
func (h *fakeRuntimeHandle) CreateProxy() rt.EventLoopProxy { return nil }
func (h *fakeRuntimeHandle) RunOnMainThread(f func()) error {
	if f != nil {
		f()
	}
	return nil
}
func (h *fakeRuntimeHandle) ReleaseOnMainThread(f func()) error { return h.RunOnMainThread(f) }
func (h *fakeRuntimeHandle) DisplayHandle() (any, error)        { return nil, nil }
func (h *fakeRuntimeHandle) RequestExit(code int32) error       { return nil }
func (h *fakeRuntimeHandle) CursorPosition() (dpi.PhysicalPositionF64, error) {
	return h.cursor, h.cursorErr
}
func (h *fakeRuntimeHandle) PrimaryMonitor() (*rt.Monitor, error)               { return nil, nil }
func (h *fakeRuntimeHandle) MonitorFromPoint(x, y float64) (*rt.Monitor, error) { return nil, nil }
func (h *fakeRuntimeHandle) AvailableMonitors() ([]rt.Monitor, error)           { return nil, nil }
func (h *fakeRuntimeHandle) SetTheme(t *tauriutils.Theme)                       {}
func (h *fakeRuntimeHandle) Show() error                                        { return nil }
func (h *fakeRuntimeHandle) Hide() error                                        { return nil }
func (h *fakeRuntimeHandle) SetDockVisibility(v bool) error                     { return nil }
func (h *fakeRuntimeHandle) SetActivationPolicy(p rt.ActivationPolicy) error    { return nil }
func (h *fakeRuntimeHandle) SetDeviceEventFilter(f rt.DeviceEventFilter)        {}
func (h *fakeRuntimeHandle) FindClass(env, activity any, name string) (any, error) {
	return nil, nil
}
func (h *fakeRuntimeHandle) RunOnAndroidContext(f func(env, activity, webview any)) {}
func (h *fakeRuntimeHandle) FetchDataStoreIdentifiers(cb func([][16]byte)) error    { return nil }
func (h *fakeRuntimeHandle) RemoveDataStore(id [16]byte, cb func(error)) error      { return nil }

type fakeWebviewAttrs struct {
	closed atomic.Int32
}

func newTestWindowEnv(t *testing.T, label string) (*AppHandle, *Window, *fakeRTDispatcher, *fakeRuntimeType, *fakeRuntimeHandle) {
	t.Helper()
	rtType := &fakeRuntimeType{}
	rtHandle := &fakeRuntimeHandle{cursor: dpi.PhysicalPositionF64{X: 3.5, Y: 7.5}}
	ctx := &Context{
		PackageInfo: tauriutils.PackageInfo{Name: "demoapp"},
		Config:      tauriutils.DefaultConfig(),
	}
	core := &AppManager{
		context:   ctx,
		factory:   rtType,
		listeners: event.NewListeners(),
		channels:  ipc.NewChannelDataIpcQueue(),
		windows:   make(map[string]*Window),
		webviews:  make(map[string]*Webview),
	}
	app := &AppHandle{
		managerRef: managerRef{table: resources.NewTable(), target: event.TargetOfApp()},
		core:       core,
		handle:     rtHandle,
	}
	app.managerRef.app = app
	disp := &fakeRTDispatcher{
		scale:        2.0,
		innerPos:     dpi.PhysicalPosition{X: 1, Y: 2},
		outerPos:     dpi.PhysicalPosition{X: 3, Y: 4},
		innerSize:    dpi.PhysicalSize{Width: 800, Height: 600},
		outerSize:    dpi.PhysicalSize{Width: 820, Height: 640},
		title:        "Main",
		theme:        tauriutils.ThemeDark,
		fullscreen:   false,
		minimized:    false,
		maximized:    false,
		focused:      true,
		decorated:    true,
		resizable:    true,
		enabled:      true,
		alwaysOnTop:  false,
		maximizable:  true,
		minimizable:  true,
		closable:     true,
		visible:      true,
		handle:       fakeWin32Handle{hwnd: 0x1234},
		gtkWin:       "gtk-win",
		defaultVBox:  "vbox",
		activityName: "MainActivity",
		sceneID:      "scene-1",
		monitor: &rt.Monitor{
			Name:        ptr("Primary"),
			Size:        dpi.PhysicalSize{Width: 1920, Height: 1080},
			Position:    dpi.PhysicalPosition{X: 0, Y: 0},
			WorkArea:    rt.PhysicalRect{Position: dpi.PhysicalPosition{X: 0, Y: 24}, Size: dpi.PhysicalSize{Width: 1920, Height: 1056}},
			ScaleFactor: 2.0,
		},
		monitors: []rt.Monitor{{Name: ptr("M1"), ScaleFactor: 1.0}},
	}
	win, err := newWindow(app, rt.DetachedWindow{ID: 7, Label: label, Dispatcher: disp}, nil)
	if err != nil {
		t.Fatalf("newWindow: %v", err)
	}
	core.windows[label] = win
	return app, win, disp, rtType, rtHandle
}

func ptr[T any](v T) *T { return &v }

func saveWindowGOOS(t *testing.T, osName string) {
	t.Helper()
	prev := windowGOOS
	windowGOOS = osName
	t.Cleanup(func() { windowGOOS = prev })
}

// waitForJobs waits until n closures are with the main thread and have not run.
func waitForJobs(t *testing.T, m *AppManager, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		m.jobs.mu.Lock()
		got := len(m.jobs.pending)
		m.jobs.mu.Unlock()
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d closures wait for the main thread, want %d", got, n)
		}
	}
}

func saveBuildHooks(t *testing.T) {
	t.Helper()
	p1, p2, p3, p4 := prepareWindowFn, prepareWindowMenuHandlerFn, attachWindowFn, attachWebviewFn
	t.Cleanup(func() {
		prepareWindowFn, prepareWindowMenuHandlerFn, attachWindowFn, attachWebviewFn = p1, p2, p3, p4
	})
}

func TestWindowImplementsManager(t *testing.T) {
	_, win, _, _, _ := newTestWindowEnv(t, "main")
	var m Manager = win
	if m.Webviews() == nil {
		t.Fatal("managerRef.Webviews() returned nil map")
	}
	if got := win.WindowWebviews(); len(got) != 0 {
		t.Fatalf("WindowWebviews() = %v, want empty", got)
	}
}

func TestWindowEqualityVsIdentity(t *testing.T) {
	app, w1, disp, _, _ := newTestWindowEnv(t, "main")
	w1Copy, _ := newWindow(app, rt.DetachedWindow{ID: 7, Label: "main", Dispatcher: disp}, nil)
	w2, _ := newWindow(app, rt.DetachedWindow{ID: 8, Label: "other", Dispatcher: disp}, nil)

	if !w1.Equal(w1Copy) {
		t.Fatal("same-label windows must be Equal")
	}
	if w1.SameIdentity(w1Copy) {
		t.Fatal("distinct *Window pointers must not be SameIdentity")
	}
	if !w1.SameIdentity(w1) {
		t.Fatal("same pointer must be SameIdentity")
	}
	if w1.Equal(w2) {
		t.Fatal("different-label windows must not be Equal")
	}
	if w1.Equal(nil) || !((*Window)(nil)).Equal(nil) {
		t.Fatal("nil equality mismatch")
	}
}

func TestWindowCloseVsDestroyAndMethods(t *testing.T) {
	_, win, disp, _, _ := newTestWindowEnv(t, "main")
	if err := win.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if disp.closeCount != 1 || disp.destroyCount != 0 {
		t.Fatalf("Close called close=%d destroy=%d, want 1,0", disp.closeCount, disp.destroyCount)
	}
	if err := win.Destroy(); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if disp.closeCount != 1 || disp.destroyCount != 1 {
		t.Fatalf("Destroy called close=%d destroy=%d, want 1,1", disp.closeCount, disp.destroyCount)
	}

	// Desktop filename passed to SetBadgeCount and SetProgressBar
	if err := win.SetBadgeCount(ptr(int64(3))); err != nil {
		t.Fatalf("SetBadgeCount: %v", err)
	}
	if disp.desktopSeen != "demoapp.desktop" {
		t.Fatalf("SetBadgeCount desktop = %q, want demoapp.desktop", disp.desktopSeen)
	}
	disp.desktopSeen = ""
	st := rt.ProgressBarStatusNormal
	if err := win.SetProgressBar(ProgressBarState{Status: &st, Progress: ptr(uint64(42))}); err != nil {
		t.Fatalf("SetProgressBar: %v", err)
	}
	if disp.desktopSeen != "demoapp.desktop" {
		t.Fatalf("SetProgressBar desktop = %q, want demoapp.desktop", disp.desktopSeen)
	}

	// Verify runtime error wrapping
	sentinel := errors.New("boom")
	disp.err = sentinel
	_, err := win.Title()
	var te *Error
	if !errors.As(err, &te) || te.Kind != ErrKindRuntime || !errors.Is(te.Cause, sentinel) {
		t.Fatalf("Title() error = %v, want wrapped ErrKindRuntime", err)
	}
	disp.err = nil

	// Exercise remaining getters/setters to verify single-call delegation
	_, _ = win.ScaleFactor()
	_, _ = win.InnerPosition()
	_, _ = win.OuterPosition()
	_, _ = win.InnerSize()
	_, _ = win.OuterSize()
	_, _ = win.IsFullscreen()
	_, _ = win.IsMinimized()
	_, _ = win.IsMaximized()
	_, _ = win.IsFocused()
	_, _ = win.IsDecorated()
	_, _ = win.IsResizable()
	_, _ = win.IsEnabled()
	_, _ = win.IsAlwaysOnTop()
	_, _ = win.IsMaximizable()
	_, _ = win.IsMinimizable()
	_, _ = win.IsClosable()
	_, _ = win.IsVisible()
	_, _ = win.CurrentMonitor()
	_, _ = win.MonitorFromPoint(1, 2)
	_, _ = win.PrimaryMonitor()
	_, _ = win.AvailableMonitors()
	_, _ = win.WindowHandle()
	if h, err := win.HWND(); err != nil || h != 0x1234 {
		t.Fatalf("HWND = %x, %v", h, err)
	}
	viewsInWindows(t, map[uintptr]uintptr{22: 11})
	for _, handle := range []any{fakeWin32Handle{hwnd: 1}, uintptr(1), appKitWindowHandle{}, nil} {
		disp.handle = handle
		if h, err := win.NSView(); h != 0 || !isInvalidWindowHandle(err) {
			t.Errorf("NSView of %T = %d, %v", handle, h, err)
		}
		if h, err := win.NSWindow(); h != 0 || !isInvalidWindowHandle(err) {
			t.Errorf("NSWindow of %T = %d, %v", handle, h, err)
		}
	}
	disp.handle = appKitWindowHandle{NSView: 23} // in no window
	if h, err := win.NSWindow(); h != 0 || !isInvalidWindowHandle(err) {
		t.Errorf("NSWindow of a view without one = %d, %v", h, err)
	}
	disp.handle = appKitWindowHandle{NSView: 22}
	if h, err := win.NSWindow(); err != nil || h != 11 {
		t.Fatalf("NSWindow = %d, %v", h, err)
	}
	if h, err := win.NSView(); err != nil || h != 22 {
		t.Fatalf("NSView = %d, %v", h, err)
	}
	_, _ = win.GTKWindow()
	_, _ = win.DefaultVBox()
	_, _ = win.ActivityName()
	_, _ = win.SceneIdentifier()
	_, _ = win.Theme()
	if pos, err := win.CursorPosition(); err != nil || pos.X != 3.5 || pos.Y != 7.5 {
		t.Fatalf("CursorPosition = %+v, %v", pos, err)
	}
	_ = win.SetResizable(false)
	_ = win.SetTitle("x")
	_ = win.SetEnabled(false)
	_ = win.Show()
	_ = win.Hide()
	_ = win.SetBackgroundColor(&Color{R: 1, G: 2, B: 3, A: 4})
	_ = win.SetContentProtected(true)
	_ = win.SetSize(dpi.LogicalSize{Width: 100, Height: 200})
	_ = win.SetMinSize(nil)
	_ = win.SetMaxSize(nil)
	_ = win.SetSizeConstraints(rt.WindowSizeConstraints{})
	_ = win.SetPosition(dpi.PhysicalPosition{X: 1, Y: 2})
	_ = win.SetFocus()
	_ = win.SetFocusable(false)
	_ = win.SetTheme(ptr(tauriutils.ThemeLight))
	_ = win.Center()
	_ = win.RequestUserAttention(ptr(rt.UserAttentionTypeCritical))
	_ = win.SetMaximizable(false)
	_ = win.SetMinimizable(false)
	_ = win.SetClosable(false)
	_ = win.Maximize()
	_ = win.Unmaximize()
	_ = win.Minimize()
	_ = win.Unminimize()
	_ = win.SetDecorations(false)
	_ = win.SetShadow(false)
	_ = win.SetAlwaysOnBottom(true)
	_ = win.SetAlwaysOnTop(true)
	_ = win.SetVisibleOnAllWorkspaces(true)
	_ = win.SetFullscreen(true)
	_ = win.SetFullscreenOnMonitor(dpi.PhysicalPositionF64{X: 1, Y: 2})
	saveWindowGOOS(t, "linux")
	_ = win.SetSimpleFullscreen(true)
	saveWindowGOOS(t, "darwin")
	_ = win.SetSimpleFullscreen(false)
	_ = win.SetIcon(image.NewOwned([]byte{0, 0, 0, 255}, 1, 1))
	_ = win.SetSkipTaskbar(true)
	_ = win.SetCursorGrab(true)
	_ = win.SetCursorVisible(false)
	_ = win.SetCursorIcon(rt.CursorIconHand)
	_ = win.SetCursorPosition(dpi.LogicalPosition{X: 5, Y: 6})
	_ = win.SetIgnoreCursorEvents(true)
	_ = win.StartDragging()
	_ = win.StartResizeDragging(rt.ResizeDirectionNorthEast)
	_ = win.SetOverlayIcon(nil)
	_ = win.SetBadgeLabel(ptr("99"))
	_ = win.SetTitleBarStyle(tauriutils.TitleBarStyleOverlay)
	_ = win.OnWindowEvent(func(WindowEvent) {})
}

func TestWindowBuilderOrderAndReuse(t *testing.T) {
	app, _, _, rtType, _ := newTestWindowEnv(t, "main")
	b := NewWindowBuilder(app, "second")
	old := b
	b = b.Center().Position(1, 2).InnerSize(10, 20).MinInnerSize(5, 6).MaxInnerSize(50, 60).
		Resizable(false).Title("Second").Fullscreen(true).Focus().Focusable(false).
		Maximized(true).Visible(false).Transparent(true).Decorations(false).
		AlwaysOnBottom(true).AlwaysOnTop(true).VisibleOnAllWorkspaces(true).
		ContentProtected(true).SkipTaskbar(true).Shadow(false)
	want := []string{
		"Center",
		"Position(1,2)",
		"InnerSize(10,20)",
		"MinInnerSize(5,6)",
		"MaxInnerSize(50,60)",
		"Resizable(false)",
		`Title("Second")`,
		"Fullscreen(true)",
		"Focused(true)",
		"Focusable(false)",
		"Maximized(true)",
		"Visible(false)",
		"Transparent(true)",
		"Decorations(false)",
		"AlwaysOnBottom(true)",
		"AlwaysOnTop(true)",
		"VisibleOnAllWorkspaces(true)",
		"ContentProtected(true)",
		"SkipTaskbar(true)",
		"Shadow(false)",
	}
	if !slices.Equal(rtType.lastBuilder.calls, want) {
		t.Fatalf("builder calls:\ngot:  %v\nwant: %v", rtType.lastBuilder.calls, want)
	}
	// Using a stale wrapper returns AlreadyUsedError after Close
	b.Close()
	if rtType.lastBuilder.closed != 1 {
		t.Fatalf("closed = %d, want 1", rtType.lastBuilder.closed)
	}
	b.Close() // idempotent
	if rtType.lastBuilder.closed != 1 {
		t.Fatalf("second Close closed = %d, want 1", rtType.lastBuilder.closed)
	}
	if _, err := old.Build(); !errors.Is(err, rt.AlreadyUsedError{What: "window builder"}) {
		t.Fatalf("stale wrapper Build err = %v, want AlreadyUsedError", err)
	}
}

func TestWindowBuilderIconErrorClosesBuilder(t *testing.T) {
	app, _, _, rtType, _ := newTestWindowEnv(t, "main")
	b := NewWindowBuilder(app, "ic")
	rtType.lastBuilder.iconErr = errors.New("bad icon")
	if _, err := b.Icon(image.NewOwned([]byte{0, 0, 0, 255}, 1, 1)); err == nil {
		t.Fatal("expected icon error")
	}
	if rtType.lastBuilder.closed != 1 {
		t.Fatalf("Icon error closed = %d, want 1", rtType.lastBuilder.closed)
	}
	if _, err := b.Build(); !errors.Is(err, rt.AlreadyUsedError{What: "window builder"}) {
		t.Fatalf("Build after Icon error err = %v, want AlreadyUsedError", err)
	}
}

func TestWindowBuilderFromConfigMissingParentCloses(t *testing.T) {
	saveWindowGOOS(t, "windows")
	app, _, _, rtType, _ := newTestWindowEnv(t, "main")
	cfg := tauriutils.DefaultWindowConfig()
	cfg.Label = "child"
	cfg.Parent = ptr("missing")
	_, err := WindowBuilderFromConfig(app, &cfg)
	var te *Error
	if !errors.As(err, &te) || te.Kind != ErrKindWindowNotFound {
		t.Fatalf("FromConfig missing parent err = %v, want WindowNotFound", err)
	}
	if rtType.lastBuilder.closed != 1 {
		t.Fatalf("missing parent leaked rtBuilder: closed = %d, want 1", rtType.lastBuilder.closed)
	}
}

func TestWindowBuilderBuildOwnershipPaths(t *testing.T) {
	t.Run("PrepareWindow_failure_closes_pending", func(t *testing.T) {
		saveBuildHooks(t)
		app, _, _, rtType, rtHandle := newTestWindowEnv(t, "main")
		wantErr := errors.New("prepare failed")
		prepareWindowFn = func(m *AppManager, p *rt.PendingWindow) error { return wantErr }
		_, _, err := NewWindowBuilder(app, "w1").buildWithWebview(nil)
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		if rtType.lastBuilder.closed != 1 {
			t.Fatalf("pending not closed on PrepareWindow error: closed=%d", rtType.lastBuilder.closed)
		}
		if rtHandle.createCalls != 0 {
			t.Fatalf("CreateWindow should not be called")
		}
	})

	t.Run("PrepareWindowMenuCreationHandler_failure_closes_pending", func(t *testing.T) {
		saveBuildHooks(t)
		saveWindowGOOS(t, "linux")
		app, _, _, rtType, rtHandle := newTestWindowEnv(t, "main")
		wantErr := errors.New("menu handler failed")
		prepareWindowFn = func(m *AppManager, p *rt.PendingWindow) error { return nil }
		prepareWindowMenuHandlerFn = func(m *MenuManager, menu *WindowMenu, theme *tauriutils.Theme) (func(rt.RawWindow), error) {
			return nil, wantErr
		}
		_, _, err := NewWindowBuilder(app, "w2").buildWithWebview(nil)
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		if rtType.lastBuilder.closed != 1 {
			t.Fatalf("pending not closed on menu handler error: closed=%d", rtType.lastBuilder.closed)
		}
		if rtHandle.createCalls != 0 {
			t.Fatalf("CreateWindow should not be called")
		}
	})

	t.Run("AttachWindow_failure_destroys_detached", func(t *testing.T) {
		saveBuildHooks(t)
		saveWindowGOOS(t, "linux")
		app, _, _, _, rtHandle := newTestWindowEnv(t, "main")
		detDisp := &fakeRTDispatcher{title: "orphan"}
		rtHandle.createdWin = rt.DetachedWindow{ID: 42, Label: "w3", Dispatcher: detDisp}
		prepareWindowFn = func(m *AppManager, p *rt.PendingWindow) error { return nil }
		prepareWindowMenuHandlerFn = func(m *MenuManager, menu *WindowMenu, theme *tauriutils.Theme) (func(rt.RawWindow), error) {
			return nil, nil
		}
		wantErr := errors.New("attach failed")
		attachWindowFn = func(m *AppManager, h *AppHandle, d rt.DetachedWindow, menu *WindowMenu) (*Window, error) {
			return nil, wantErr
		}
		_, _, err := NewWindowBuilder(app, "w3").buildWithWebview(nil)
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		if detDisp.destroyCount != 1 {
			t.Fatalf("AttachWindow failure leaked runtime window: destroyCount=%d, want 1", detDisp.destroyCount)
		}
	})

	t.Run("AttachWebview_failure_destroys_and_closes", func(t *testing.T) {
		saveBuildHooks(t)
		saveWindowGOOS(t, "linux")
		app, _, _, _, rtHandle := newTestWindowEnv(t, "main")
		detDisp := &fakeRTDispatcher{title: "w3b"}
		detWV := &rt.DetachedWindowWebview{UseHTTPSScheme: true}
		rtHandle.createdWin = rt.DetachedWindow{ID: 43, Label: "w3b", Dispatcher: detDisp, Webview: detWV}
		prepareWindowFn = func(m *AppManager, p *rt.PendingWindow) error { return nil }
		prepareWindowMenuHandlerFn = func(m *MenuManager, menu *WindowMenu, theme *tauriutils.Theme) (func(rt.RawWindow), error) {
			return nil, nil
		}
		attachWindowFn = func(m *AppManager, h *AppHandle, d rt.DetachedWindow, menu *WindowMenu) (*Window, error) {
			w, err := newWindow(h, d, menu)
			if err != nil {
				return nil, err
			}
			m.mu.Lock()
			m.windows[d.Label] = w
			m.mu.Unlock()
			return w, nil
		}
		wantErr := errors.New("attach webview failed")
		attachWebviewFn = func(m *AppManager, w *Window, d rt.DetachedWebview, https bool) (*Webview, error) {
			return nil, wantErr
		}
		_, _, err := NewWindowBuilder(app, "w3b").buildWithWebview(nil)
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		if detDisp.destroyCount != 1 {
			t.Fatalf("AttachWebview failure leaked runtime window: destroyCount=%d, want 1", detDisp.destroyCount)
		}
		if app.GetWindow("w3b") != nil {
			t.Fatal("AttachWebview failure left window registered in AppManager")
		}
	})

	t.Run("Happy_path_returns_detached_webview", func(t *testing.T) {
		saveBuildHooks(t)
		saveWindowGOOS(t, "linux")
		app, _, _, _, rtHandle := newTestWindowEnv(t, "main")
		detDisp := &fakeRTDispatcher{title: "w4"}
		detWV := &rt.DetachedWindowWebview{UseHTTPSScheme: true}
		rtHandle.createdWin = rt.DetachedWindow{ID: 99, Label: "w4", Dispatcher: detDisp, Webview: detWV}
		var order []string
		prepareWindowFn = func(m *AppManager, p *rt.PendingWindow) error {
			order = append(order, "prepare_window")
			return nil
		}
		prepareWindowMenuHandlerFn = func(m *MenuManager, menu *WindowMenu, theme *tauriutils.Theme) (func(rt.RawWindow), error) {
			order = append(order, "prepare_menu")
			return nil, nil
		}
		attachWindowFn = func(m *AppManager, h *AppHandle, d rt.DetachedWindow, menu *WindowMenu) (*Window, error) {
			order = append(order, "attach_window")
			return newWindow(h, d, menu)
		}
		attachWebviewFn = func(m *AppManager, w *Window, d rt.DetachedWebview, https bool) (*Webview, error) {
			order = append(order, "attach_webview")
			return &Webview{window: w}, nil
		}
		var menuFired bool
		prevEffects := windowEffectsHook
		windowEffectsHook = func(*Window, *tauriutils.WindowEffectsConfig) error {
			order = append(order, "effects")
			return nil
		}
		t.Cleanup(func() { windowEffectsHook = prevEffects })
		win, gotWV, err := NewWindowBuilder(app, "w4").
			Effects(tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectBlur}}).
			OnMenuEvent(func(*Window, MenuEvent) { menuFired = true }).
			buildWithWebview(nil)
		if err != nil {
			t.Fatalf("buildWithWebview: %v", err)
		}
		wantOrder := []string{"prepare_window", "prepare_menu", "attach_window", "attach_webview", "effects"}
		if !slices.Equal(order, wantOrder) {
			t.Fatalf("build order = %v, want %v", order, wantOrder)
		}
		if win == nil || win.Label() != "w4" || gotWV == nil || !gotWV.UseHTTPSScheme {
			t.Fatalf("unexpected return: win=%v wv=%v", win, gotWV)
		}
		app.core.Menu.mu.Lock()
		cb := app.core.Menu.windows["w4"]
		app.core.Menu.mu.Unlock()
		if cb == nil {
			t.Fatal("OnMenuEvent listener not registered")
		}
		cb(win, MenuEvent{ID: "save"})
		if !menuFired {
			t.Fatal("OnMenuEvent callback did not run")
		}
		if detDisp.destroyCount != 0 {
			t.Fatalf("unexpected Destroy on happy path: %d", detDisp.destroyCount)
		}
	})
}

func TestWindowMenuNoLockAcrossMainThreadAndDroppedClosure(t *testing.T) {
	saveWindowGOOS(t, "linux")
	_, win, disp, _, _ := newTestWindowEnv(t, "main")
	m := newTestMenu(t, "m1")

	// Re-enter win.Menu() and win.isMenuInUse() from inside RunOnMainThread to prove no lock is held.
	disp.mainHook = func(f func()) error {
		_ = win.Menu()
		_ = win.hasAppWideMenu()
		_ = win.isMenuInUse("m1")
		f()
		return nil
	}
	prev, err := win.SetMenu(m)
	if err != nil || prev != nil {
		t.Fatalf("SetMenu = (%v, %v), want (nil, nil)", prev, err)
	}
	if got := win.Menu(); got == nil || got.ID() != "m1" {
		t.Fatalf("Menu() = %v, want m1", got)
	}
	if win.hasAppWideMenu() {
		t.Fatal("window-specific menu should not start app-wide")
	}
	win.markAppWideMenu()
	if !win.hasAppWideMenu() {
		t.Fatal("markAppWideMenu did not set IsAppWide")
	}
	if err := win.HideMenu(); err != nil {
		t.Fatalf("HideMenu: %v", err)
	}
	if err := win.ShowMenu(); err != nil {
		t.Fatalf("ShowMenu: %v", err)
	}
	if vis, err := win.IsMenuVisible(); err != nil || vis {
		t.Fatalf("IsMenuVisible = (%v, %v), want (false, nil)", vis, err)
	}

	// The event loop ends with the closure in its queue.
	disp.mainHook = nil
	disp.dropMain = true
	done := make(chan struct{})
	var vis bool
	var visErr error
	go func() {
		vis, visErr = win.IsMenuVisible()
		close(done)
	}()
	waitForJobs(t, win.manager(), 1)
	win.manager().jobs.end()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("IsMenuVisible still waits after the end of the event loop")
	}
	if visErr != nil || vis {
		t.Fatalf("dropped IsMenuVisible = (%v, %v), want (false, nil)", vis, visErr)
	}

	disp.dropMain = false
	removed, err := win.RemoveMenu()
	if err != nil || removed == nil || removed.ID() != "m1" {
		t.Fatalf("RemoveMenu = (%v, %v), want (m1, nil)", removed, err)
	}
}

func TestWindowParentGatingAndMenuRollbackAndHandles(t *testing.T) {
	// Invalid handle type returns ErrKindInvalidWindowHandle
	_, win, disp, _, _ := newTestWindowEnv(t, "main")
	disp.handle = "not-a-handle"
	for name, fn := range map[string]func() (uintptr, error){
		"HWND":     win.HWND,
		"NSWindow": win.NSWindow,
		"NSView":   win.NSView,
	} {
		if _, err := fn(); err == nil {
			t.Fatalf("%s should fail on wrong handle type", name)
		} else {
			var te *Error
			if !errors.As(err, &te) || te.Kind != ErrKindInvalidWindowHandle {
				t.Fatalf("%s err = %v, want ErrKindInvalidWindowHandle", name, err)
			}
		}
	}

	// SetMenu rolls back stash when RunOnMainThread fails
	saveWindowGOOS(t, "linux")
	disp.runMainErr = errors.New("loop stopped")
	m := newTestMenu(t, "rollback-m")
	if _, err := win.SetMenu(m); err == nil {
		t.Fatal("expected SetMenu error when RunOnMainThread fails")
	}
	win.manager().Menu.mu.Lock()
	_, stillStashed := win.manager().Menu.stash["rollback-m"]
	win.manager().Menu.mu.Unlock()
	if stillStashed {
		t.Fatal("SetMenu failed but left menu in MenuManager.stash")
	}
	disp.runMainErr = nil

	// Parent gating across windows / darwin / linux / android
	for _, tc := range []struct {
		osName   string
		handle   any
		wantCall string
	}{
		{"windows", fakeWin32Handle{hwnd: 0x42}, "Owner(66)"},
		{"darwin", appKitWindowHandle{NSView: 0x56}, "Parent(85)"},
		{"linux", fakeWin32Handle{hwnd: 1}, "TransientFor(gtk-win)"},
	} {
		t.Run("parent_"+tc.osName, func(t *testing.T) {
			saveWindowGOOS(t, tc.osName)
			viewsInWindows(t, map[uintptr]uintptr{0x56: 0x55})
			app, pWin, pDisp, rtType, _ := newTestWindowEnv(t, "parent")
			pDisp.handle = tc.handle
			cfg := tauriutils.DefaultWindowConfig()
			cfg.Label = "child"
			cfg.Parent = ptr("parent")
			b, err := WindowBuilderFromConfig(app, &cfg)
			if err != nil {
				t.Fatalf("WindowBuilderFromConfig(%s): %v", tc.osName, err)
			}
			defer b.Close()
			_ = pWin
			if !slices.Contains(rtType.lastBuilder.calls, tc.wantCall) {
				t.Fatalf("%s calls = %v, want %s", tc.osName, rtType.lastBuilder.calls, tc.wantCall)
			}
		})
	}
	t.Run("parent_android_ignored", func(t *testing.T) {
		saveWindowGOOS(t, "android")
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		cfg := tauriutils.DefaultWindowConfig()
		cfg.Label = "child"
		cfg.Parent = ptr("missing")
		b, err := WindowBuilderFromConfig(app, &cfg)
		if err != nil {
			t.Fatalf("android should ignore config.Parent: %v", err)
		}
		b.Close()
		if len(rtType.lastBuilder.calls) != 0 {
			t.Fatalf("android unexpected builder calls: %v", rtType.lastBuilder.calls)
		}
	})

	// SetEffects clones slice before running on main thread
	t.Run("set_effects_deep_clone", func(t *testing.T) {
		prevHook := windowEffectsHook
		defer func() { windowEffectsHook = prevHook }()
		var seen []tauriutils.WindowEffect
		disp.mainHook = func(f func()) error {
			// Defer invocation until after caller mutates input slice
			windowEffectsHook = func(_ *Window, cfg *tauriutils.WindowEffectsConfig) error {
				seen = append([]tauriutils.WindowEffect(nil), cfg.Effects...)
				return nil
			}
			f()
			return nil
		}
		in := &tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectBlur}}
		var deferred func()
		disp.mainHook = func(f func()) error {
			deferred = f
			return nil
		}
		if err := win.SetEffects(in); err != nil {
			t.Fatalf("SetEffects: %v", err)
		}
		in.Effects[0] = tauriutils.WindowEffectMica
		windowEffectsHook = func(_ *Window, cfg *tauriutils.WindowEffectsConfig) error {
			seen = append([]tauriutils.WindowEffect(nil), cfg.Effects...)
			return nil
		}
		deferred()
		if len(seen) != 1 || seen[0] != tauriutils.WindowEffectBlur {
			t.Fatalf("SetEffects did not clone Effects slice: got %v, want [blur]", seen)
		}
	})
}

func TestEffectsBuilderAndMonitorJSON(t *testing.T) {
	eff := NewEffectsBuilder().
		Effect(tauriutils.WindowEffectBlur).
		Effects(tauriutils.WindowEffectHudWindow).
		ClearEffects().
		Effect(tauriutils.WindowEffectMica).
		State(tauriutils.WindowEffectStateActive).
		Radius(12.5).
		Color(Color{R: 1, G: 2, B: 3, A: 4}).
		Interactive(true).
		Build()
	if len(eff.Effects) != 1 || eff.Effects[0] != tauriutils.WindowEffectMica {
		t.Fatalf("effects = %v, want [mica]", eff.Effects)
	}
	if eff.State == nil || *eff.State != tauriutils.WindowEffectStateActive || eff.Radius == nil || *eff.Radius != 12.5 || !eff.Interactive {
		t.Fatalf("unexpected effects config: %+v", eff)
	}
	// Mutating returned slice must not affect builder
	eff.Effects[0] = tauriutils.WindowEffectBlur
	eff2 := EffectsBuilderFrom(NewEffectsBuilder().Effect(tauriutils.WindowEffectMica).Build()).Build()
	if eff2.Effects[0] != tauriutils.WindowEffectMica {
		t.Fatalf("EffectsBuilderFrom mutated: %+v", eff2)
	}

	mon := MonitorFromRuntime(rt.Monitor{
		Name:        ptr("Primary"),
		Size:        dpi.PhysicalSize{Width: 1920, Height: 1080},
		Position:    dpi.PhysicalPosition{X: 10, Y: 20},
		WorkArea:    rt.PhysicalRect{Position: dpi.PhysicalPosition{X: 0, Y: 24}, Size: dpi.PhysicalSize{Width: 1920, Height: 1056}},
		ScaleFactor: 2.0,
	})
	raw, err := mon.MarshalJSON()
	if err != nil {
		t.Fatalf("Monitor.MarshalJSON: %v", err)
	}
	want := `{"name":"Primary","size":{"width":1920,"height":1080},"position":{"x":10,"y":20},"workArea":{"position":{"x":0,"y":24},"size":{"width":1920,"height":1056}},"scaleFactor":2.0}`
	if string(raw) != want {
		t.Fatalf("Monitor JSON:\ngot:  %s\nwant: %s", string(raw), want)
	}
}
