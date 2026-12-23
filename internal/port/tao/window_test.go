// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"cmp"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
)

type fakeWindowId int

func (id fakeWindowId) Equal(other PlatformWindowId) bool {
	o, ok := other.(fakeWindowId)
	return ok && id == o
}
func (id fakeWindowId) Compare(other PlatformWindowId) int {
	return cmp.Compare(id, other.(fakeWindowId))
}
func (id fakeWindowId) String() string { return "win" }

type fakeWindowBackend struct {
	win   *recordingWindow
	attrs WindowAttributes
	err   error
}

func (b *fakeWindowBackend) NewWindow(_ PlatformEventLoopWindowTarget, attrs WindowAttributes, _ PlatformSpecificWindowBuilderAttributes) (PlatformWindow, error) {
	b.attrs = attrs
	if b.err != nil {
		return nil, b.err
	}
	return b.win, nil
}

type callRecord struct {
	name string
	arg  any
}

type recordingWindow struct {
	calls      []callRecord
	fullscreen *Fullscreen
	fsErr      error
	onSetFS    func(*Fullscreen)
	mon        MonitorHandle
	rawMon     PlatformMonitorHandle
}

func (w *recordingWindow) rec(name string, arg any) {
	w.calls = append(w.calls, callRecord{name: name, arg: arg})
}

func (w *recordingWindow) Id() PlatformWindowId {
	w.rec("Id", nil)
	return fakeWindowId(7)
}
func (w *recordingWindow) ScaleFactor() float64 {
	w.rec("ScaleFactor", nil)
	return 2.25
}
func (w *recordingWindow) RequestRedraw() { w.rec("RequestRedraw", nil) }
func (w *recordingWindow) InnerPosition() (dpi.PhysicalPosition, error) {
	w.rec("InnerPosition", nil)
	return dpi.PhysicalPosition{X: 1, Y: 2}, nil
}
func (w *recordingWindow) OuterPosition() (dpi.PhysicalPosition, error) {
	w.rec("OuterPosition", nil)
	return dpi.PhysicalPosition{X: 3, Y: 4}, nil
}
func (w *recordingWindow) SetOuterPosition(p dpi.Position) { w.rec("SetOuterPosition", p) }
func (w *recordingWindow) InnerSize() dpi.PhysicalSize {
	w.rec("InnerSize", nil)
	return dpi.PhysicalSize{Width: 100, Height: 200}
}
func (w *recordingWindow) SetInnerSize(s dpi.Size) { w.rec("SetInnerSize", s) }
func (w *recordingWindow) OuterSize() dpi.PhysicalSize {
	w.rec("OuterSize", nil)
	return dpi.PhysicalSize{Width: 300, Height: 400}
}
func (w *recordingWindow) SetMinInnerSize(s dpi.Size) { w.rec("SetMinInnerSize", s) }
func (w *recordingWindow) SetMaxInnerSize(s dpi.Size) { w.rec("SetMaxInnerSize", s) }
func (w *recordingWindow) SetInnerSizeConstraints(c WindowSizeConstraints) {
	w.rec("SetInnerSizeConstraints", c)
}
func (w *recordingWindow) SetTitle(s string)     { w.rec("SetTitle", s) }
func (w *recordingWindow) Title() string         { w.rec("Title", nil); return "t" }
func (w *recordingWindow) SetVisible(b bool)     { w.rec("SetVisible", b) }
func (w *recordingWindow) SetFocus()             { w.rec("SetFocus", nil) }
func (w *recordingWindow) SetFocusable(b bool)   { w.rec("SetFocusable", b) }
func (w *recordingWindow) IsFocused() bool       { w.rec("IsFocused", nil); return true }
func (w *recordingWindow) IsAlwaysOnTop() bool   { w.rec("IsAlwaysOnTop", nil); return true }
func (w *recordingWindow) SetResizable(b bool)   { w.rec("SetResizable", b) }
func (w *recordingWindow) SetMinimizable(b bool) { w.rec("SetMinimizable", b) }
func (w *recordingWindow) SetMaximizable(b bool) { w.rec("SetMaximizable", b) }
func (w *recordingWindow) SetClosable(b bool)    { w.rec("SetClosable", b) }
func (w *recordingWindow) SetMinimized(b bool)   { w.rec("SetMinimized", b) }
func (w *recordingWindow) SetMaximized(b bool)   { w.rec("SetMaximized", b) }
func (w *recordingWindow) IsMaximized() bool     { w.rec("IsMaximized", nil); return true }
func (w *recordingWindow) IsMinimized() bool     { w.rec("IsMinimized", nil); return false }
func (w *recordingWindow) IsVisible() bool       { w.rec("IsVisible", nil); return true }
func (w *recordingWindow) IsResizable() bool     { w.rec("IsResizable", nil); return false }
func (w *recordingWindow) IsMinimizable() bool   { w.rec("IsMinimizable", nil); return true }
func (w *recordingWindow) IsMaximizable() bool   { w.rec("IsMaximizable", nil); return false }
func (w *recordingWindow) IsClosable() bool      { w.rec("IsClosable", nil); return true }
func (w *recordingWindow) IsDecorated() bool     { w.rec("IsDecorated", nil); return false }
func cloneFullscreen(fs *Fullscreen) *Fullscreen {
	if fs == nil {
		return nil
	}
	out := &Fullscreen{}
	if fs.Exclusive != nil {
		cp := fs.Exclusive.Clone()
		out.Exclusive = &cp
	}
	if fs.Monitor != nil {
		m := *fs.Monitor
		out.Monitor = &m
	}
	return out
}

func closeFullscreen(fs *Fullscreen) {
	if fs != nil && fs.Exclusive != nil {
		fs.Exclusive.Close()
	}
}

func (w *recordingWindow) SetFullscreen(fs *Fullscreen) error {
	w.rec("SetFullscreen", fs)
	if w.onSetFS != nil {
		w.onSetFS(fs)
	}
	if w.fsErr != nil {
		return w.fsErr
	}
	prev := w.fullscreen
	w.fullscreen = cloneFullscreen(fs)
	closeFullscreen(prev)
	return nil
}
func (w *recordingWindow) Fullscreen() *Fullscreen {
	w.rec("Fullscreen", nil)
	return cloneFullscreen(w.fullscreen)
}
func (w *recordingWindow) SetDecorations(b bool)             { w.rec("SetDecorations", b) }
func (w *recordingWindow) SetAlwaysOnBottom(b bool)          { w.rec("SetAlwaysOnBottom", b) }
func (w *recordingWindow) SetAlwaysOnTop(b bool)             { w.rec("SetAlwaysOnTop", b) }
func (w *recordingWindow) SetWindowIcon(i *Icon)             { w.rec("SetWindowIcon", i) }
func (w *recordingWindow) SetImePosition(p dpi.Position)     { w.rec("SetImePosition", p) }
func (w *recordingWindow) SetProgressBar(p ProgressBarState) { w.rec("SetProgressBar", p) }
func (w *recordingWindow) RequestUserAttention(u *UserAttentionType) {
	w.rec("RequestUserAttention", u)
}
func (w *recordingWindow) Theme() Theme                     { w.rec("Theme", nil); return ThemeDark }
func (w *recordingWindow) SetTheme(t *Theme)                { w.rec("SetTheme", t) }
func (w *recordingWindow) SetContentProtection(b bool)      { w.rec("SetContentProtection", b) }
func (w *recordingWindow) SetVisibleOnAllWorkspaces(b bool) { w.rec("SetVisibleOnAllWorkspaces", b) }
func (w *recordingWindow) SetBackgroundColor(c *RGBA)       { w.rec("SetBackgroundColor", c) }
func (w *recordingWindow) SetCursorIcon(c CursorIcon)       { w.rec("SetCursorIcon", c) }
func (w *recordingWindow) SetCursorPosition(p dpi.Position) ExternalError {
	w.rec("SetCursorPosition", p)
	return nil
}
func (w *recordingWindow) SetCursorGrab(b bool) ExternalError {
	w.rec("SetCursorGrab", b)
	return nil
}
func (w *recordingWindow) SetCursorVisible(b bool) { w.rec("SetCursorVisible", b) }
func (w *recordingWindow) DragWindow() ExternalError {
	w.rec("DragWindow", nil)
	return nil
}
func (w *recordingWindow) DragResizeWindow(d ResizeDirection) ExternalError {
	w.rec("DragResizeWindow", d)
	return nil
}
func (w *recordingWindow) SetIgnoreCursorEvents(b bool) ExternalError {
	w.rec("SetIgnoreCursorEvents", b)
	return nil
}
func (w *recordingWindow) CursorPosition() (dpi.PhysicalPositionF64, ExternalError) {
	w.rec("CursorPosition", nil)
	return dpi.PhysicalPositionF64{X: 9.5, Y: 8.5}, nil
}
func (w *recordingWindow) CurrentMonitor() (MonitorHandle, bool) {
	w.rec("CurrentMonitor", nil)
	return w.mon, true
}
func (w *recordingWindow) MonitorFromPoint(x, y float64) (MonitorHandle, bool) {
	w.rec("MonitorFromPoint", [2]float64{x, y})
	return w.mon, true
}
func (w *recordingWindow) AvailableMonitors() []PlatformMonitorHandle {
	w.rec("AvailableMonitors", nil)
	return []PlatformMonitorHandle{w.rawMon}
}
func (w *recordingWindow) PrimaryMonitor() (MonitorHandle, bool) {
	w.rec("PrimaryMonitor", nil)
	return w.mon, true
}
func (w *recordingWindow) Close() {
	w.rec("Close", nil)
	closeFullscreen(w.fullscreen)
	w.fullscreen = nil
}

func TestDefaultWindowAttributes(t *testing.T) {
	a := DefaultWindowAttributes()
	if a.InnerSize != nil || a.Position != nil || a.Fullscreen != nil || a.WindowIcon != nil || a.PreferredTheme != nil || a.BackgroundColor != nil {
		t.Errorf("expected nil optional fields, got %+v", a)
	}
	if a.Title != "tao window" {
		t.Errorf("Title = %q, want %q", a.Title, "tao window")
	}
	if !a.Resizable || !a.Minimizable || !a.Maximizable || !a.Closable || !a.Visible || !a.Decorations || !a.Focused || !a.Focusable {
		t.Errorf("expected default true flags, got %+v", a)
	}
	if a.Maximized || a.Transparent || a.AlwaysOnTop || a.AlwaysOnBottom || a.ContentProtection || a.VisibleOnAllWorkspaces {
		t.Errorf("expected default false flags, got %+v", a)
	}
	if DefaultTheme() != ThemeLight {
		t.Error("DefaultTheme() should be Light")
	}
	if DefaultUserAttentionType() != UserAttentionTypeInformational {
		t.Error("DefaultUserAttentionType() should be Informational")
	}
}

func TestWindowBuilderTable(t *testing.T) {
	theme := ThemeDark
	icon := NewIcon(&fakePlatformIcon{label: "i"})
	fs := &Fullscreen{}
	size := dpi.LogicalSize{Width: 800, Height: 600}
	pos := dpi.LogicalPosition{X: 11, Y: 22}
	constraints := NewWindowSizeConstraints(
		dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 10}},
		dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 20}},
		dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 300}},
		dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 400}},
	)
	bg := RGBA{1, 2, 3, 255}

	tests := []struct {
		name  string
		apply func(WindowBuilder) WindowBuilder
		check func(WindowAttributes) bool
	}{
		{"WithInnerSize", func(b WindowBuilder) WindowBuilder { return b.WithInnerSize(size) }, func(a WindowAttributes) bool { return a.InnerSize == size }},
		{"WithMinInnerSize", func(b WindowBuilder) WindowBuilder {
			return b.WithMinInnerSize(dpi.PhysicalSize{Width: 123, Height: 456})
		}, func(a WindowAttributes) bool {
			return a.InnerSizeConstraints.MinWidth == (dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 123}}) &&
				a.InnerSizeConstraints.MinHeight == (dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 456}})
		}},
		{"WithMaxInnerSize", func(b WindowBuilder) WindowBuilder {
			return b.WithMaxInnerSize(dpi.LogicalSize{Width: 789, Height: 321})
		}, func(a WindowAttributes) bool {
			return a.InnerSizeConstraints.MaxWidth == (dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 789}}) &&
				a.InnerSizeConstraints.MaxHeight == (dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 321}})
		}},
		{"WithInnerSizeConstraints", func(b WindowBuilder) WindowBuilder { return b.WithInnerSizeConstraints(constraints) }, func(a WindowAttributes) bool { return a.InnerSizeConstraints == constraints }},
		{"WithPosition", func(b WindowBuilder) WindowBuilder { return b.WithPosition(pos) }, func(a WindowAttributes) bool { return a.Position == pos }},
		{"WithResizable", func(b WindowBuilder) WindowBuilder { return b.WithResizable(false) }, func(a WindowAttributes) bool { return !a.Resizable }},
		{"WithMinimizable", func(b WindowBuilder) WindowBuilder { return b.WithMinimizable(false) }, func(a WindowAttributes) bool { return !a.Minimizable && a.Maximizable }},
		{"WithMaximizable", func(b WindowBuilder) WindowBuilder { return b.WithMaximizable(false) }, func(a WindowAttributes) bool { return !a.Maximizable && a.Minimizable }},
		{"WithClosable", func(b WindowBuilder) WindowBuilder { return b.WithClosable(false) }, func(a WindowAttributes) bool { return !a.Closable }},
		{"WithTitle", func(b WindowBuilder) WindowBuilder { return b.WithTitle("Hello") }, func(a WindowAttributes) bool { return a.Title == "Hello" }},
		{"WithFullscreen", func(b WindowBuilder) WindowBuilder { return b.WithFullscreen(fs) }, func(a WindowAttributes) bool { return a.Fullscreen == fs }},
		{"WithMaximized", func(b WindowBuilder) WindowBuilder { return b.WithMaximized(true) }, func(a WindowAttributes) bool { return a.Maximized }},
		{"WithVisible", func(b WindowBuilder) WindowBuilder { return b.WithVisible(false) }, func(a WindowAttributes) bool { return !a.Visible }},
		{"WithTransparent", func(b WindowBuilder) WindowBuilder { return b.WithTransparent(true) }, func(a WindowAttributes) bool { return a.Transparent }},
		{"WithDecorations", func(b WindowBuilder) WindowBuilder { return b.WithDecorations(false) }, func(a WindowAttributes) bool { return !a.Decorations }},
		{"WithAlwaysOnTop(true)", func(b WindowBuilder) WindowBuilder { return b.WithAlwaysOnBottom(true).WithAlwaysOnTop(true) }, func(a WindowAttributes) bool { return a.AlwaysOnTop && !a.AlwaysOnBottom }},
		{"WithAlwaysOnTop(false) clears bottom", func(b WindowBuilder) WindowBuilder { return b.WithAlwaysOnBottom(true).WithAlwaysOnTop(false) }, func(a WindowAttributes) bool { return !a.AlwaysOnTop && !a.AlwaysOnBottom }},
		{"WithAlwaysOnBottom(true)", func(b WindowBuilder) WindowBuilder { return b.WithAlwaysOnTop(true).WithAlwaysOnBottom(true) }, func(a WindowAttributes) bool { return a.AlwaysOnBottom && !a.AlwaysOnTop }},
		{"WithAlwaysOnBottom(false) clears top", func(b WindowBuilder) WindowBuilder { return b.WithAlwaysOnTop(true).WithAlwaysOnBottom(false) }, func(a WindowAttributes) bool { return !a.AlwaysOnBottom && !a.AlwaysOnTop }},
		{"WithWindowIcon", func(b WindowBuilder) WindowBuilder { return b.WithWindowIcon(&icon) }, func(a WindowAttributes) bool { return a.WindowIcon == &icon }},
		{"WithTheme", func(b WindowBuilder) WindowBuilder { return b.WithTheme(&theme) }, func(a WindowAttributes) bool { return a.PreferredTheme == &theme }},
		{"WithFocused", func(b WindowBuilder) WindowBuilder { return b.WithFocused(false) }, func(a WindowAttributes) bool { return !a.Focused }},
		{"WithFocusable", func(b WindowBuilder) WindowBuilder { return b.WithFocusable(false) }, func(a WindowAttributes) bool { return !a.Focusable }},
		{"WithContentProtection", func(b WindowBuilder) WindowBuilder { return b.WithContentProtection(true) }, func(a WindowAttributes) bool { return a.ContentProtection }},
		{"WithVisibleOnAllWorkspaces", func(b WindowBuilder) WindowBuilder { return b.WithVisibleOnAllWorkspaces(true) }, func(a WindowAttributes) bool { return a.VisibleOnAllWorkspaces }},
		{"WithBackgroundColor", func(b WindowBuilder) WindowBuilder { return b.WithBackgroundColor(bg) }, func(a WindowAttributes) bool { return a.BackgroundColor != nil && *a.BackgroundColor == bg }},
	}

	for _, tc := range tests {
		got := tc.apply(NewWindowBuilder()).Window
		if !tc.check(got) {
			t.Errorf("%s failed: %+v", tc.name, got)
		}
	}

	// Debug String matches WindowBuilder { window: ... } without platformSpecific.
	b := NewWindowBuilder().WithTitle("DbgTitle")
	b.PlatformSpecific = "secret-platform-field"
	if s := b.String(); !strings.Contains(s, "WindowBuilder { window:") || !strings.Contains(s, "DbgTitle") || strings.Contains(s, "secret-platform-field") {
		t.Errorf("unexpected WindowBuilder.String() = %q", s)
	}

	// Build calls RequestRedraw() on success, not on error.
	fw := &recordingWindow{}
	target := &EventLoopWindowTarget{p: &fakeWindowTarget{}}
	win, err := b.Build(&fakeWindowBackend{win: fw}, target)
	if err != nil {
		t.Fatalf("Build error: %v", err)
	}
	if len(fw.calls) != 1 || fw.calls[0].name != "RequestRedraw" {
		t.Errorf("Build calls = %+v, want [RequestRedraw]", fw.calls)
	}
	if win.String() != "Window { .. }" {
		t.Errorf("Window.String() = %q", win.String())
	}

	fw2 := &recordingWindow{}
	if _, err := b.Build(&fakeWindowBackend{win: fw2, err: errors.New("fail")}, target); err == nil {
		t.Error("expected Build error")
	}
	if len(fw2.calls) != 0 {
		t.Errorf("Build error should not call RequestRedraw, got %+v", fw2.calls)
	}
}

func TestWindowForwardingAllMethods(t *testing.T) {
	rawMon := fakeMonitor{id: 1, name: "M1"}
	mon := NewMonitorHandle(rawMon)
	rw := &recordingWindow{mon: mon, rawMon: rawMon}
	w := WrapWindow(rw)

	expect := func(name string, wantArg any) {
		t.Helper()
		if len(rw.calls) == 0 {
			t.Fatalf("%s: no call recorded", name)
		}
		got := rw.calls[len(rw.calls)-1]
		if got.name != name || !reflect.DeepEqual(got.arg, wantArg) {
			t.Errorf("call = %+v, want {%s %v}", got, name, wantArg)
		}
	}

	if !w.Id().Equal(NewWindowId(fakeWindowId(7))) {
		t.Error("Id mismatch")
	}
	expect("Id", nil)
	if w.ScaleFactor() != 2.25 {
		t.Error("ScaleFactor mismatch")
	}
	expect("ScaleFactor", nil)
	w.RequestRedraw()
	expect("RequestRedraw", nil)

	if p, err := w.InnerPosition(); err != nil || p != (dpi.PhysicalPosition{X: 1, Y: 2}) {
		t.Error("InnerPosition mismatch")
	}
	expect("InnerPosition", nil)
	if p, err := w.OuterPosition(); err != nil || p != (dpi.PhysicalPosition{X: 3, Y: 4}) {
		t.Error("OuterPosition mismatch")
	}
	expect("OuterPosition", nil)
	pos := dpi.LogicalPosition{X: 5, Y: 6}
	w.SetOuterPosition(pos)
	expect("SetOuterPosition", pos)
	if s := w.InnerSize(); s != (dpi.PhysicalSize{Width: 100, Height: 200}) {
		t.Error("InnerSize mismatch")
	}
	expect("InnerSize", nil)
	sz := dpi.LogicalSize{Width: 7, Height: 8}
	w.SetInnerSize(sz)
	expect("SetInnerSize", sz)
	if s := w.OuterSize(); s != (dpi.PhysicalSize{Width: 300, Height: 400}) {
		t.Error("OuterSize mismatch")
	}
	expect("OuterSize", nil)
	minS := dpi.PhysicalSize{Width: 10, Height: 20}
	maxS := dpi.PhysicalSize{Width: 30, Height: 40}
	w.SetMinInnerSize(minS)
	expect("SetMinInnerSize", minS)
	w.SetMaxInnerSize(maxS)
	expect("SetMaxInnerSize", maxS)
	c := NewWindowSizeConstraints(nil, nil, dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 500}}, nil)
	w.SetInnerSizeConstraints(c)
	expect("SetInnerSizeConstraints", c)

	w.SetTitle("abc")
	expect("SetTitle", "abc")
	if w.Title() != "t" {
		t.Error("Title mismatch")
	}
	expect("Title", nil)
	w.SetVisible(false)
	expect("SetVisible", false)
	w.SetFocus()
	expect("SetFocus", nil)
	w.SetFocusable(false)
	expect("SetFocusable", false)
	if !w.IsFocused() {
		t.Error("IsFocused mismatch")
	}
	expect("IsFocused", nil)
	if !w.IsAlwaysOnTop() {
		t.Error("IsAlwaysOnTop mismatch")
	}
	expect("IsAlwaysOnTop", nil)
	w.SetResizable(false)
	expect("SetResizable", false)
	w.SetMinimizable(false)
	expect("SetMinimizable", false)
	w.SetMaximizable(true)
	expect("SetMaximizable", true)
	w.SetClosable(false)
	expect("SetClosable", false)
	w.SetMinimized(true)
	expect("SetMinimized", true)
	w.SetMaximized(false)
	expect("SetMaximized", false)
	if !w.IsMaximized() {
		t.Error("IsMaximized mismatch")
	}
	expect("IsMaximized", nil)
	if w.IsMinimized() {
		t.Error("IsMinimized mismatch")
	}
	expect("IsMinimized", nil)
	if !w.IsVisible() {
		t.Error("IsVisible mismatch")
	}
	expect("IsVisible", nil)
	if w.IsResizable() {
		t.Error("IsResizable mismatch")
	}
	expect("IsResizable", nil)
	if !w.IsMinimizable() {
		t.Error("IsMinimizable mismatch")
	}
	expect("IsMinimizable", nil)
	if w.IsMaximizable() {
		t.Error("IsMaximizable mismatch")
	}
	expect("IsMaximizable", nil)
	if !w.IsClosable() {
		t.Error("IsClosable mismatch")
	}
	expect("IsClosable", nil)
	if w.IsDecorated() {
		t.Error("IsDecorated mismatch")
	}
	expect("IsDecorated", nil)

	fs := &Fullscreen{Monitor: &mon}
	if err := w.SetFullscreen(fs); err != nil {
		t.Errorf("SetFullscreen error: %v", err)
	}
	expect("SetFullscreen", fs)
	if got := w.Fullscreen(); !got.Equal(fs) {
		t.Errorf("Fullscreen mismatch: got %+v, want %+v", got, fs)
	}
	expect("Fullscreen", nil)
	rw.fsErr = errors.New("mode change failed")
	if err := w.SetFullscreen(nil); err == nil {
		t.Error("expected SetFullscreen error propagation")
	}
	rw.fsErr = nil

	w.SetDecorations(false)
	expect("SetDecorations", false)
	w.SetAlwaysOnBottom(true)
	expect("SetAlwaysOnBottom", true)
	w.SetAlwaysOnTop(true)
	expect("SetAlwaysOnTop", true)
	icon := NewIcon(&fakePlatformIcon{label: "ic"})
	w.SetWindowIcon(&icon)
	expect("SetWindowIcon", &icon)
	w.SetImePosition(pos)
	expect("SetImePosition", pos)
	progVal := uint64(42)
	prog := ProgressBarState{Progress: &progVal}
	w.SetProgressBar(prog)
	expect("SetProgressBar", prog)
	attn := UserAttentionTypeCritical
	w.RequestUserAttention(&attn)
	expect("RequestUserAttention", &attn)
	if w.Theme() != ThemeDark {
		t.Error("Theme mismatch")
	}
	expect("Theme", nil)
	th := ThemeDark
	w.SetTheme(&th)
	expect("SetTheme", &th)
	w.SetContentProtection(true)
	expect("SetContentProtection", true)
	w.SetVisibleOnAllWorkspaces(true)
	expect("SetVisibleOnAllWorkspaces", true)
	bg := RGBA{9, 8, 7, 6}
	w.SetBackgroundColor(&bg)
	expect("SetBackgroundColor", &bg)

	w.SetCursorIcon(CursorIconHand)
	expect("SetCursorIcon", CursorIconHand)
	if err := w.SetCursorPosition(pos); err != nil {
		t.Error(err)
	}
	expect("SetCursorPosition", pos)
	if err := w.SetCursorGrab(true); err != nil {
		t.Error(err)
	}
	expect("SetCursorGrab", true)
	w.SetCursorVisible(false)
	expect("SetCursorVisible", false)
	if err := w.DragWindow(); err != nil {
		t.Error(err)
	}
	expect("DragWindow", nil)
	if err := w.DragResizeWindow(ResizeDirectionSouthEast); err != nil {
		t.Error(err)
	}
	expect("DragResizeWindow", ResizeDirectionSouthEast)
	if err := w.SetIgnoreCursorEvents(true); err != nil {
		t.Error(err)
	}
	expect("SetIgnoreCursorEvents", true)
	if cp, err := w.CursorPosition(); err != nil || cp != (dpi.PhysicalPositionF64{X: 9.5, Y: 8.5}) {
		t.Error("CursorPosition mismatch")
	}
	expect("CursorPosition", nil)

	if _, ok := w.CurrentMonitor(); !ok {
		t.Error("CurrentMonitor mismatch")
	}
	expect("CurrentMonitor", nil)
	if _, ok := w.MonitorFromPoint(1.5, 2.5); !ok {
		t.Error("MonitorFromPoint mismatch")
	}
	expect("MonitorFromPoint", [2]float64{1.5, 2.5})
	if len(w.AvailableMonitors()) != 1 {
		t.Error("AvailableMonitors mismatch")
	}
	expect("AvailableMonitors", nil)
	if _, ok := w.PrimaryMonitor(); !ok {
		t.Error("PrimaryMonitor mismatch")
	}
	expect("PrimaryMonitor", nil)
}

func TestWindowCloseOrder(t *testing.T) {
	m := NewMonitorHandle(fakeMonitor{id: 1, name: "M1"})
	rawMode := &fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1080}, bpp: 32, refresh: 60, monitor: m}
	mode := NewVideoMode(rawMode)

	// Exclusive fullscreen: Fullscreen() -> SetFullscreen(nil) -> Close().
	// Close also releases the retained VideoMode returned by Fullscreen().
	rw := &recordingWindow{fullscreen: &Fullscreen{Exclusive: &mode}}
	win := WrapWindow(rw)
	if err := win.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
	got := []string{rw.calls[0].name, rw.calls[1].name, rw.calls[2].name}
	if !reflect.DeepEqual(got, []string{"Fullscreen", "SetFullscreen", "Close"}) || rw.calls[1].arg != (*Fullscreen)(nil) {
		t.Errorf("exclusive Close call order = %+v, want Fullscreen -> SetFullscreen(nil) -> Close", rw.calls)
	}
	if got := rawMode.closeCount.Load(); got != 1 {
		t.Errorf("expected retained exclusive VideoMode released once, got %d", got)
	}

	// Second Close call is a no-op.
	if err := win.Close(); err != nil {
		t.Fatalf("second Close error: %v", err)
	}
	if len(rw.calls) != 3 {
		t.Errorf("second Close should be a no-op, got calls %+v", rw.calls)
	}

	// Reentrant Close inside SetFullscreen(nil) is a no-op.
	reRawMode := &fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1080}, bpp: 32, refresh: 60, monitor: m}
	reMode := NewVideoMode(reRawMode)
	reRW := &recordingWindow{fullscreen: &Fullscreen{Exclusive: &reMode}}
	reWin := WrapWindow(reRW)
	reRW.onSetFS = func(*Fullscreen) { _ = reWin.Close() }
	if err := reWin.Close(); err != nil {
		t.Fatalf("reentrant Close error: %v", err)
	}
	reNames := make([]string, len(reRW.calls))
	for i, c := range reRW.calls {
		reNames[i] = c.name
	}
	if !reflect.DeepEqual(reNames, []string{"Fullscreen", "SetFullscreen", "Close"}) {
		t.Errorf("reentrant Close calls = %v, want [Fullscreen SetFullscreen Close]", reNames)
	}

	// Exclusive fullscreen with SetFullscreen error still calls Close().
	errMode := NewVideoMode(&fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1080}, bpp: 32, refresh: 60, monitor: m})
	rwErr := &recordingWindow{fullscreen: &Fullscreen{Exclusive: &errMode}, fsErr: errors.New("restore failed")}
	if err := WrapWindow(rwErr).Close(); err == nil {
		t.Error("expected Close to return SetFullscreen error")
	}
	if rwErr.calls[len(rwErr.calls)-1].name != "Close" {
		t.Errorf("expected Close to still be called, got %+v", rwErr.calls)
	}

	// Ownership scenario: pick modes[0], SetFullscreen (fake clones), close list & pick;
	// mode stays alive until Window.Close().
	ownRaw := &fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1080}, bpp: 32, refresh: 60, monitor: m}
	modes := []VideoMode{NewVideoMode(ownRaw)}
	pick := modes[0]
	ownRW := &recordingWindow{}
	ownWin := WrapWindow(ownRW)
	if err := ownWin.SetFullscreen(&Fullscreen{Exclusive: &pick}); err != nil {
		t.Fatalf("SetFullscreen error: %v", err)
	}
	for i := range modes {
		modes[i].Close()
	}
	pick.Close()
	if got := ownRaw.closeCount.Load(); got != 0 {
		t.Fatalf("mode freed while window is in exclusive fullscreen (closeCount=%d)", got)
	}
	if err := ownWin.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
	if got := ownRaw.closeCount.Load(); got != 1 {
		t.Fatalf("expected mode released once after Close, got %d", got)
	}

	// Borderless fullscreen: Fullscreen() -> Close() (no SetFullscreen).
	rwB := &recordingWindow{fullscreen: &Fullscreen{Monitor: &m}}
	if err := WrapWindow(rwB).Close(); err != nil {
		t.Fatalf("Close borderless error: %v", err)
	}
	gotB := []string{rwB.calls[0].name, rwB.calls[1].name}
	if !reflect.DeepEqual(gotB, []string{"Fullscreen", "Close"}) {
		t.Errorf("borderless Close call order = %+v, want Fullscreen -> Close", rwB.calls)
	}
}

func TestFullscreenEqual(t *testing.T) {
	m1 := NewMonitorHandle(fakeMonitor{id: 1, name: "M1"})
	m2 := NewMonitorHandle(fakeMonitor{id: 2, name: "M2"})
	vm1 := NewVideoMode(&fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1080}, bpp: 32, refresh: 60, monitor: m1})
	vm2 := NewVideoMode(&fakeVideoMode{size: dpi.PhysicalSize{Width: 1280, Height: 720}, bpp: 32, refresh: 60, monitor: m1})

	ex1 := &Fullscreen{Exclusive: &vm1}
	ex1b := &Fullscreen{Exclusive: &vm1}
	ex2 := &Fullscreen{Exclusive: &vm2}
	bNil := &Fullscreen{}
	b1 := &Fullscreen{Monitor: &m1}
	b1b := &Fullscreen{Monitor: &m1}
	b2 := &Fullscreen{Monitor: &m2}

	if !ex1.Equal(ex1b) {
		t.Error("identical exclusive modes should be equal")
	}
	if ex1.Equal(ex2) {
		t.Error("different exclusive modes must not be equal")
	}
	if !b1.Equal(b1b) {
		t.Error("identical borderless monitors should be equal")
	}
	if b1.Equal(b2) {
		t.Error("different borderless monitors must not be equal")
	}
	if b1.Equal(bNil) || bNil.Equal(b1) {
		t.Error("borderless(monitor) must not equal borderless(nil)")
	}
	if ex1.Equal(b1) || b1.Equal(ex1) {
		t.Error("exclusive must not equal borderless")
	}
}

func TestWindowEnumOrders(t *testing.T) {
	cursorIcons := []CursorIcon{
		CursorIconDefault, CursorIconCrosshair, CursorIconHand, CursorIconArrow, CursorIconMove,
		CursorIconText, CursorIconWait, CursorIconHelp, CursorIconProgress, CursorIconNotAllowed,
		CursorIconContextMenu, CursorIconCell, CursorIconVerticalText, CursorIconAlias, CursorIconCopy,
		CursorIconNoDrop, CursorIconGrab, CursorIconGrabbing, CursorIconAllScroll, CursorIconZoomIn,
		CursorIconZoomOut, CursorIconEResize, CursorIconNResize, CursorIconNeResize, CursorIconNwResize,
		CursorIconSResize, CursorIconSeResize, CursorIconSwResize, CursorIconWResize, CursorIconEwResize,
		CursorIconNsResize, CursorIconNeswResize, CursorIconNwseResize, CursorIconColResize, CursorIconRowResize,
	}
	for i, v := range cursorIcons {
		if int(v) != i {
			t.Errorf("CursorIcon[%d] = %d, want %d", i, v, i)
		}
	}

	dirs := []ResizeDirection{
		ResizeDirectionEast, ResizeDirectionNorth, ResizeDirectionNorthEast, ResizeDirectionNorthWest,
		ResizeDirectionSouth, ResizeDirectionSouthEast, ResizeDirectionSouthWest, ResizeDirectionWest,
	}
	for i, v := range dirs {
		if int(v) != i {
			t.Errorf("ResizeDirection[%d] = %d, want %d", i, v, i)
		}
	}

	prog := []ProgressState{
		ProgressStateNone, ProgressStateNormal, ProgressStateIndeterminate, ProgressStatePaused, ProgressStateError,
	}
	for i, v := range prog {
		if int(v) != i {
			t.Errorf("ProgressState[%d] = %d, want %d", i, v, i)
		}
	}

	if ThemeLight != 0 || ThemeDark != 1 {
		t.Error("Theme order mismatch")
	}
	if UserAttentionTypeCritical != 0 || UserAttentionTypeInformational != 1 {
		t.Error("UserAttentionType order mismatch")
	}
}

func TestWindowSizeConstraints(t *testing.T) {
	empty := WindowSizeConstraints{}
	if empty.HasMin() || empty.HasMax() {
		t.Error("empty constraints should have neither min nor max")
	}
	minPhys, err := empty.MinSizePhysical(2.0)
	if err != nil || minPhys != (dpi.PhysicalSize{Width: 0, Height: 0}) {
		t.Errorf("empty MinSizePhysical = (%+v, %v), want (0, 0)", minPhys, err)
	}
	maxPhys, err := empty.MaxSizePhysical(2.0)
	if err != nil || maxPhys != (dpi.PhysicalSize{Width: math.MaxUint32, Height: math.MaxUint32}) {
		t.Errorf("empty MaxSizePhysical = (%+v, %v), want (MaxUint32, MaxUint32)", maxPhys, err)
	}

	c := NewWindowSizeConstraints(
		dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 100}},
		dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 200}},
		dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 500}},
		nil,
	)
	if !c.HasMin() || !c.HasMax() {
		t.Error("expected HasMin and HasMax")
	}
	if got, err := c.MinSizePhysical(2.0); err != nil || got != (dpi.PhysicalSize{Width: 200, Height: 200}) {
		t.Errorf("MinSizePhysical = (%+v, %v)", got, err)
	}
	if got, err := c.MinSizePhysicalI32(2.0); err != nil || got != (dpi.PhysicalSizeI32{Width: 200, Height: 200}) {
		t.Errorf("MinSizePhysicalI32 = (%+v, %v)", got, err)
	}
	if got, err := c.MinSizeLogical(2.0); err != nil || got != (dpi.LogicalSize{Width: 100, Height: 100}) {
		t.Errorf("MinSizeLogical = (%+v, %v)", got, err)
	}
	if got, err := c.MaxSizePhysical(2.0); err != nil || got != (dpi.PhysicalSize{Width: 1000, Height: math.MaxUint32}) {
		t.Errorf("MaxSizePhysical = (%+v, %v)", got, err)
	}
	if got, err := c.MaxSizePhysicalI32(2.0); err != nil || got != (dpi.PhysicalSizeI32{Width: 1000, Height: math.MaxInt32}) {
		t.Errorf("MaxSizePhysicalI32 = (%+v, %v), want (1000, MaxInt32)", got, err)
	}
	if got, err := c.MaxSizeLogical(2.0); err != nil || got != (dpi.LogicalSize{Width: 500, Height: math.MaxFloat64}) {
		t.Errorf("MaxSizeLogical = (%+v, %v)", got, err)
	}
	if got, err := c.Clamp(dpi.LogicalSize{Width: 50, Height: 50}, 2.0); err != nil || got != (dpi.PhysicalSize{Width: 200, Height: 200}) {
		t.Errorf("Clamp below min = (%+v, %v)", got, err)
	}
	if got, err := c.Clamp(dpi.LogicalSize{Width: 800, Height: 300}, 2.0); err != nil || got != (dpi.PhysicalSize{Width: 1000, Height: 600}) {
		t.Errorf("Clamp above max width = (%+v, %v)", got, err)
	}

	// Constraint bounds are rounded via PhysicalSize<f64> -> PhysicalSize<u32> before clamping.
	frac := NewWindowSizeConstraints(
		dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 100.6}},
		dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 100.4}},
		dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 200.4}},
		dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 200.6}},
	)
	if got, err := frac.Clamp(dpi.LogicalSize{Width: 50, Height: 50}, 1.0); err != nil || got != (dpi.PhysicalSize{Width: 101, Height: 100}) {
		t.Errorf("fractional min Clamp = (%+v, %v), want (101, 100)", got, err)
	}
	if got, err := frac.Clamp(dpi.LogicalSize{Width: 500, Height: 500}, 1.0); err != nil || got != (dpi.PhysicalSize{Width: 200, Height: 201}) {
		t.Errorf("fractional max Clamp = (%+v, %v), want (200, 201)", got, err)
	}
}

func TestHitTestQuirksAndExactBoundaries(t *testing.T) {
	// Rect (10, 20, 110, 120), border (5, 5).
	cases := []struct {
		name   string
		cx, cy int32
		want   ResizeDirection
		ok     bool
	}{
		{"center", 60, 70, 0, false},
		{"left edge", 14, 70, ResizeDirectionWest, true},
		{"inside left boundary", 15, 70, 0, false},
		{"right edge boundary", 105, 70, ResizeDirectionEast, true},
		{"inside right boundary", 104, 70, 0, false},
		{"top edge", 60, 24, ResizeDirectionNorth, true},
		{"inside top boundary", 60, 25, 0, false},
		{"bottom edge boundary", 60, 115, ResizeDirectionSouth, true},
		{"inside bottom boundary", 60, 114, 0, false},
		{"top left", 14, 24, ResizeDirectionNorthWest, true},
		{"top right", 105, 24, ResizeDirectionNorthEast, true},
		{"bottom left", 14, 115, ResizeDirectionSouthWest, true},
		{"bottom right", 105, 115, ResizeDirectionSouthEast, true},
		// Upstream quirk: outside window still hits nearest edge.
		{"outside left", 0, 70, ResizeDirectionWest, true},
		{"outside top right", 200, 0, ResizeDirectionNorthEast, true},
	}
	for _, tc := range cases {
		got, ok := HitTest(10, 20, 110, 120, tc.cx, tc.cy, 5, 5)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("%s (%d,%d): got (%v, %v), want (%v, %v)", tc.name, tc.cx, tc.cy, got, ok, tc.want, tc.ok)
		}
	}

	// Upstream quirk: overlapping opposite borders fall through to false.
	if _, ok := HitTest(0, 0, 10, 10, 5, 5, 8, 2); ok {
		t.Error("expected overlapping left+right border to return false")
	}
	if _, ok := HitTest(0, 0, 10, 10, 5, 5, 2, 8); ok {
		t.Error("expected overlapping top+bottom border to return false")
	}
}
