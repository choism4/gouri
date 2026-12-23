// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package trayicon

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
)

func strPtr(s string) *string { return &s }

func TestCounterAndTrayIconId(t *testing.T) {
	c := NewCounter()
	if got := []uint32{c.Next(), c.Next(), c.Next()}; !slices.Equal(got, []uint32{1, 2, 3}) {
		t.Fatalf("Counter = %v, want [1 2 3]", got)
	}
	// Wraparound from MaxUint32 -> 0 -> 1 (matches AtomicU32::fetch_add(1, Relaxed)).
	c.n.Store(math.MaxUint32 - 1)
	if got := []uint32{c.Next(), c.Next(), c.Next()}; !slices.Equal(got, []uint32{math.MaxUint32, 0, 1}) {
		t.Fatalf("Counter wrap = %v", got)
	}

	// Upstream tray_icon_id::test::is_eq
	id := NewTrayIconId("t")
	if !id.Equal(NewTrayIconId("t")) || !id.EqualString("t") || id.String() != "t" {
		t.Fatalf("TrayIconId equality failed: %+v", id)
	}
	if DefaultTrayIconId().String() != "" {
		t.Fatalf("DefaultTrayIconId should be empty")
	}
	if id.Compare(NewTrayIconId("u")) >= 0 || id.Compare(NewTrayIconId("s")) <= 0 {
		t.Fatalf("TrayIconId compare failed")
	}
	u1, u2 := newUniqueTrayIconId(), newUniqueTrayIconId()
	pidPrefix := fmt.Sprintf("%d-", os.Getpid())
	if !strings.HasPrefix(u1.Value, pidPrefix) || !strings.HasPrefix(u2.Value, pidPrefix) || u1.Equal(u2) {
		t.Fatalf("unique IDs invalid: %q %q", u1.Value, u2.Value)
	}

	raw, err := json.Marshal(id)
	if err != nil || string(raw) != `"t"` {
		t.Fatalf("TrayIconId JSON = %q err=%v", raw, err)
	}
	var decoded TrayIconId
	if err := json.Unmarshal([]byte(`"tray-42"`), &decoded); err != nil || decoded.Value != "tray-42" {
		t.Fatalf("TrayIconId unmarshal = %+v err=%v", decoded, err)
	}
	if err := json.Unmarshal([]byte(`123`), &decoded); err == nil {
		t.Fatal("TrayIconId must reject non-string JSON")
	}
}

func TestErrors(t *testing.T) {
	if ErrNotMainThread.Error() != "not on the main thread" {
		t.Fatalf("ErrNotMainThread = %q", ErrNotMainThread)
	}
	inner := errors.New("encode boom")
	pe := PngEncodingError{Err: inner}
	if pe.Error() != "encode boom" || !errors.Is(pe, inner) {
		t.Fatalf("PngEncodingError mismatch: %v", pe)
	}
	if (PngEncodingError{}).Error() != "png encoding error" {
		t.Fatal("zero PngEncodingError message mismatch")
	}
	ke := KsniError{Err: inner}
	if ke.Error() != "encode boom" || !errors.Is(ke, inner) {
		t.Fatalf("KsniError mismatch: %v", ke)
	}
	if (KsniError{}).Error() != "ksni error" {
		t.Fatal("zero KsniError message mismatch")
	}
	if ErrClosed.Error() != "this tray icon was closed" {
		t.Fatalf("ErrClosed = %q", ErrClosed)
	}
	if ErrBusy.Error() != "tray icon platform object is already borrowed" {
		t.Fatalf("ErrBusy = %q", ErrBusy)
	}
}

func TestRustDebugStringAndEventEdgeCases(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", `""`},
		{"\x00\t\r\n\\\"", `"\0\t\r\n\\\""`},
		{"\x1f ~ \x7f", `"\u{1f} ~ \u{7f}"`},
		{"café 경로 e\u0301 \u00a0", `"café 경로 e\u{301} \u{a0}"`},
	}
	for _, tc := range cases {
		if got := rustDebugString(tc.in); got != tc.want {
			t.Errorf("rustDebugString(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
	if MouseButtonStateUp.String() != "Up" || MouseButtonStateDown.String() != "Down" || MouseButtonState(9).String() != "MouseButtonState(9)" {
		t.Fatal("MouseButtonState.String mismatch")
	}
	if _, err := MouseButtonState(9).MarshalJSON(); err == nil {
		t.Fatal("invalid MouseButtonState must fail MarshalJSON")
	}
	var ms MouseButtonState
	if err := json.Unmarshal([]byte(`"Up"`), &ms); err != nil || ms != MouseButtonStateUp {
		t.Fatalf("unmarshal Up: %v %v", ms, err)
	}
	if err := json.Unmarshal([]byte(`"Bad"`), &ms); err == nil {
		t.Fatal("invalid MouseButtonState must fail UnmarshalJSON")
	}
	if err := json.Unmarshal([]byte(`123`), &ms); err == nil {
		t.Fatal("non-string MouseButtonState must fail UnmarshalJSON")
	}

	if MouseButtonLeft.String() != "Left" || MouseButtonRight.String() != "Right" || MouseButtonMiddle.String() != "Middle" || MouseButton(9).String() != "MouseButton(9)" {
		t.Fatal("MouseButton.String mismatch")
	}
	if _, err := MouseButton(9).MarshalJSON(); err == nil {
		t.Fatal("invalid MouseButton must fail MarshalJSON")
	}
	var mb MouseButton
	if err := json.Unmarshal([]byte(`"Middle"`), &mb); err != nil || mb != MouseButtonMiddle {
		t.Fatalf("unmarshal Middle: %v %v", mb, err)
	}
	if err := json.Unmarshal([]byte(`123`), &mb); err == nil {
		t.Fatal("non-string MouseButton must fail UnmarshalJSON")
	}

	if _, err := (TrayIconEvent{Kind: "Nope"}).MarshalJSON(); err == nil {
		t.Fatal("unknown TrayIconEvent kind must fail MarshalJSON")
	}
}

func TestIconDimensionsOverflowRefused(t *testing.T) {
	// Memory-safety departure from tray-icon 0.25.1 release wraparound:
	// 65536*65536 = 4294967296 must NOT wrap to 0 in uint32.
	_, err := NewRgbaIconFromRGBA([]byte{}, 65536, 65536)
	if err == nil {
		t.Fatal("expected overflow dimensions to be refused")
	}
	dimErr, ok := err.(BadIconDimensionsVsPixelCount)
	if !ok {
		t.Fatalf("expected BadIconDimensionsVsPixelCount, got %T (%v)", err, err)
	}
	if dimErr.Width != 65536 || dimErr.Height != 65536 || dimErr.WidthXHeight != 4294967296 || dimErr.PixelCount != 0 {
		t.Fatalf("unexpected overflow error fields: %+v", dimErr)
	}
	want := "The specified dimensions (65536x65536) don't match the number of pixels supplied by the `rgba` argument (0). For those dimensions, the expected pixel count is 4294967296."
	if dimErr.Error() != want {
		t.Fatalf("overflow error text mismatch:\ngot =%q\nwant=%q", dimErr.Error(), want)
	}
}

func TestIconValidationAndLifecycle(t *testing.T) {
	if PixelSize != 4 {
		t.Fatalf("PixelSize = %d, want 4", PixelSize)
	}
	_, bad4 := NewRgbaIconFromRGBA([]byte{1, 2, 3}, 1, 1)
	if bad4 == nil || bad4.Error() != "The length of the `rgba` argument (3) isn't divisible by 4, making it impossible to interpret as 32bpp RGBA pixels." {
		t.Fatalf("bad4 = %v", bad4)
	}
	_, badDim := NewRgbaIconFromRGBA([]byte{1, 2, 3, 4}, 2, 2)
	if badDim == nil || badDim.Error() != "The specified dimensions (2x2) don't match the number of pixels supplied by the `rgba` argument (1). For those dimensions, the expected pixel count is 4." {
		t.Fatalf("badDim = %v", badDim)
	}
	osErr := BadIconOsError{Err: muda.NewWindowsOsError(5, "Access is denied.")}
	wantOS := `OS error when instantiating the icon: Os { code: 5, kind: PermissionDenied, message: "Access is denied." }`
	if osErr.Error() != wantOS || !errors.Is(osErr, osErr.Err) {
		t.Fatalf("osErr = %q, want %q", osErr.Error(), wantOS)
	}

	if _, err := NewNoIconFromRGBA([]byte{1, 2}, 1, 1); err == nil {
		t.Fatal("NewNoIconFromRGBA should reject bad byte count")
	}
	if _, err := NewNoIconFromRGBA([]byte{1, 2, 3, 4}, 1, 1); err != nil {
		t.Fatalf("NewNoIconFromRGBA valid failed: %v", err)
	}

	// Verify pixel copy isolation and ref-counted Close.
	fb := &fakeBackend{t: t}
	src := []byte{10, 20, 30, 40}
	icon, bad := IconFromRGBA(fb, src, 1, 1)
	if bad != nil {
		t.Fatalf("IconFromRGBA: %v", bad)
	}
	src[0] = 99
	gotRGBA, ok := icon.RGBA()
	if !ok || !slices.Equal(gotRGBA.RGBA, []byte{10, 20, 30, 40}) {
		t.Fatalf("RGBA copy not isolated: %v ok=%v", gotRGBA.RGBA, ok)
	}
	if icon.String() != "icon#1" || icon.Inner() == nil {
		t.Fatalf("icon string/inner mismatch: %s", icon.String())
	}
	cl := icon.Clone()
	icon.Close()
	icon.Close() // Double close on same owner must NOT release clone's count.
	if fb.liveIcons != 1 || len(fb.log) != 1 {
		t.Fatalf("icon closed prematurely while clone lives: live=%d log=%v", fb.liveIcons, fb.log)
	}
	if cl.String() != "icon#1" {
		t.Fatalf("clone should remain alive after first owner closed: %s", cl.String())
	}
	cl.Close()
	cl.Close() // Double close is a no-op.
	if fb.liveIcons != 0 || len(fb.doubleClose) != 0 {
		t.Fatalf("icon leak/double-close: live=%d double=%v", fb.liveIcons, fb.doubleClose)
	}
	if cl.String() != "<closed>" || cl.Inner() != nil {
		t.Fatalf("closed icon mismatch: %s", cl.String())
	}
	if !slices.Equal(fb.log, []string{"IconFromRGBA(1x1,len=4)->icon#1", "Icon.Close(icon#1)"}) {
		t.Fatalf("icon lifecycle log = %v", fb.log)
	}

	// Backend error propagates.
	fbErr := &fakeBackend{t: t, iconErr: osErr}
	if _, err := IconFromRGBA(fbErr, []byte{0, 0, 0, 0}, 1, 1); err == nil {
		t.Fatal("expected backend icon error")
	}
}

func TestBuilderTrayIconAndCallOrder(t *testing.T) {
	attrs := DefaultTrayIconAttributes()
	if !attrs.MenuOnLeftClick || !attrs.MenuOnRightClick || attrs.IconIsTemplate || attrs.Tooltip != nil || attrs.Title != nil || attrs.GUID != nil {
		t.Fatalf("unexpected default attrs: %+v", attrs)
	}
	if DefaultTrayIconBuilder().ID().String() != "" {
		t.Fatal("DefaultTrayIconBuilder should have empty ID")
	}

	fb := &fakeBackend{
		t:      t,
		rect:   Rect{Size: dpi.PhysicalSize{Width: 22, Height: 22}, Position: dpi.PhysicalPositionF64{X: 100.5, Y: 4}},
		rectOK: true,
	}
	icon1, bad := IconFromRGBA(fb, []byte{1, 2, 3, 4}, 1, 1)
	if bad != nil {
		t.Fatal(bad)
	}
	icon2, bad := IconFromRGBA(fb, []byte{5, 6, 7, 8}, 1, 1)
	if bad != nil {
		t.Fatal(bad)
	}
	menu1 := newFakeContextMenu(t, "m1")
	menu2 := newFakeContextMenu(t, "m2")

	builder := NewTrayIconBuilder().
		WithID(NewTrayIconId("main-tray")).
		WithMenu(menu1).
		WithIcon(icon1).
		WithTooltip("tip").
		WithTitle("title").
		WithTempDirPath("/tmp/tray").
		WithIconAsTemplate(true).
		WithMenuOnLeftClick(false).
		WithMenuOnRightClick(false).
		WithGUID(Uint128{Hi: 1, Lo: 2})
	if builder.ID().Value != "main-tray" {
		t.Fatalf("builder ID = %q", builder.ID().Value)
	}

	ti, err := builder.Build(fb)
	if err != nil {
		t.Fatal(err)
	}
	if ti.ID().Value != "main-tray" {
		t.Fatalf("tray ID = %q", ti.ID().Value)
	}

	// Verify every builder field reached the backend.
	var gotAttrs TrayIconAttributes
	if err := ti.WithPlatform(func(p PlatformTrayIcon) { gotAttrs = p.(*fakeTrayIcon).lastAttrs }); err != nil {
		t.Fatal(err)
	}
	if gotAttrs.Menu == nil || gotAttrs.Icon == nil || gotAttrs.Tooltip == nil || *gotAttrs.Tooltip != "tip" ||
		gotAttrs.Title == nil || *gotAttrs.Title != "title" || gotAttrs.TempDirPath == nil || *gotAttrs.TempDirPath != "/tmp/tray" ||
		!gotAttrs.IconIsTemplate || gotAttrs.MenuOnLeftClick || gotAttrs.MenuOnRightClick ||
		gotAttrs.GUID == nil || *gotAttrs.GUID != (Uint128{Hi: 1, Lo: 2}) {
		t.Fatalf("builder attrs not preserved: %+v", gotAttrs)
	}

	// Backend cloned menu1 and icon1, so closing caller owners keeps them alive.
	if menu1.shared.owners.Load() != 2 {
		t.Fatalf("expected menu1 owners=2 after Build, got %d", menu1.shared.owners.Load())
	}
	menu1.Close()
	icon1.Close()
	if menu1.shared.owners.Load() != 1 || menu1.shared.drops.Load() != 0 || fb.liveIcons != 2 {
		t.Fatalf("backend clone prematurely dropped: m1Owners=%d m1Drops=%d liveIcons=%d", menu1.shared.owners.Load(), menu1.shared.drops.Load(), fb.liveIcons)
	}

	// Replacing icon/menu closes previous backend clones cleanly down to 0 owners.
	if err := ti.SetIcon(&icon2); err != nil {
		t.Fatal(err)
	}
	if fb.liveIcons != 1 {
		t.Fatalf("expected icon1 closed on SetIcon replacement, liveIcons=%d", fb.liveIcons)
	}
	if err := ti.SetMenu(menu2); err != nil {
		t.Fatal(err)
	}
	if menu1.shared.owners.Load() != 0 || menu1.shared.drops.Load() != 1 {
		t.Fatalf("expected menu1 dropped on SetMenu replacement: owners=%d drops=%d", menu1.shared.owners.Load(), menu1.shared.drops.Load())
	}
	menu2.Close()
	if err := ti.SetTooltip(strPtr("updated")); err != nil {
		t.Fatal(err)
	}
	if err := ti.SetTitle(strPtr("new")); err != nil {
		t.Fatal(err)
	}
	if err := ti.SetVisible(false); err != nil {
		t.Fatal(err)
	}
	if err := ti.SetTempDirPath(strPtr("/var/tmp")); err != nil {
		t.Fatal(err)
	}
	if err := ti.SetIconAsTemplate(false); err != nil {
		t.Fatal(err)
	}
	if err := ti.SetIconWithAsTemplate(&icon2, true); err != nil {
		t.Fatal(err)
	}
	icon2.Close()
	if err := ti.SetShowMenuOnLeftClick(true); err != nil {
		t.Fatal(err)
	}
	if err := ti.SetShowMenuOnRightClick(false); err != nil {
		t.Fatal(err)
	}
	if err := ti.ShowMenu(); err != nil {
		t.Fatal(err)
	}
	gotRect, ok, err := ti.Rect()
	if err != nil || !ok || gotRect != fb.rect {
		t.Fatalf("Rect = (%+v, %v)", gotRect, ok)
	}

	// Clone keeps native tray (plus retained icon2 and menu2) alive until last owner closes.
	ti2 := ti.Clone()
	ti.Close()
	if ti.SetVisible(true) != ErrClosed {
		t.Fatal("closed handle should return ErrClosed")
	}
	if ti.ID().Value != "main-tray" {
		t.Fatal("ID must stay readable after Close")
	}
	if fb.liveTrays != 1 || fb.liveIcons != 1 || menu2.shared.owners.Load() != 1 {
		t.Fatalf("tray/assets closed prematurely while clone lives: trays=%d icons=%d m2=%d", fb.liveTrays, fb.liveIcons, menu2.shared.owners.Load())
	}
	ti2.Close()
	ti2.Close()

	if fb.liveTrays != 0 || fb.liveIcons != 0 || menu2.shared.owners.Load() != 0 || menu2.shared.drops.Load() != 1 || len(fb.doubleClose) != 0 {
		t.Fatalf("leak/double-close after final Close: trays=%d icons=%d m2=%d drops=%d double=%v",
			fb.liveTrays, fb.liveIcons, menu2.shared.owners.Load(), menu2.shared.drops.Load(), fb.doubleClose)
	}

	wantOrder := []string{
		"IconFromRGBA(1x1,len=4)->icon#1",
		"IconFromRGBA(1x1,len=4)->icon#2",
		"NewTrayIcon(id=main-tray,left=false,right=false,tmpl=true)->tray#1",
		"SetIcon(tray#1,icon#2)",
		"Icon.Close(icon#1)",
		"SetMenu(tray#1,menu)",
		"SetTooltip(tray#1,updated)",
		"SetTitle(tray#1,new)",
		"SetVisible(tray#1,false)",
		"SetTempDirPath(tray#1,/var/tmp)",
		"SetIconAsTemplate(tray#1,false)",
		"SetIconWithAsTemplate(tray#1,icon#2,true)",
		"SetShowMenuOnLeftClick(tray#1,true)",
		"SetShowMenuOnRightClick(tray#1,false)",
		"ShowMenu(tray#1)",
		"Rect(tray#1)",
		"Icon.Close(icon#2)",
		"TrayIcon.Close(tray#1)",
	}
	if !slices.Equal(fb.log, wantOrder) {
		t.Fatalf("call order mismatch:\ngot =%v\nwant=%v", fb.log, wantOrder)
	}

	if _, err := NewTrayIcon(nil, DefaultTrayIconAttributes()); err == nil {
		t.Fatal("nil backend should return error")
	}
}

func TestBuilderClosedHandlesAndNilBackendReturn(t *testing.T) {
	fb := &fakeBackend{t: t}
	ic, bad := IconFromRGBA(fb, []byte{1, 2, 3, 4}, 1, 1)
	if bad != nil {
		t.Fatal(bad)
	}
	ic.Close()
	if _, err := NewTrayIconBuilder().WithIcon(ic).Build(fb); err == nil {
		t.Fatal("Build must refuse closed icon")
	}

	menu := newFakeContextMenu(t, "closed-menu")
	menu.Close()
	if _, err := NewTrayIconBuilder().WithMenu(menu).Build(fb); err == nil {
		t.Fatal("Build must refuse closed menu")
	}

	fbNil := &fakeBackend{t: t, returnNil: true}
	if _, err := NewTrayIcon(fbNil, DefaultTrayIconAttributes()); err == nil {
		t.Fatal("NewTrayIcon must return error when backend returns (nil, nil)")
	}
}

func TestClosedHandleAllMethods(t *testing.T) {
	fb := &fakeBackend{t: t}
	ti, err := NewTrayIcon(fb, DefaultTrayIconAttributes())
	if err != nil {
		t.Fatal(err)
	}
	ti.Close()

	for name, err := range map[string]error{
		"SetIcon":                 ti.SetIcon(nil),
		"SetMenu":                 ti.SetMenu(nil),
		"SetTooltip":              ti.SetTooltip(nil),
		"SetTitle":                ti.SetTitle(nil),
		"SetVisible":              ti.SetVisible(true),
		"SetTempDirPath":          ti.SetTempDirPath(nil),
		"SetIconAsTemplate":       ti.SetIconAsTemplate(true),
		"SetIconWithAsTemplate":   ti.SetIconWithAsTemplate(nil, true),
		"SetShowMenuOnLeftClick":  ti.SetShowMenuOnLeftClick(false),
		"SetShowMenuOnRightClick": ti.SetShowMenuOnRightClick(false),
		"ShowMenu":                ti.ShowMenu(),
		"WithPlatform":            ti.WithPlatform(func(PlatformTrayIcon) { t.Fatal("called on closed tray") }),
		"WithPlatformMut":         ti.WithPlatformMut(func(PlatformTrayIcon) { t.Fatal("called on closed tray") }),
	} {
		if err != ErrClosed {
			t.Errorf("%s on closed tray = %v, want ErrClosed", name, err)
		}
	}
	if _, ok, err := ti.Rect(); ok || err != ErrClosed {
		t.Fatalf("Rect on a closed tray = %t, %v", ok, err)
	}
	var nilTray *TrayIcon
	if nilTray.WithPlatform(func(PlatformTrayIcon) {}) != ErrClosed || nilTray.WithPlatformMut(func(PlatformTrayIcon) {}) != ErrClosed {
		t.Fatal("nil TrayIcon WithPlatform/WithPlatformMut must return ErrClosed")
	}
	if nilTray.Clone() != nil || nilTray.ID().Value != "" {
		t.Fatal("nil TrayIcon Clone/ID mismatch")
	}
	nilTray.Close()
}

// boundTray is a platform tray icon of one thread.
type boundTray struct {
	*fakeTrayIcon
	err error
}

func (b *boundTray) CheckThread() error { return b.err }

type boundBackend struct {
	*fakeBackend
	tray *boundTray
}

func (b *boundBackend) NewTrayIcon(id TrayIconId, attrs TrayIconAttributes) (PlatformTrayIcon, error) {
	tray, err := b.fakeBackend.NewTrayIcon(id, attrs)
	if err != nil {
		return nil, err
	}
	b.tray = &boundTray{fakeTrayIcon: tray.(*fakeTrayIcon)}
	return b.tray, nil
}

// TestThreadChecker: every call but Close asks first, and is refused without a trace.
func TestThreadChecker(t *testing.T) {
	b := &boundBackend{fakeBackend: &fakeBackend{t: t}}
	ti, err := NewTrayIcon(b, DefaultTrayIconAttributes())
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]func() error{
		"SetIcon":                 func() error { return ti.SetIcon(nil) },
		"SetMenu":                 func() error { return ti.SetMenu(nil) },
		"SetTooltip":              func() error { return ti.SetTooltip(nil) },
		"SetTitle":                func() error { return ti.SetTitle(nil) },
		"SetVisible":              func() error { return ti.SetVisible(false) },
		"SetTempDirPath":          func() error { return ti.SetTempDirPath(nil) },
		"SetIconAsTemplate":       func() error { return ti.SetIconAsTemplate(true) },
		"SetIconWithAsTemplate":   func() error { return ti.SetIconWithAsTemplate(nil, true) },
		"SetShowMenuOnLeftClick":  func() error { return ti.SetShowMenuOnLeftClick(true) },
		"SetShowMenuOnRightClick": func() error { return ti.SetShowMenuOnRightClick(true) },
		"ShowMenu":                ti.ShowMenu,
		"Rect":                    func() error { _, _, err := ti.Rect(); return err },
		"WithPlatform":            func() error { return ti.WithPlatform(func(PlatformTrayIcon) {}) },
		"WithPlatformMut":         func() error { return ti.WithPlatformMut(func(PlatformTrayIcon) {}) },
	}
	before := len(b.log)
	b.tray.err = ErrNotMainThread
	for name, call := range calls {
		if err := call(); err != ErrNotMainThread {
			t.Errorf("%s = %v", name, err)
		}
	}
	if len(b.log) != before {
		t.Errorf("calls: %q", b.log[before:])
	}
	b.tray.err = nil
	for name, call := range calls {
		if err := call(); err != nil {
			t.Errorf("%s = %v", name, err)
		}
	}
	b.tray.err = ErrNotMainThread
	ti.Close()
	if !b.tray.closed {
		t.Error("Close was refused")
	}
}

// TestSetMenuError: SetMenu passes on the error of the platform.
func TestSetMenuError(t *testing.T) {
	fb := &fakeBackend{t: t}
	ti, err := NewTrayIcon(fb, DefaultTrayIconAttributes())
	if err != nil {
		t.Fatal(err)
	}
	fb.setErr = muda.ErrBusy
	if err := ti.SetMenu(nil); err != muda.ErrBusy {
		t.Errorf("error %v", err)
	}
	ti.Close()
}

func TestBorrowRulesAndReentrancy(t *testing.T) {
	var ti *TrayIcon
	var showMenuErrors []error
	var rectErr error
	fb := &fakeBackend{t: t}
	fb.onShowMenu = func(*fakeTrayIcon) {
		// Shared borrow can nest inside ShowMenu.
		if err := ti.WithPlatform(func(PlatformTrayIcon) {}); err != nil {
			showMenuErrors = append(showMenuErrors, fmt.Errorf("nested WithPlatform: %w", err))
		}
		// Mutable borrow and setters MUST return ErrBusy and never reach PlatformTrayIcon.
		showMenuErrors = append(showMenuErrors, ti.SetMenu(nil))
		showMenuErrors = append(showMenuErrors, ti.WithPlatformMut(func(PlatformTrayIcon) { t.Fatal("WithPlatformMut ran during ShowMenu") }))
	}
	fb.onRect = func(*fakeTrayIcon) {
		rectErr = ti.SetTitle(strPtr("blocked"))
	}
	var err error
	ti, err = NewTrayIcon(fb, DefaultTrayIconAttributes())
	if err != nil {
		t.Fatal(err)
	}
	if err := ti.ShowMenu(); err != nil {
		t.Fatal(err)
	}
	if len(showMenuErrors) != 2 || showMenuErrors[0] != ErrBusy || showMenuErrors[1] != ErrBusy {
		t.Fatalf("ShowMenu reentrancy errors = %v, want [ErrBusy ErrBusy]", showMenuErrors)
	}
	if _, _, err := ti.Rect(); err != nil {
		t.Fatal(err)
	}
	if rectErr != ErrBusy {
		t.Fatalf("Rect reentrancy SetTitle err = %v, want ErrBusy", rectErr)
	}
	// Inside WithPlatformMut, both WithPlatform and WithPlatformMut return ErrBusy.
	if err := ti.WithPlatformMut(func(PlatformTrayIcon) {
		if e := ti.WithPlatform(func(PlatformTrayIcon) { t.Fatal("WithPlatform ran during WithPlatformMut") }); e != ErrBusy {
			t.Errorf("WithPlatform during WithPlatformMut = %v, want ErrBusy", e)
		}
		if e := ti.ShowMenu(); e != ErrBusy {
			t.Errorf("ShowMenu during WithPlatformMut = %v, want ErrBusy", e)
		}
		if e := ti.SetTitle(strPtr("nested")); e != ErrBusy {
			t.Errorf("SetTitle during WithPlatformMut = %v, want ErrBusy", e)
		}
	}); err != nil {
		t.Fatal(err)
	}
	// After borrows end, setters succeed again.
	if err := ti.SetTitle(strPtr("after")); err != nil {
		t.Fatalf("SetTitle after borrows = %v", err)
	}
	for _, entry := range fb.log {
		if strings.Contains(entry, "SetMenu(") || strings.Contains(entry, "blocked") || strings.Contains(entry, "nested") {
			t.Fatalf("blocked reentrant setter reached PlatformTrayIcon: %v", fb.log)
		}
	}
	ti.Close()
}

func TestCloseInsideShowMenuAndEventHandler(t *testing.T) {
	// 1. Last owner closed during ShowMenu waits until ShowMenu returns.
	fb := &fakeBackend{t: t}
	var ti *TrayIcon
	var closedDuringShow bool
	fb.onShowMenu = func(pt *fakeTrayIcon) {
		ti.Close()
		closedDuringShow = pt.closed
	}
	var err error
	ti, err = NewTrayIcon(fb, DefaultTrayIconAttributes())
	if err != nil {
		t.Fatal(err)
	}
	if err := ti.ShowMenu(); err != nil {
		t.Fatal(err)
	}
	if closedDuringShow {
		t.Fatal("PlatformTrayIcon.Close must wait until ShowMenu returns")
	}
	if fb.liveTrays != 0 {
		t.Fatalf("expected tray closed after ShowMenu returned, liveTrays=%d", fb.liveTrays)
	}

	// 2. Last owner closed inside event handler closes synchronously before handler returns.
	fb2 := &fakeBackend{t: t}
	ti2, err := NewTrayIconWithID(fb2, NewTrayIconId("evt-close"), DefaultTrayIconAttributes())
	if err != nil {
		t.Fatal(err)
	}
	hub := newEventHub()
	var liveBefore, liveInside int
	var errAfterClose error
	hub.setHandler(func(TrayIconEvent) {
		liveBefore = fb2.liveTrays
		ti2.Close()
		liveInside = fb2.liveTrays
		errAfterClose = ti2.SetVisible(false)
	})
	hub.send(TrayIconEvent{Kind: TrayIconEventClick, Id: ti2.ID()})
	if liveBefore != 1 || liveInside != 0 || errAfterClose != ErrClosed {
		t.Fatalf("handler close mismatch: before=%d inside=%d after=%v", liveBefore, liveInside, errAfterClose)
	}
	if len(fb2.doubleClose) != 0 {
		t.Fatalf("double closes recorded: %v", fb2.doubleClose)
	}

	// 3. Closing a clone while another owner lives keeps PlatformTrayIcon alive.
	fb3 := &fakeBackend{t: t}
	ti3, err := NewTrayIcon(fb3, DefaultTrayIconAttributes())
	if err != nil {
		t.Fatal(err)
	}
	clone3 := ti3.Clone()
	clone3.Close()
	if fb3.liveTrays != 1 {
		t.Fatalf("tray closed while original owner still lives: liveTrays=%d", fb3.liveTrays)
	}
	ti3.Close()
	if fb3.liveTrays != 0 || len(fb3.doubleClose) != 0 {
		t.Fatalf("tray leak/double-close: live=%d double=%v", fb3.liveTrays, fb3.doubleClose)
	}
}

func TestTrayIconEventJSONAndRoundTrip(t *testing.T) {
	// Exact upstream tests::it_serializes check (parsed JSON equality handles 0 vs 0.0).
	evClick := TrayIconEvent{
		Kind:        TrayIconEventClick,
		Id:          NewTrayIconId("id"),
		Position:    dpi.PhysicalPositionF64{},
		Rect:        DefaultRect(),
		Button:      MouseButtonLeft,
		ButtonState: MouseButtonStateDown,
	}
	gotRaw, err := json.Marshal(evClick)
	if err != nil {
		t.Fatal(err)
	}
	var gotMap, wantMap any
	if err := json.Unmarshal(gotRaw, &gotMap); err != nil {
		t.Fatal(err)
	}
	wantJSON := `{"type":"Click","button":"Left","buttonState":"Down","id":"id","position":{"x":0.0,"y":0.0},"rect":{"size":{"width":0,"height":0},"position":{"x":0.0,"y":0.0}}}`
	if err := json.Unmarshal([]byte(wantJSON), &wantMap); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotMap, wantMap) {
		t.Fatalf("Click JSON mismatch:\ngot =%s\nwant=%s", gotRaw, wantJSON)
	}

	// All 5 variants round-trip and preserve ID().
	all := []TrayIconEvent{
		evClick,
		{
			Kind:     TrayIconEventDoubleClick,
			Id:       NewTrayIconId("dc"),
			Position: dpi.PhysicalPositionF64{X: 12.25, Y: 34.5},
			Rect:     Rect{Size: dpi.PhysicalSize{Width: 18, Height: 20}, Position: dpi.PhysicalPositionF64{X: 10, Y: 2}},
			Button:   MouseButtonRight,
		},
		{Kind: TrayIconEventEnter, Id: NewTrayIconId("en"), Position: dpi.PhysicalPositionF64{X: 1, Y: 2}, Rect: DefaultRect()},
		{Kind: TrayIconEventMove, Id: NewTrayIconId("mv"), Position: dpi.PhysicalPositionF64{X: 3, Y: 4}, Rect: DefaultRect()},
		{Kind: TrayIconEventLeave, Id: NewTrayIconId("lv"), Position: dpi.PhysicalPositionF64{X: 5, Y: 6}, Rect: DefaultRect()},
	}
	for _, ev := range all {
		b, err := json.Marshal(ev)
		if err != nil {
			t.Fatalf("marshal %s: %v", ev.Kind, err)
		}
		var dec TrayIconEvent
		if err := json.Unmarshal(b, &dec); err != nil {
			t.Fatalf("unmarshal %s: %v (%s)", ev.Kind, err, b)
		}
		if dec != ev || dec.ID() != ev.Id {
			t.Fatalf("round-trip %s mismatch: got %+v want %+v", ev.Kind, dec, ev)
		}
		// Ensure DoubleClick has no buttonState; Enter/Move/Leave have no button or buttonState.
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if ev.Kind == TrayIconEventDoubleClick {
			if _, has := m["buttonState"]; has {
				t.Fatalf("DoubleClick must not serialize buttonState: %s", b)
			}
		}
		if ev.Kind == TrayIconEventEnter || ev.Kind == TrayIconEventMove || ev.Kind == TrayIconEventLeave {
			if _, has := m["button"]; has {
				t.Fatalf("%s must not serialize button: %s", ev.Kind, b)
			}
			if _, has := m["buttonState"]; has {
				t.Fatalf("%s must not serialize buttonState: %s", ev.Kind, b)
			}
		}
	}

	// Reject unknown/missing fields.
	for _, bad := range []string{
		`{}`,
		`{"type":"Click","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}},"button":"Left"}`,
		`{"type":"Click","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}},"button":"Bad","buttonState":"Up"}`,
		`{"type":"DoubleClick","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}}}`,
		`{"type":"Unknown","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}}}`,
	} {
		var ev TrayIconEvent
		if err := json.Unmarshal([]byte(bad), &ev); err == nil {
			t.Errorf("expected unmarshal error for %s", bad)
		}
	}
}

func TestEventHubOnceCellSemantics(t *testing.T) {
	ev := func(id string) TrayIconEvent {
		return TrayIconEvent{Kind: TrayIconEventEnter, Id: NewTrayIconId(id)}
	}

	// 1. Set once, set again (ignored), set from inside handler (ignored, no deadlock), FIFO order.
	h1 := newEventHub()
	var seen []string
	var seenSecond []string
	h1.setHandler(func(e TrayIconEvent) {
		seen = append(seen, e.ID().Value)
		// Calling setHandler inside the handler must not deadlock and must be ignored.
		h1.setHandler(func(e2 TrayIconEvent) { seenSecond = append(seenSecond, e2.ID().Value) })
	})
	h1.setHandler(func(e TrayIconEvent) { seenSecond = append(seenSecond, e.ID().Value) })
	h1.send(ev("a"))
	h1.send(ev("b"))
	h1.send(ev("c"))
	if !slices.Equal(seen, []string{"a", "b", "c"}) || len(seenSecond) != 0 || h1.receiver().Len() != 0 {
		t.Fatalf("seen=%v seenSecond=%v qlen=%d", seen, seenSecond, h1.receiver().Len())
	}

	// 2. Events without a handler lock the slot to channel mode; later setHandler is ignored.
	h2 := newEventHub()
	h2.send(ev("1"))
	var late []string
	h2.setHandler(func(e TrayIconEvent) { late = append(late, e.ID().Value) })
	h2.send(ev("2"))
	if len(late) != 0 || h2.receiver().Len() != 2 {
		t.Fatalf("late=%v qlen=%d", late, h2.receiver().Len())
	}
	e1 := h2.receiver().Recv()
	<-h2.receiver().Ready()
	e2, ok := h2.receiver().TryRecv()
	if !ok || e1.ID().Value != "1" || e2.ID().Value != "2" {
		t.Fatalf("fifo mismatch: %+v %+v ok=%v", e1, e2, ok)
	}
	if _, ok := h2.receiver().TryRecv(); ok {
		t.Fatal("expected empty receiver")
	}

	// 3. First call with nil locks channel mode permanently.
	h3 := newEventHub()
	h3.setHandler(nil)
	var afterNil []string
	h3.setHandler(func(e TrayIconEvent) { afterNil = append(afterNil, e.ID().Value) })
	h3.send(ev("x"))
	if len(afterNil) != 0 || h3.receiver().Len() != 1 {
		t.Fatalf("afterNil=%v qlen=%d", afterNil, h3.receiver().Len())
	}
}

func TestGlobalEventHandlerAndReceiver(t *testing.T) {
	// Exercise process-wide TrayIconEventReceiver, SetTrayIconEventHandler, and SendTrayIconEvent.
	// Send first without a handler so the global OnceCell settles on the channel without affecting order.
	SendTrayIconEvent(TrayIconEvent{Kind: TrayIconEventMove, Id: NewTrayIconId("g1")})
	var lateCalled bool
	SetTrayIconEventHandler(func(TrayIconEvent) { lateCalled = true })
	SendTrayIconEvent(TrayIconEvent{Kind: TrayIconEventLeave, Id: NewTrayIconId("g2")})
	if lateCalled {
		t.Fatal("late global handler must not run after event already locked channel mode")
	}
	r := TrayIconEventReceiver()
	e1, ok1 := r.TryRecv()
	e2, ok2 := r.TryRecv()
	if !ok1 || !ok2 || e1.ID().Value != "g1" || e2.ID().Value != "g2" {
		t.Fatalf("global FIFO mismatch: (%+v,%v) (%+v,%v)", e1, ok1, e2, ok2)
	}
}

func TestVariantDuplicates(t *testing.T) {
	const fields = `"id":"i","position":[1,2],"rect":[[3,4],[5,6]],"button":"Left","button":"Right"`
	var event TrayIconEvent
	if err := event.UnmarshalJSON([]byte(`{"type":"Enter",` + fields + `}`)); err != nil {
		t.Fatal(err)
	}
	if err := event.UnmarshalJSON([]byte(`{"type":"DoubleClick",` + fields + `}`)); err == nil {
		t.Fatal("duplicate button")
	}
}
