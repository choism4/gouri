// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"errors"
	"math"
	"testing"
)

type fakeWindowBackend struct {
	win   *fakePlatformWindow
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

type fakePlatformWindow struct {
	redraws    int
	fullscreen *Fullscreen
	clearedFS  bool
}

func (w *fakePlatformWindow) Id() PlatformWindowId { return nil }
func (w *fakePlatformWindow) ScaleFactor() float64 { return 2.0 }
func (w *fakePlatformWindow) RequestRedraw()       { w.redraws++ }
func (w *fakePlatformWindow) InnerPosition() (PhysicalPosition, error) {
	return PhysicalPosition{}, nil
}
func (w *fakePlatformWindow) OuterPosition() (PhysicalPosition, error) {
	return PhysicalPosition{}, nil
}
func (w *fakePlatformWindow) SetOuterPosition(Position)                     {}
func (w *fakePlatformWindow) InnerSize() PhysicalSize                       { return PhysicalSize{} }
func (w *fakePlatformWindow) SetInnerSize(Size)                             {}
func (w *fakePlatformWindow) OuterSize() PhysicalSize                       { return PhysicalSize{} }
func (w *fakePlatformWindow) SetMinInnerSize(Size)                          {}
func (w *fakePlatformWindow) SetMaxInnerSize(Size)                          {}
func (w *fakePlatformWindow) SetInnerSizeConstraints(WindowSizeConstraints) {}
func (w *fakePlatformWindow) SetTitle(string)                               {}
func (w *fakePlatformWindow) Title() string                                 { return "" }
func (w *fakePlatformWindow) SetVisible(bool)                               {}
func (w *fakePlatformWindow) SetFocus()                                     {}
func (w *fakePlatformWindow) SetFocusable(bool)                             {}
func (w *fakePlatformWindow) IsFocused() bool                               { return false }
func (w *fakePlatformWindow) IsAlwaysOnTop() bool                           { return false }
func (w *fakePlatformWindow) SetResizable(bool)                             {}
func (w *fakePlatformWindow) SetMinimizable(bool)                           {}
func (w *fakePlatformWindow) SetMaximizable(bool)                           {}
func (w *fakePlatformWindow) SetClosable(bool)                              {}
func (w *fakePlatformWindow) SetMinimized(bool)                             {}
func (w *fakePlatformWindow) SetMaximized(bool)                             {}
func (w *fakePlatformWindow) IsMaximized() bool                             { return false }
func (w *fakePlatformWindow) IsMinimized() bool                             { return false }
func (w *fakePlatformWindow) IsVisible() bool                               { return true }
func (w *fakePlatformWindow) IsResizable() bool                             { return true }
func (w *fakePlatformWindow) IsMinimizable() bool                           { return true }
func (w *fakePlatformWindow) IsMaximizable() bool                           { return true }
func (w *fakePlatformWindow) IsClosable() bool                              { return true }
func (w *fakePlatformWindow) IsDecorated() bool                             { return true }
func (w *fakePlatformWindow) SetFullscreen(fs *Fullscreen) {
	w.fullscreen = fs
	if fs == nil {
		w.clearedFS = true
	}
}
func (w *fakePlatformWindow) Fullscreen() *Fullscreen                        { return w.fullscreen }
func (w *fakePlatformWindow) SetDecorations(bool)                            {}
func (w *fakePlatformWindow) SetAlwaysOnBottom(bool)                         {}
func (w *fakePlatformWindow) SetAlwaysOnTop(bool)                            {}
func (w *fakePlatformWindow) SetWindowIcon(*Icon)                            {}
func (w *fakePlatformWindow) SetImePosition(Position)                        {}
func (w *fakePlatformWindow) SetProgressBar(ProgressBarState)                {}
func (w *fakePlatformWindow) RequestUserAttention(*UserAttentionType)        {}
func (w *fakePlatformWindow) Theme() Theme                                   { return ThemeLight }
func (w *fakePlatformWindow) SetTheme(*Theme)                                {}
func (w *fakePlatformWindow) SetContentProtection(bool)                      {}
func (w *fakePlatformWindow) SetVisibleOnAllWorkspaces(bool)                 {}
func (w *fakePlatformWindow) SetBackgroundColor(*RGBA)                       {}
func (w *fakePlatformWindow) SetCursorIcon(CursorIcon)                       {}
func (w *fakePlatformWindow) SetCursorPosition(Position) ExternalError       { return nil }
func (w *fakePlatformWindow) SetCursorGrab(bool) ExternalError               { return nil }
func (w *fakePlatformWindow) SetCursorVisible(bool)                          {}
func (w *fakePlatformWindow) DragWindow() ExternalError                      { return nil }
func (w *fakePlatformWindow) DragResizeWindow(ResizeDirection) ExternalError { return nil }
func (w *fakePlatformWindow) SetIgnoreCursorEvents(bool) ExternalError       { return nil }
func (w *fakePlatformWindow) CursorPosition() (PhysicalPositionF64, ExternalError) {
	return PhysicalPositionF64{}, nil
}
func (w *fakePlatformWindow) CurrentMonitor() (MonitorHandle, bool) { return MonitorHandle{}, false }
func (w *fakePlatformWindow) MonitorFromPoint(float64, float64) (MonitorHandle, bool) {
	return MonitorHandle{}, false
}
func (w *fakePlatformWindow) AvailableMonitors() []PlatformMonitorHandle { return nil }
func (w *fakePlatformWindow) PrimaryMonitor() (MonitorHandle, bool)      { return MonitorHandle{}, false }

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

func TestWindowBuilderMethodsAndBuild(t *testing.T) {
	theme := ThemeDark
	icon := Icon{}
	fs := &Fullscreen{}
	b := NewWindowBuilder().
		WithInnerSize(LogicalSize{Width: 800, Height: 600}).
		WithMinInnerSize(PhysicalSize{Width: 320, Height: 240}).
		WithMaxInnerSize(LogicalSize{Width: 1600, Height: 1200}).
		WithPosition(LogicalPosition{X: 10, Y: 20}).
		WithResizable(false).
		WithMinimizable(false).
		WithMaximizable(false).
		WithClosable(false).
		WithTitle("Hello").
		WithFullscreen(fs).
		WithMaximized(true).
		WithVisible(false).
		WithTransparent(true).
		WithDecorations(false).
		WithAlwaysOnTop(true).
		WithAlwaysOnBottom(true). // clears AlwaysOnTop
		WithWindowIcon(&icon).
		WithTheme(&theme).
		WithFocused(false).
		WithFocusable(false).
		WithContentProtection(true).
		WithVisibleOnAllWorkspaces(true).
		WithBackgroundColor(RGBA{1, 2, 3, 255})

	a := b.Window
	if a.AlwaysOnTop || !a.AlwaysOnBottom {
		t.Errorf("WithAlwaysOnBottom(true) should clear AlwaysOnTop: top=%v bottom=%v", a.AlwaysOnTop, a.AlwaysOnBottom)
	}
	// Quirk: WithAlwaysOnTop(false) also clears AlwaysOnBottom.
	b2 := b.WithAlwaysOnTop(false)
	if b2.Window.AlwaysOnTop || b2.Window.AlwaysOnBottom {
		t.Errorf("WithAlwaysOnTop(false) should clear AlwaysOnBottom: top=%v bottom=%v", b2.Window.AlwaysOnTop, b2.Window.AlwaysOnBottom)
	}
	// Quirk: WithAlwaysOnBottom(false) also clears AlwaysOnTop.
	b3 := NewWindowBuilder().WithAlwaysOnTop(true).WithAlwaysOnBottom(false)
	if b3.Window.AlwaysOnTop || b3.Window.AlwaysOnBottom {
		t.Errorf("WithAlwaysOnBottom(false) should clear AlwaysOnTop: top=%v bottom=%v", b3.Window.AlwaysOnTop, b3.Window.AlwaysOnBottom)
	}

	if a.Title != "Hello" || a.BackgroundColor == nil || *a.BackgroundColor != (RGBA{1, 2, 3, 255}) {
		t.Errorf("unexpected builder attributes: %+v", a)
	}
	if !a.InnerSizeConstraints.HasMin() || !a.InnerSizeConstraints.HasMax() {
		t.Error("expected min and max constraints to be set")
	}

	// Build calls RequestRedraw() on success.
	fw := &fakePlatformWindow{}
	backend := &fakeWindowBackend{win: fw}
	target := &EventLoopWindowTarget{p: &fakeWindowTarget{}}
	win, err := b.Build(backend, target)
	if err != nil {
		t.Fatalf("Build error: %v", err)
	}
	if fw.redraws != 1 {
		t.Errorf("RequestRedraw called %d times, want 1", fw.redraws)
	}
	if win.String() != "Window { .. }" {
		t.Errorf("Window.String() = %q", win.String())
	}

	// Build propagates error without RequestRedraw.
	fw2 := &fakePlatformWindow{}
	if _, err := b.Build(&fakeWindowBackend{win: fw2, err: errors.New("fail")}, target); err == nil {
		t.Error("expected Build error")
	}
	if fw2.redraws != 0 {
		t.Error("RequestRedraw should not be called on Build error")
	}
}

func TestWindowCloseRestoresExclusiveFullscreen(t *testing.T) {
	m := NewMonitorHandle(fakeMonitor{id: 1, name: "M1"})
	mode := NewVideoMode(fakeVideoMode{size: PhysicalSize{1920, 1080}, bpp: 32, refresh: 60, monitor: m})

	// Exclusive fullscreen must be cleared on Close().
	fw := &fakePlatformWindow{fullscreen: &Fullscreen{Exclusive: &mode}}
	(&Window{window: fw}).Close()
	if !fw.clearedFS || fw.fullscreen != nil {
		t.Error("Close() did not exit exclusive fullscreen")
	}

	// Borderless fullscreen is not cleared on Close().
	fwBorderless := &fakePlatformWindow{fullscreen: &Fullscreen{Monitor: &m}}
	(&Window{window: fwBorderless}).Close()
	if fwBorderless.clearedFS {
		t.Error("Close() should not exit borderless fullscreen")
	}
}

func TestWindowSizeConstraints(t *testing.T) {
	empty := WindowSizeConstraints{}
	if empty.HasMin() || empty.HasMax() {
		t.Error("empty constraints should have neither min nor max")
	}
	minPhys, err := empty.MinSizePhysical(2.0)
	if err != nil || minPhys != (PhysicalSize{0, 0}) {
		t.Errorf("empty MinSizePhysical = (%+v, %v), want (0, 0)", minPhys, err)
	}
	maxPhys, err := empty.MaxSizePhysical(2.0)
	if err != nil || maxPhys != (PhysicalSize{math.MaxUint32, math.MaxUint32}) {
		t.Errorf("empty MaxSizePhysical = (%+v, %v), want (MaxUint32, MaxUint32)", maxPhys, err)
	}
	clamped, err := empty.Clamp(LogicalSize{Width: 400, Height: 300}, 2.0)
	if err != nil || clamped != (PhysicalSize{800, 600}) {
		t.Errorf("empty Clamp = (%+v, %v), want (800, 600)", clamped, err)
	}

	c := NewWindowSizeConstraints(
		LogicalPixelUnit{Unit: LogicalUnit{Value: 100}},
		PhysicalPixelUnit{Unit: PhysicalUnit{Value: 200}},
		LogicalPixelUnit{Unit: LogicalUnit{Value: 500}},
		nil,
	)
	if !c.HasMin() || !c.HasMax() {
		t.Error("expected HasMin and HasMax")
	}
	if got, err := c.MinSizePhysical(2.0); err != nil || got != (PhysicalSize{200, 200}) {
		t.Errorf("MinSizePhysical = (%+v, %v), want (200, 200)", got, err)
	}
	if got, err := c.MinSizeLogical(2.0); err != nil || got != (LogicalSize{100, 100}) {
		t.Errorf("MinSizeLogical = (%+v, %v), want (100, 100)", got, err)
	}
	if got, err := c.MaxSizePhysical(2.0); err != nil || got != (PhysicalSize{1000, math.MaxUint32}) {
		t.Errorf("MaxSizePhysical = (%+v, %v), want (1000, MaxUint32)", got, err)
	}
	if got, err := c.MaxSizeLogical(2.0); err != nil || got != (LogicalSize{500, math.MaxFloat64}) {
		t.Errorf("MaxSizeLogical = (%+v, %v), want (500, MaxFloat64)", got, err)
	}
	if got, err := c.Clamp(LogicalSize{Width: 50, Height: 50}, 2.0); err != nil || got != (PhysicalSize{200, 200}) {
		t.Errorf("Clamp below min = (%+v, %v), want (200, 200)", got, err)
	}
	if got, err := c.Clamp(LogicalSize{Width: 800, Height: 300}, 2.0); err != nil || got != (PhysicalSize{1000, 600}) {
		t.Errorf("Clamp above max width = (%+v, %v), want (1000, 600)", got, err)
	}
}

func TestHitTestQuirksAndDirections(t *testing.T) {
	// Rect (10, 20, 110, 120), border (5, 5).
	cases := []struct {
		name   string
		cx, cy int32
		want   ResizeDirection
		ok     bool
	}{
		{"center", 60, 70, 0, false},
		{"left edge", 14, 70, ResizeDirectionWest, true},
		{"inside left border boundary", 15, 70, 0, false},
		{"right edge boundary", 105, 70, ResizeDirectionEast, true},
		{"top edge", 60, 24, ResizeDirectionNorth, true},
		{"bottom edge boundary", 60, 115, ResizeDirectionSouth, true},
		{"top left", 14, 24, ResizeDirectionNorthWest, true},
		{"top right", 105, 24, ResizeDirectionNorthEast, true},
		{"bottom left", 14, 115, ResizeDirectionSouthWest, true},
		{"bottom right", 105, 115, ResizeDirectionSouthEast, true},
		// Upstream quirk: outside window still hits nearest edge.
		{"outside left", 0, 70, ResizeDirectionWest, true},
		{"outside top right", 200, 0, ResizeDirectionNorthEast, true},
	}
	for _, tc := range cases {
		got, ok := hitTest(10, 20, 110, 120, tc.cx, tc.cy, 5, 5)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("%s (%d,%d): got (%v, %v), want (%v, %v)", tc.name, tc.cx, tc.cy, got, ok, tc.want, tc.ok)
		}
	}

	// Upstream quirk: overlapping opposite borders fall through to false.
	if _, ok := hitTest(0, 0, 10, 10, 5, 5, 8, 2); ok {
		t.Error("expected overlapping left+right border to return false")
	}
	if _, ok := hitTest(0, 0, 10, 10, 5, 5, 2, 8); ok {
		t.Error("expected overlapping top+bottom border to return false")
	}
}
