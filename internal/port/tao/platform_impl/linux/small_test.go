// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package linux

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/linux/x11"
)

// --- device.go tests ---

type fakeDeviceSys struct {
	openXlibErr error
	openXIErr   error
	display     x11.Display
	selectErr   error
	events      []RawXEvent
	filterFn    func(RawXEvent, uint64) bool
	getDataFn   func(*RawXEvent) bool

	closed      []x11.Display
	freedCount  int
	selected    bool
	selectDevID int32
	selectMask  uint32
	idx         int
}

func (f *fakeDeviceSys) OpenXlib() error                       { return f.openXlibErr }
func (f *fakeDeviceSys) OpenXInput2() error                    { return f.openXIErr }
func (f *fakeDeviceSys) XOpenDisplay(string) x11.Display       { return f.display }
func (f *fakeDeviceSys) XCloseDisplay(d x11.Display)           { f.closed = append(f.closed, d) }
func (f *fakeDeviceSys) XDefaultRootWindow(x11.Display) uint64 { return 0x10 }
func (f *fakeDeviceSys) XISelectEvents(_ x11.Display, _ uint64, devID int32, mask uint32) error {
	f.selected = true
	f.selectDevID = devID
	f.selectMask = mask
	return f.selectErr
}
func (f *fakeDeviceSys) XNextEvent(x11.Display) (RawXEvent, bool) {
	if f.idx >= len(f.events) {
		return RawXEvent{}, false
	}
	ev := f.events[f.idx]
	f.idx++
	return ev, true
}
func (f *fakeDeviceSys) XFilterEvent(ev RawXEvent, w uint64) bool {
	if f.filterFn != nil {
		return f.filterFn(ev, w)
	}
	return false
}
func (f *fakeDeviceSys) XGetEventData(_ x11.Display, ev *RawXEvent) bool {
	if f.getDataFn != nil {
		return f.getDataFn(ev)
	}
	return true
}
func (f *fakeDeviceSys) XFreeEventData(x11.Display, *RawXEvent) { f.freedCount++ }

func TestDeviceSpawnMissingLibsAndDisplay(t *testing.T) {
	if _, err := SpawnDeviceThread(nil, func(tao.DeviceEvent) bool { return true }); err == nil {
		t.Fatal("nil sys must error")
	}
	if _, err := SpawnDeviceThread(&fakeDeviceSys{}, nil); err == nil {
		t.Fatal("nil send must error")
	}
	if _, err := SpawnDeviceThread(&fakeDeviceSys{openXlibErr: &x11.OpenError{Library: "libX11.so.6"}}, func(tao.DeviceEvent) bool { return true }); err == nil || !strings.Contains(err.Error(), "libX11.so.6") {
		t.Fatalf("missing xlib err = %v", err)
	}
	if _, err := SpawnDeviceThread(&fakeDeviceSys{openXIErr: &x11.OpenError{Library: "libXi.so.6"}}, func(tao.DeviceEvent) bool { return true }); err == nil || !strings.Contains(err.Error(), "libXi.so.6") {
		t.Fatalf("missing xi err = %v", err)
	}
	if _, err := SpawnDeviceThread(&fakeDeviceSys{display: 0}, func(tao.DeviceEvent) bool { return true }); !errors.Is(err, ErrXOpenDisplayFailed) {
		t.Fatalf("null display err = %v", err)
	}
	selFail := &fakeDeviceSys{display: 0xAA, selectErr: errors.New("bad mask")}
	if _, err := SpawnDeviceThread(selFail, func(tao.DeviceEvent) bool { return true }); err == nil {
		t.Fatal("XISelectEvents failure must error")
	}
	if !reflect.DeepEqual(selFail.closed, []x11.Display{0xAA}) {
		t.Fatalf("display not closed on XISelectEvents error: %v", selFail.closed)
	}
}

func TestDeviceLoopFilterEventsAndCleanup(t *testing.T) {
	f := &fakeDeviceSys{
		display: 0xBEEF,
		events: []RawXEvent{
			{Type: x11.GenericEvent, Window: 1, EvType: x11.XIRawKeyPress, Detail: 38},   // filtered out
			{Type: 2, Window: 2, EvType: x11.XIRawKeyPress, Detail: 38},                  // non-GenericEvent
			{Type: x11.GenericEvent, Window: 3, EvType: x11.XIRawKeyPress, Detail: 38},   // KeyA pressed
			{Type: x11.GenericEvent, Window: 4, EvType: 99, Detail: 38},                  // unknown evtype
			{Type: x11.GenericEvent, Window: 5, EvType: x11.XIRawKeyRelease, Detail: 38}, // KeyA released, send returns false -> stop
			{Type: x11.GenericEvent, Window: 6, EvType: x11.XIRawKeyPress, Detail: 39},   // must not run
		},
		filterFn: func(_ RawXEvent, w uint64) bool { return w == 1 },
	}
	var got []tao.RawKeyEvent
	done, err := SpawnDeviceThread(f, func(ev tao.DeviceEvent) bool {
		k := ev.(tao.DeviceEventKey).Event
		got = append(got, k)
		return k.State != tao.ElementStateReleased
	})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if !f.selected || f.selectDevID != x11.XIAllMasterDevices || f.selectMask != (x11.XIRawKeyPressMask|x11.XIRawKeyReleaseMask) {
		t.Fatalf("bad XISelectEvents args: selected=%v dev=%d mask=%#x", f.selected, f.selectDevID, f.selectMask)
	}
	want := []tao.RawKeyEvent{
		{PhysicalKey: KeyCodeFromScancode(38), State: tao.ElementStatePressed},
		{PhysicalKey: KeyCodeFromScancode(38), State: tao.ElementStateReleased},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got events %+v want %+v", got, want)
	}
	if f.freedCount != 3 {
		t.Fatalf("XFreeEventData count = %d want 3", f.freedCount)
	}
	if !reflect.DeepEqual(f.closed, []x11.Display{0xBEEF}) {
		t.Fatalf("XCloseDisplay calls = %v want [0xBEEF]", f.closed)
	}
}

// --- monitor.go tests ---

type fakeMon struct {
	ptr   uintptr
	model string
	has   bool
	geom  GdkRectangle
	scale float64
}

type fakeDispSys struct {
	onUnref  func(uintptr)
	refs     int
	display  uintptr
	primary  uintptr
	mons     []fakeMon
	retained map[uintptr]fakeMon
}

func (d *fakeDispSys) GdkDisplayGetDefault() uintptr { return d.display }
func (d *fakeDispSys) GdkDisplayGetNMonitors(disp uintptr) int32 {
	if disp == 0 {
		return 0
	}
	return int32(len(d.mons))
}
func (d *fakeDispSys) GdkDisplayGetMonitor(disp uintptr, idx int32) uintptr {
	if disp == 0 || idx < 0 || int(idx) >= len(d.mons) {
		return 0
	}
	return d.mons[idx].ptr
}
func (d *fakeDispSys) GdkDisplayGetPrimaryMonitor(disp uintptr) uintptr {
	if disp == 0 {
		return 0
	}
	return d.primary
}
func (d *fakeDispSys) GdkDisplayGetMonitorAtPoint(disp uintptr, x, y int32) uintptr {
	if disp == 0 {
		return 0
	}
	var best uintptr
	var distance int64
	for _, m := range d.mons {
		g := m.geom
		dx := max(int64(g.X)-int64(x), int64(x)-int64(g.X+g.Width)+1, 0)
		dy := max(int64(g.Y)-int64(y), int64(y)-int64(g.Y+g.Height)+1, 0)
		if best == 0 || dx+dy < distance {
			best = m.ptr
			distance = dx + dy
		}
	}
	return best
}
func (d *fakeDispSys) GdkMonitorGetModel(ptr uintptr) (string, bool) {
	if m, ok := d.retained[ptr]; ok {
		return m.model, m.has
	}
	for _, m := range d.mons {
		if m.ptr == ptr {
			return m.model, m.has
		}
	}
	return "", false
}
func (d *fakeDispSys) GdkMonitorGetGeometry(ptr uintptr) GdkRectangle {
	for _, m := range d.mons {
		if m.ptr == ptr {
			return m.geom
		}
	}
	return GdkRectangle{}
}
func (d *fakeDispSys) GdkMonitorGetScaleFactor(ptr uintptr) float64 {
	for _, m := range d.mons {
		if m.ptr == ptr {
			return m.scale
		}
	}
	return 1.0
}

func TestMonitorsMultiFractionalAndOutsidePoint(t *testing.T) {
	ds := &fakeDispSys{
		display: 0xD1,
		primary: 0, // absent primary monitor
		mons: []fakeMon{
			{ptr: 0x100, model: "PrimaryLess-1", has: true, geom: GdkRectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, scale: 1.5},
			{ptr: 0x200, model: "", has: false, geom: GdkRectangle{X: 1920, Y: -200, Width: 2560, Height: 1440}, scale: 1.25},
		},
	}

	if _, err := NewMonitorHandle(ds, 0, 0); !errors.Is(err, ErrNoDisplay) {
		t.Fatalf("no display err = %v", err)
	}
	if _, err := NewMonitorHandle(ds, 0xD1, -1); !errors.Is(err, ErrMonitorNotFound) {
		t.Fatalf("negative index err = %v", err)
	}
	if _, err := NewMonitorHandle(ds, 0xD1, 5); !errors.Is(err, ErrMonitorNotFound) {
		t.Fatalf("oob index err = %v", err)
	}
	if PrimaryMonitor(ds, 0xD1) != nil {
		t.Fatal("expected nil when primary monitor is absent")
	}

	all := AvailableMonitors(ds, 0xD1)
	for _, m := range all {
		defer m.Close()
	}
	if len(all) != 2 {
		t.Fatalf("len(AvailableMonitors) = %d want 2", len(all))
	}
	// Fractional scale 1.5: 1920x1080 -> 2880x1620
	if got := all[0].Size(); got != (dpi.PhysicalSize{Width: 2880, Height: 1620}) {
		t.Fatalf("mon0 size = %+v", got)
	}
	if got := all[0].Position(); got != (dpi.PhysicalPosition{X: 0, Y: 0}) {
		t.Fatalf("mon0 pos = %+v", got)
	}
	// Fractional scale 1.25: 2560x1440 -> 3200x1800, pos (1920,-200) -> (2400,-250)
	if got := all[1].Size(); got != (dpi.PhysicalSize{Width: 3200, Height: 1800}) {
		t.Fatalf("mon1 size = %+v", got)
	}
	if got := all[1].Position(); got != (dpi.PhysicalPosition{X: 2400, Y: -250}) {
		t.Fatalf("mon1 pos = %+v", got)
	}
	if name, ok := all[0].Name(); !ok || name != "PrimaryLess-1" {
		t.Fatalf("mon0 name = %q, %v", name, ok)
	}
	if _, ok := all[1].Name(); ok {
		t.Fatal("mon1 should have no name")
	}
	if all[0].Equal(all[1]) || all[0].Compare(all[1]) != -1 || all[1].Compare(all[0]) != 1 {
		t.Fatal("Equal/Compare mismatch")
	}
	if len(all[0].VideoModes()) != 0 {
		t.Fatal("VideoModes must be empty on Linux")
	}

	// FromPoint hits monitor 1 and selects the nearest outside all monitors.
	h := FromPoint(ds, 0xD1, 2000, 100)
	defer h.Close()
	if h == nil || h.Ptr() != 0x200 {
		t.Fatalf("FromPoint inside mon1 = %v", h)
	}
	h = FromPoint(ds, 0xD1, -500, -500)
	defer h.Close()
	if h == nil || h.Ptr() != 0x100 {
		t.Fatalf("FromPoint outside all monitors = %v", h)
	}

	// VideoMode methods return ErrVideoModeUnsupported instead of panicking.
	var vm VideoMode
	if _, err := vm.Size(); !errors.Is(err, ErrVideoModeUnsupported) {
		t.Fatal(err)
	}
	if _, err := vm.BitDepth(); !errors.Is(err, ErrVideoModeUnsupported) {
		t.Fatal(err)
	}
	if _, err := vm.RefreshRate(); !errors.Is(err, ErrVideoModeUnsupported) {
		t.Fatal(err)
	}
	if _, err := vm.Monitor(); !errors.Is(err, ErrVideoModeUnsupported) {
		t.Fatal(err)
	}
}

// --- util.go tests ---

type fakeUtilSys struct {
	display uintptr
	seat    uintptr
	pointer uintptr
	scale   float64
	hasGrp  bool
	x, y    float64
}

func (u *fakeUtilSys) GdkDisplayGetDefault() uintptr                         { return u.display }
func (u *fakeUtilSys) GdkDisplayGetDefaultSeat(uintptr) uintptr              { return u.seat }
func (u *fakeUtilSys) GdkSeatGetPointer(uintptr) uintptr                     { return u.pointer }
func (u *fakeUtilSys) GdkDeviceGetPositionDouble(uintptr) (float64, float64) { return u.x, u.y }
func (u *fakeUtilSys) GdkDisplayDefaultGroupScaleFactor(uintptr) (float64, bool) {
	return u.scale, u.hasGrp
}

type fakeWinUtil struct {
	refs  int
	scale float64
	geom  GDKGeometry
	mask  GDKWindowHints
	log   []string
}

func (w *fakeWinUtil) ScaleFactor() float64 { return w.scale }
func (w *fakeWinUtil) SetGeometryHints(g GDKGeometry, m GDKWindowHints) {
	w.geom, w.mask = g, m
	w.log = append(w.log, "hints")
}
func (w *fakeWinUtil) SetResizable(r bool) {
	if r {
		w.log = append(w.log, "resizable:true")
	} else {
		w.log = append(w.log, "resizable:false")
	}
}
func (w *fakeWinUtil) Maximize() { w.log = append(w.log, "maximize") }

func TestUtilCursorConstraintsAndMaximize(t *testing.T) {
	// Wayland returns (0, 0) without querying GDK.
	pos, err := CursorPosition(true, nil)
	if err != nil || pos != (dpi.PhysicalPositionF64{X: 0, Y: 0}) {
		t.Fatalf("wayland cursor = %+v, %v", pos, err)
	}
	// X11 with missing display/seat/pointer/group returns error.
	if _, err := CursorPosition(false, &fakeUtilSys{}); !errors.Is(err, ErrCursorUnavailable) {
		t.Fatalf("no display err = %v", err)
	}
	if _, err := CursorPosition(false, &fakeUtilSys{display: 1, seat: 0}); !errors.Is(err, ErrCursorUnavailable) {
		t.Fatalf("no seat err = %v", err)
	}
	if _, err := CursorPosition(false, &fakeUtilSys{display: 1, seat: 2, pointer: 0}); !errors.Is(err, ErrCursorUnavailable) {
		t.Fatalf("no pointer err = %v", err)
	}
	if _, err := CursorPosition(false, &fakeUtilSys{display: 1, seat: 2, pointer: 3, hasGrp: false}); !errors.Is(err, ErrCursorUnavailable) {
		t.Fatalf("no group err = %v", err)
	}
	pos, err = CursorPosition(false, &fakeUtilSys{display: 1, seat: 2, pointer: 3, scale: 1.5, hasGrp: true, x: 100, y: 200})
	if err != nil || pos != (dpi.PhysicalPositionF64{X: 150, Y: 300}) {
		t.Fatalf("x11 cursor = %+v, %v", pos, err)
	}

	// SetSizeConstraints sets MIN_SIZE / MAX_SIZE masks with GDKGravityCenter.
	fw := &fakeWinUtil{scale: 2.0}
	c := tao.NewWindowSizeConstraints(
		dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 200}},
		dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 100}},
		dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 800}},
		dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 600}},
	)
	if err := SetSizeConstraints(fw, c); err != nil {
		t.Fatal(err)
	}
	if fw.mask != (GDKHintMinSize|GDKHintMaxSize) || fw.geom.WinGravity != GDKGravityCenter {
		t.Fatalf("mask=%#x geom=%+v", fw.mask, fw.geom)
	}
	if fw.geom.MinWidth != 100 || fw.geom.MinHeight != 50 || fw.geom.MaxWidth != 400 || fw.geom.MaxHeight != 300 {
		t.Fatalf("logical bounds mismatch: %+v", fw.geom)
	}

	// WindowMaximizeProcess 3-step sequence (upstream does not increment step in arm 2).
	fw2 := &fakeWinUtil{}
	proc := NewWindowMaximizeProcess(fw2, false)
	defer proc.Close()
	if proc.NextStep() != ControlFlowContinue || proc.NextStep() != ControlFlowContinue || proc.NextStep() != ControlFlowBreak {
		t.Fatal("WindowMaximizeProcess step return sequence mismatch")
	}
	wantLog := []string{"resizable:true", "maximize", "resizable:false"}
	if !reflect.DeepEqual(fw2.log, wantLog) {
		t.Fatalf("maximize log = %v want %v", fw2.log, wantLog)
	}
	if proc.NextStep() != ControlFlowBreak || len(fw2.log) != 4 {
		t.Fatalf("4th NextStep mismatch: log=%v", fw2.log)
	}
}

// --- taskbar.go tests ---

type fakeUnity struct {
	onUnref     func(uintptr)
	refs        int
	inspector   uintptr
	running     bool
	entry       uintptr
	lastID      string
	progress    float64
	progVisible int32
	count       int64
	countVis    bool
}

func (u *fakeUnity) InspectorGetDefault() uintptr          { return u.inspector }
func (u *fakeUnity) InspectorGetUnityRunning(uintptr) bool { return u.running }
func (u *fakeUnity) LauncherEntryGetForDesktopID(id string) uintptr {
	if u.entry != 0 {
		u.refs++
	}
	u.lastID = id
	return u.entry
}
func (u *fakeUnity) SetProgress(_ uintptr, v float64)      { u.progress = v }
func (u *fakeUnity) SetProgressVisible(_ uintptr, v int32) { u.progVisible = v }
func (u *fakeUnity) SetCount(_ uintptr, v int64)           { u.count = v }
func (u *fakeUnity) SetCountVisible(_ uintptr, v int32)    { u.countVis = v != 0 }

func TestTaskbarMissingLibAndUpdates(t *testing.T) {
	// Missing libunity is recorded cleanly, never panics, attempted only once.
	attempts := 0
	tiMissing := NewTaskbarIndicator(func() (UnityLib, error) {
		attempts++
		return nil, errors.New("libunity unavailable")
	})
	p := uint64(50)
	tiMissing.Update(tao.ProgressBarState{Progress: &p})
	tiMissing.UpdateCount(nil, nil)
	if attempts != 1 || tiMissing.LoadError() == nil {
		t.Fatalf("attempts=%d err=%v", attempts, tiMissing.LoadError())
	}

	// Unity running: clamps progress > 100 to 1.0, toggles visibility, updates/clears count.
	fu := &fakeUnity{inspector: 0x1, running: true, entry: 0x2}
	ti := NewTaskbarIndicator(func() (UnityLib, error) { return fu, nil })
	defer ti.Close()
	desktop := "app.desktop"
	over := uint64(150)
	st := tao.ProgressStateNormal
	ti.Update(tao.ProgressBarState{DesktopFilename: &desktop, Progress: &over, State: &st})
	if fu.lastID != "app.desktop" || fu.progress != 1.0 || fu.progVisible != 1 {
		t.Fatalf("after Update: %+v", fu)
	}
	none := tao.ProgressStateNone
	ti.Update(tao.ProgressBarState{State: &none})
	if fu.progVisible != 0 {
		t.Fatalf("ProgressStateNone must hide bar, got %d", fu.progVisible)
	}
	cnt := int64(7)
	ti.UpdateCount(&cnt, nil)
	if fu.count != 7 || !fu.countVis {
		t.Fatalf("UpdateCount(7): %+v", fu)
	}
	ti.UpdateCount(nil, nil)
	if fu.count != 0 || fu.countVis {
		t.Fatalf("UpdateCount(nil): %+v", fu)
	}
	if !reflect.DeepEqual(UnityLibNames, []string{"libunity.so.4", "libunity.so.6", "libunity.so.9"}) {
		t.Fatalf("UnityLibNames = %v", UnityLibNames)
	}
}

// --- portal.go tests ---

type fakeDBus struct {
	dest, path, iface, method, ns, key string
	timeout                            time.Duration
	val                                uint32
	callErr                            error
	matchIface, matchSig               string
	matchErr                           error
	handler                            func(DBusSettingChanged)
	closed                             int
	signals                            []DBusSettingChanged
	processErr                         error
}

func (b *fakeDBus) CallRead(dest, path, iface, method, ns, key string, to time.Duration) (uint32, error) {
	b.dest, b.path, b.iface, b.method, b.ns, b.key, b.timeout = dest, path, iface, method, ns, key, to
	return b.val, b.callErr
}
func (b *fakeDBus) AddSignalMatch(iface, sig string, h func(DBusSettingChanged)) error {
	b.matchIface, b.matchSig, b.handler = iface, sig, h
	return b.matchErr
}
func (b *fakeDBus) Process(time.Duration) error {
	if len(b.signals) > 0 {
		s := b.signals[0]
		b.signals = b.signals[1:]
		if b.handler != nil {
			b.handler(s)
		}
		return nil
	}
	if b.processErr != nil {
		return b.processErr
	}
	return errors.New("connection closed")
}
func (b *fakeDBus) Close() error { b.closed++; return nil }

func TestPortalDBusNamesSignalsAndClose(t *testing.T) {
	if _, err := PortalTheme(nil); !errors.Is(err, ErrNoDBusTransport) || !strings.Contains(err.Error(), "D-Bus transport") {
		t.Fatalf("nil opener err = %v", err)
	}
	if _, err := ReceiveThemeChanged(nil, nil, nil); !errors.Is(err, ErrNoDBusTransport) {
		t.Fatal(err)
	}
	empty := func() (DBusSessionConn, error) { return nil, nil }
	if _, err := PortalTheme(empty); !errors.Is(err, ErrNoDBusSession) {
		t.Fatal(err)
	}
	if _, err := ReceiveThemeChanged(empty, func(func()) {}, func(tao.Theme) bool { return true }); !errors.Is(err, ErrNoDBusSession) {
		t.Fatal(err)
	}
	if _, err := ReceiveThemeChanged(empty, nil, func(tao.Theme) bool { return true }); err == nil || !strings.Contains(err.Error(), "dispatcher") {
		t.Fatal(err)
	}
	light := &fakeDBus{val: 2}
	if th, err := PortalTheme(func() (DBusSessionConn, error) { return light, nil }); err != nil || th != tao.ThemeLight || light.closed != 1 {
		t.Fatal(th, err, light.closed)
	}
	bus := &fakeDBus{val: 1}
	th, err := PortalTheme(func() (DBusSessionConn, error) { return bus, nil })
	if err != nil || th != tao.ThemeDark {
		t.Fatalf("PortalTheme = %v, %v", th, err)
	}
	if bus.dest != "org.freedesktop.portal.Desktop" ||
		bus.path != "/org/freedesktop/portal/desktop" ||
		bus.iface != "org.freedesktop.portal.Settings" ||
		bus.method != "Read" ||
		bus.ns != "org.freedesktop.appearance" ||
		bus.key != "color-scheme" ||
		bus.timeout != 5*time.Second {
		t.Fatalf("unexpected D-Bus call args: %+v", bus)
	}
	if bus.closed != 1 {
		t.Fatalf("PortalTheme closed=%d want 1", bus.closed)
	}
	// ColorSchemeToTheme values: 1=Dark, 2=Light, 0/other=Light.
	if ColorSchemeToTheme(1) != tao.ThemeDark || ColorSchemeToTheme(2) != tao.ThemeLight || ColorSchemeToTheme(0) != tao.ThemeLight || ColorSchemeToTheme(99) != tao.ThemeLight {
		t.Fatal("ColorSchemeToTheme mismatch")
	}

	// ReceiveThemeChanged ignores unrelated signals, forwards color-scheme, closes on end.
	bus2 := &fakeDBus{
		signals: []DBusSettingChanged{
			{Namespace: "other.ns", Key: "color-scheme", Value: 1},
			{Namespace: "org.freedesktop.appearance", Key: "accent-color", Value: 1},
			{Namespace: "org.freedesktop.appearance", Key: "color-scheme", Value: 1},
			{Namespace: "org.freedesktop.appearance", Key: "color-scheme", Value: 2},
		},
	}
	var queue []func()
	var got []tao.Theme
	done, err := ReceiveThemeChanged(func() (DBusSessionConn, error) { return bus2, nil }, func(fn func()) { queue = append(queue, fn) }, func(th tao.Theme) bool {
		got = append(got, th)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if len(got) != 0 {
		t.Fatal("delivery on bus thread")
	}
	for _, fn := range queue {
		fn()
	}
	if bus2.matchIface != "org.freedesktop.portal.Settings" || bus2.matchSig != "SettingChanged" {
		t.Fatalf("bad match rule: %s.%s", bus2.matchIface, bus2.matchSig)
	}
	if !reflect.DeepEqual(got, []tao.Theme{tao.ThemeDark, tao.ThemeLight}) {
		t.Fatalf("received themes = %v", got)
	}
	if bus2.closed != 1 {
		t.Fatalf("ReceiveThemeChanged closed=%d want 1", bus2.closed)
	}

	// AddSignalMatch error must close connection before returning.
	bus3 := &fakeDBus{matchErr: errors.New("match denied")}
	if _, err := ReceiveThemeChanged(func() (DBusSessionConn, error) { return bus3, nil }, func(func()) {}, func(tao.Theme) bool { return true }); err == nil {
		t.Fatal("expected match error")
	}
	if bus3.closed != 1 {
		t.Fatalf("bus3 closed=%d want 1 on match error", bus3.closed)
	}
}

func TestLinuxSmallUpstreamFixture(t *testing.T) {
	p := filepath.Join("testdata", "linux_small.jsonl")
	f, err := os.Open(p)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()

	wantLiterals := map[string]string{
		"portal_bus_name":    PortalBusName,
		"portal_object_path": PortalObjectPath,
		"portal_interface":   PortalSettingsInterface,
		"portal_read_method": PortalReadMethod,
		"portal_signal":      PortalSettingChangedSignal,
		"portal_namespace":   PortalAppearanceNamespace,
		"portal_key":         PortalColorSchemeKey,
		"unity_lib_4":        UnityLibNames[0],
		"unity_lib_6":        UnityLibNames[1],
		"unity_lib_9":        UnityLibNames[2],
	}

	sc := bufio.NewScanner(f)
	rows := 0
	for sc.Scan() {
		rows++
		var m map[string]json.RawMessage
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("row %d invalid json: %v", rows, err)
		}
		var c string
		_ = json.Unmarshal(m["case"], &c)
		switch c {
		case "color_scheme":
			var input uint32
			var want string
			_ = json.Unmarshal(m["input"], &input)
			_ = json.Unmarshal(m["theme"], &want)
			got := "Light"
			if ColorSchemeToTheme(input) == tao.ThemeDark {
				got = "Dark"
			}
			if got != want {
				t.Fatalf("color_scheme(%d) = %s want %s", input, got, want)
			}
		case "xnot_desc":
			var kind, want string
			_ = json.Unmarshal(m["kind"], &kind)
			_ = json.Unmarshal(m["text"], &want)
			var xe *x11.XNotSupportedError
			if kind == "LibraryOpenError" {
				xe = &x11.XNotSupportedError{Kind: x11.XNotSupportedLibraryOpenError}
			} else {
				xe = &x11.XNotSupportedError{Kind: x11.XNotSupportedXOpenDisplayFailed}
			}
			if xe.Description() != want {
				t.Fatalf("xnot_desc(%s) = %q want %q", kind, xe.Description(), want)
			}
		case "literal":
			var key, want string
			_ = json.Unmarshal(m["key"], &key)
			_ = json.Unmarshal(m["value"], &want)
			if got, ok := wantLiterals[key]; !ok || got != want {
				t.Fatalf("literal(%s) = %q (ok=%v) want %q", key, got, ok, want)
			}
		default:
			t.Fatalf("unknown case %q", c)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if rows != 19 {
		t.Fatalf("checked %d rows, want 19", rows)
	}
}

func (d *fakeDispSys) Ref(ptr uintptr) {
	if d.retained == nil {
		d.retained = map[uintptr]fakeMon{}
	}
	for _, m := range d.mons {
		if m.ptr == ptr {
			d.retained[ptr] = m
		}
	}
	if _, ok := d.retained[ptr]; !ok {
		panic("unknown monitor")
	}
	d.refs++
}
func (d *fakeDispSys) Unref(ptr uintptr) {
	if d.onUnref != nil {
		d.onUnref(ptr)
	}
	if _, ok := d.retained[ptr]; !ok {
		panic("wrong monitor")
	}
	d.refs--
	if d.refs == 0 {
		d.retained = nil
	}
}
func (u *fakeUnity) Unref(p uintptr) {
	if u.onUnref != nil {
		u.onUnref(p)
	}
	if p != u.entry {
		panic("wrong entry")
	}
	u.refs--
}
func (w *fakeWinUtil) Ref()   { w.refs++ }
func (w *fakeWinUtil) Unref() { w.refs-- }

func TestOwnedGTKHandles(t *testing.T) {
	ds := &fakeDispSys{primary: 11, mons: []fakeMon{{ptr: 11, model: "external", has: true}}}
	h := PrimaryMonitor(ds, 1)
	alias := *h
	clone := alias.Clone()
	if ds.refs != 2 {
		t.Fatal(ds.refs)
	}
	ds.mons = nil
	if n, ok := clone.Name(); !ok || n != "external" {
		t.Fatal("monitor lost after unplug")
	}
	alias.Close()
	h.Close()
	if ds.refs != 1 || h.Ptr() != 0 || clone.Ptr() != 11 || h.Clone() != nil {
		t.Fatal("shared vs independent lifetime")
	}
	clone.Close()
	w := &fakeWinUtil{}
	proc := NewWindowMaximizeProcess(w, false)
	copied := *proc
	if w.refs != 1 || proc.NextStep() != ControlFlowContinue {
		t.Fatal("missing retention")
	}
	copied.Close()
	proc.Close()
	if proc.NextStep() != ControlFlowBreak || len(w.log) != 1 {
		t.Fatal("used cancelled window")
	}
	u := &fakeUnity{inspector: 1, running: true, entry: 2}
	id := "prefix\x00rest"
	ti := NewTaskbarIndicator(func() (UnityLib, error) { return u, nil })
	aliasTI := *ti
	ti.UpdateCount(nil, &id)
	if u.lastID != "" || u.refs != 1 {
		t.Fatal("wrong entry")
	}
	for n := 0; n < 4; n++ {
		ti.Update(tao.ProgressBarState{DesktopFilename: &id})
		aliasTI.UpdateCount(nil, &id)
		if u.refs != 1 {
			t.Fatalf("reacquired cached entry: %d references", u.refs)
		}
	}
	u.onUnref = func(entry uintptr) {
		if !ti.closed || ti.unityEntry != 0 {
			t.Fatal("indicator still live during unref")
		}
		ti.UpdateCount(nil, &id)
		ti.Close()
	}
	aliasTI.Close()
	ti.UpdateCount(nil, &id)
	ti.Close()
	if ds.refs != 0 || w.refs != 0 || u.refs != 0 {
		t.Fatal(ds.refs, w.refs, u.refs)
	}
}

func TestPortalBreak(t *testing.T) {
	sig := DBusSettingChanged{Namespace: PortalAppearanceNamespace, Key: PortalColorSchemeKey, Value: 1}
	bus := &fakeDBus{signals: []DBusSettingChanged{sig, sig}}
	var queue []func()
	calls := 0
	done, err := ReceiveThemeChanged(func() (DBusSessionConn, error) { return bus, nil }, func(fn func()) { queue = append(queue, fn) }, func(tao.Theme) bool { calls++; return false })
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if calls != 0 || bus.closed != 1 || len(queue) != 2 {
		t.Fatal(calls, bus.closed, len(queue))
	}
	for _, fn := range queue {
		fn()
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

// GDK can choose the second of two mirrored monitors. Tao matches the first
// rectangle in display order and retains exactly that monitor.
type mirroredDisplay struct{ *fakeDispSys }

func (*mirroredDisplay) GdkDisplayGetMonitorAtPoint(uintptr, int32, int32) uintptr { return 22 }
func TestFromPointOwnership(t *testing.T) {
	d := &mirroredDisplay{&fakeDispSys{mons: []fakeMon{{ptr: 11}, {ptr: 22}}}}
	h := FromPoint(d, 1, 0, 0)
	if h == nil || h.Ptr() != 11 || d.refs != 1 {
		t.Fatal(h, d.refs)
	}
	alias := *h
	d.onUnref = func(ptr uintptr) {
		if ptr != 11 || alias.Ptr() != 0 || alias.Clone() != nil {
			t.Fatal("handle still live during unref")
		}
		alias.Close()
	}
	h.Close()
	alias.Close()
	if d.refs != 0 {
		t.Fatal("leaked monitor", d.refs)
	}
}
