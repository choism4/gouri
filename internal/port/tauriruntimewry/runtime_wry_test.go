// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriruntimewry

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

type fakeUtilSys struct {
	calls        []string
	libs         map[string]uintptr
	procs        map[string]uintptr
	dpiWindow    uint32
	monitor      uintptr
	dpiMonitor   uint32
	dpiMonitorOK bool
	dpiAware     bool
	hdc          uintptr
	devCaps      int32
	metricsDPI   int32
	metrics      int32
}

func (f *fakeUtilSys) LoadLibraryW(lib string) uintptr {
	f.calls = append(f.calls, "LoadLibraryW:"+lib)
	return f.libs[lib]
}
func (f *fakeUtilSys) GetProcAddress(_ uintptr, name string) uintptr {
	f.calls = append(f.calls, "GetProcAddress:"+name)
	return f.procs[name]
}
func (f *fakeUtilSys) CallGetDpiForWindow(hwnd uintptr) uint32 {
	f.calls = append(f.calls, "GetDpiForWindow")
	return f.dpiWindow
}
func (f *fakeUtilSys) CallGetDpiForMonitor(hMon uintptr, _ uint32) (uint32, bool) {
	f.calls = append(f.calls, "GetDpiForMonitor")
	return f.dpiMonitor, f.dpiMonitorOK
}
func (f *fakeUtilSys) CallGetSystemMetricsForDpi(idx int32, dpi uint32) int32 {
	f.calls = append(f.calls, "GetSystemMetricsForDpi")
	return f.metricsDPI
}
func (f *fakeUtilSys) MonitorFromWindow(hwnd uintptr, _ uint32) uintptr {
	f.calls = append(f.calls, "MonitorFromWindow")
	return f.monitor
}
func (f *fakeUtilSys) IsProcessDPIAware() bool {
	f.calls = append(f.calls, "IsProcessDPIAware")
	return f.dpiAware
}
func (f *fakeUtilSys) GetDC(hwnd uintptr) uintptr {
	f.calls = append(f.calls, "GetDC")
	return f.hdc
}
func (f *fakeUtilSys) GetDeviceCaps(hdc uintptr, idx int32) int32 {
	f.calls = append(f.calls, "GetDeviceCaps")
	return f.devCaps
}
func (f *fakeUtilSys) ReleaseDC(hwnd, hdc uintptr) int32 {
	f.calls = append(f.calls, "ReleaseDC")
	return 1
}
func (f *fakeUtilSys) GetSystemMetrics(idx int32) int32 {
	f.calls = append(f.calls, "GetSystemMetrics")
	return f.metrics
}

func TestUtilEncodeWideAndDPIFallbacks(t *testing.T) {
	if got := EncodeWide("ab"); !reflect.DeepEqual(got, []uint16{'a', 'b', 0}) {
		t.Fatalf("EncodeWide = %v", got)
	}
	if GetFunctionImpl(&fakeUtilSys{}, "user32.dll", "MissingNull") != 0 {
		t.Fatal("expected 0 when function lacks trailing NUL")
	}
	// 1. Win10 1607+ GetDpiForWindow
	s1 := &fakeUtilSys{libs: map[string]uintptr{"user32.dll": 1}, procs: map[string]uintptr{"GetDpiForWindow": 10}, dpiWindow: 144}
	if got := HwndDPI(s1, 99); got != 144 {
		t.Fatalf("got %d want 144", got)
	}
	s1.dpiWindow = 0
	if got := HwndDPI(s1, 99); got != UserDefaultScreenDPI {
		t.Fatalf("zero hwnd dpi got %d want 96", got)
	}
	// 2. Win8.1+ GetDpiForMonitor
	s2 := &fakeUtilSys{libs: map[string]uintptr{"shcore.dll": 2}, procs: map[string]uintptr{"GetDpiForMonitor": 20}, monitor: 7, dpiMonitor: 120, dpiMonitorOK: true}
	if got := HwndDPI(s2, 99); got != 120 {
		t.Fatalf("GetDpiForMonitor got %d want 120", got)
	}
	s2.dpiMonitorOK = false
	if got := HwndDPI(s2, 99); got != UserDefaultScreenDPI {
		t.Fatalf("failed GetDpiForMonitor got %d want 96", got)
	}
	s2.monitor = 0
	if got := HwndDPI(s2, 99); got != UserDefaultScreenDPI {
		t.Fatalf("invalid monitor got %d want 96", got)
	}
	// 3. Vista+ IsProcessDPIAware -> GetDC / GetDeviceCaps / ReleaseDC
	s3 := &fakeUtilSys{dpiAware: true, hdc: 55, devCaps: 192}
	if got := HwndDPI(s3, 99); got != 192 {
		t.Fatalf("GetDeviceCaps got %d want 192", got)
	}
	wantDC := []string{"LoadLibraryW:user32.dll", "LoadLibraryW:shcore.dll", "IsProcessDPIAware", "GetDC", "GetDeviceCaps", "ReleaseDC"}
	if !reflect.DeepEqual(s3.calls, wantDC) {
		t.Fatalf("calls = %v want %v", s3.calls, wantDC)
	}
	s3b := &fakeUtilSys{dpiAware: true, hdc: 0}
	if got := HwndDPI(s3b, 99); got != UserDefaultScreenDPI {
		t.Fatalf("invalid hdc got %d want 96", got)
	}
	s3c := &fakeUtilSys{dpiAware: false}
	if got := HwndDPI(s3c, 99); got != UserDefaultScreenDPI {
		t.Fatalf("dpi unaware got %d want 96", got)
	}
	// 4. Caching per UtilResolver: repeated calls resolve each symbol once (both hit and miss).
	sHit := &fakeUtilSys{libs: map[string]uintptr{"user32.dll": 1}, procs: map[string]uintptr{"GetDpiForWindow": 10}, dpiWindow: 144}
	rHit := NewUtilResolver(sHit)
	for i := 0; i < 3; i++ {
		if got := rHit.HwndDPI(99); got != 144 {
			t.Fatalf("cached HwndDPI #%d = %d want 144", i, got)
		}
	}
	loadCount, procCount := 0, 0
	for _, c := range sHit.calls {
		if strings.HasPrefix(c, "LoadLibraryW:") {
			loadCount++
		}
		if strings.HasPrefix(c, "GetProcAddress:") {
			procCount++
		}
	}
	if loadCount != 1 || procCount != 1 {
		t.Fatalf("expected 1 LoadLibraryW and 1 GetProcAddress across 3 calls, got %d / %d (%v)", loadCount, procCount, sHit.calls)
	}
	// Missing symbols are also cached once (never retried on every call).
	sMiss := &fakeUtilSys{dpiAware: true, hdc: 55, devCaps: 120}
	rMiss := NewUtilResolver(sMiss)
	for i := 0; i < 3; i++ {
		if got := rMiss.HwndDPI(99); got != 120 {
			t.Fatalf("cached miss HwndDPI #%d = %d want 120", i, got)
		}
	}
	missLoads := 0
	for _, c := range sMiss.calls {
		if strings.HasPrefix(c, "LoadLibraryW:") {
			missLoads++
		}
	}
	if missLoads != 2 { // once for user32.dll, once for shcore.dll
		t.Fatalf("expected 2 LoadLibraryW across 3 miss calls, got %d (%v)", missLoads, sMiss.calls)
	}
	// GetSystemMetricsForDPI
	sm1 := &fakeUtilSys{libs: map[string]uintptr{"user32.dll": 1}, procs: map[string]uintptr{"GetSystemMetricsForDpi": 30}, metricsDPI: 44, metrics: 33}
	if got := GetSystemMetricsForDPI(sm1, 4, 144); got != 44 {
		t.Fatalf("metricsDPI = %d want 44", got)
	}
	sm2 := &fakeUtilSys{metrics: 33}
	if got := GetSystemMetricsForDPI(sm2, 4, 144); got != 33 {
		t.Fatalf("fallback metrics = %d want 33", got)
	}
}

type fakeMonitor struct {
	pos  dpi.PhysicalPosition
	size dpi.PhysicalSize
	sf   float64
}

func (m fakeMonitor) Position() dpi.PhysicalPosition { return m.pos }
func (m fakeMonitor) Size() dpi.PhysicalSize         { return m.size }
func (m fakeMonitor) ScaleFactor() float64           { return m.sf }

type fakeMonInfoSys struct {
	rect MonitorRect
	ok   bool
}

func (f fakeMonInfoSys) GetMonitorInfoW(uintptr) (MonitorRect, bool) { return f.rect, f.ok }

func TestMonitorsAllPlatforms(t *testing.T) {
	m := fakeMonitor{pos: dpi.PhysicalPosition{X: 100, Y: 200}, size: dpi.PhysicalSize{Width: 1920, Height: 1080}, sf: 2.0}
	if got := MobileWorkArea(m); got.Size != m.size || got.Position != m.pos {
		t.Fatalf("MobileWorkArea = %+v", got)
	}
	// Windows
	waW := MonitorWorkAreaWindows(fakeMonInfoSys{rect: MonitorRect{Left: 10, Top: 20, Right: 810, Bottom: 620}, ok: true}, 1, m)
	if waW.Position != (dpi.PhysicalPosition{X: 10, Y: 20}) || waW.Size != (dpi.PhysicalSize{Width: 800, Height: 600}) {
		t.Fatalf("MonitorWorkAreaWindows ok = %+v", waW)
	}
	waWF := MonitorWorkAreaWindows(fakeMonInfoSys{ok: false}, 1, m)
	if waWF.Size != m.size || waWF.Position != m.pos {
		t.Fatalf("MonitorWorkAreaWindows fallback = %+v", waWF)
	}
	// macOS (origin bottom-left flipped)
	if got := MonitorWorkAreaMacOS(nil, m); got.Size != m.size {
		t.Fatalf("MonitorWorkAreaMacOS nil = %+v", got)
	}
	sc := &NSScreenInfo{
		Frame:        NSRectF64{X: 0, Y: 0, Width: 960, Height: 540},
		VisibleFrame: NSRectF64{X: 10, Y: 40, Width: 950, Height: 475}, // 25pt menu bar at top, 40pt dock at bottom
	}
	waM := MonitorWorkAreaMacOS(sc, m)
	if waM.Position != (dpi.PhysicalPosition{X: 120, Y: 250}) || waM.Size != (dpi.PhysicalSize{Width: 1900, Height: 950}) {
		t.Fatalf("MonitorWorkAreaMacOS = %+v", waM)
	}
	// Linux
	waL := MonitorWorkAreaLinux(GdkWorkarea{X: 5, Y: 10, Width: 500, Height: 400}, 1.5)
	if waL.Position != (dpi.PhysicalPosition{X: 8, Y: 15}) || waL.Size != (dpi.PhysicalSize{Width: 750, Height: 600}) {
		t.Fatalf("MonitorWorkAreaLinux = %+v", waL)
	}
}

type fakeWinSys struct {
	enabled    bool
	calls      []string
	hasMon     bool
	workArea   PhysicalRect
	outer      dpi.PhysicalSize
	inner      dpi.PhysicalSize
	decorated  bool
	dwmOK      bool
	dwmRect    MonitorRect
	setPos     dpi.PhysicalPosition
	setPosMade bool
}

func (f *fakeWinSys) EnableWindow(_ uintptr, en bool) {
	f.enabled = en
	f.calls = append(f.calls, "EnableWindow")
}
func (f *fakeWinSys) IsWindowEnabled(uintptr) bool         { return f.enabled }
func (f *fakeWinSys) CurrentMonitor() (PhysicalRect, bool) { return f.workArea, f.hasMon }
func (f *fakeWinSys) OuterSize() dpi.PhysicalSize          { return f.outer }
func (f *fakeWinSys) InnerSize() dpi.PhysicalSize          { return f.inner }
func (f *fakeWinSys) IsDecorated() bool                    { return f.decorated }
func (f *fakeWinSys) DwmExtendedFrameBounds(uintptr) (MonitorRect, bool) {
	f.calls = append(f.calls, "DwmExtendedFrameBounds")
	return f.dwmRect, f.dwmOK
}
func (f *fakeWinSys) SetOuterPosition(pos dpi.PhysicalPosition) {
	f.setPos = pos
	f.setPosMade = true
}

type fakeSurface struct {
	buf       []uint32
	resizeErr error
	bufErr    error
	presented bool
}

func (s *fakeSurface) Resize(w, h uint32) error {
	if s.resizeErr != nil {
		return s.resizeErr
	}
	s.buf = make([]uint32, w*h)
	return nil
}
func (s *fakeSurface) BufferMut() ([]uint32, error) {
	if s.bufErr != nil {
		return nil, s.bufErr
	}
	return s.buf, nil
}
func (s *fakeSurface) Present() error {
	s.presented = true
	return nil
}

type fakeMacWinSys struct {
	mainThread bool
	sheetPtr   uintptr
	attached   uintptr
	calls      []string
	released   []uintptr
	alpha      float64
}

func (f *fakeMacWinSys) IsMainThread() bool { return f.mainThread }
func (f *fakeMacWinSys) Frame(uintptr) NSRectF64 {
	f.calls = append(f.calls, "Frame")
	return NSRectF64{Width: 400, Height: 300}
}
func (f *fakeMacWinSys) InitSheetWindow(NSRectF64) uintptr {
	f.calls = append(f.calls, "InitSheetWindow")
	return f.sheetPtr
}
func (f *fakeMacWinSys) SetAlphaValue(_ uintptr, a float64) {
	f.alpha = a
	f.calls = append(f.calls, "SetAlphaValue")
}
func (f *fakeMacWinSys) BeginSheet(_, _ uintptr) {
	f.calls = append(f.calls, "BeginSheet")
}
func (f *fakeMacWinSys) Release(obj uintptr) {
	f.released = append(f.released, obj)
	f.calls = append(f.calls, "Release")
}
func (f *fakeMacWinSys) AttachedSheet(uintptr) uintptr {
	f.calls = append(f.calls, "AttachedSheet")
	return f.attached
}
func (f *fakeMacWinSys) EndSheet(_, _ uintptr) {
	f.calls = append(f.calls, "EndSheet")
}
func (f *fakeMacWinSys) Center(uintptr) {
	f.calls = append(f.calls, "Center")
}

type fakeLinuxWinSys struct {
	sensitive bool
	hasMon    bool
	wa        PhysicalRect
	outer     dpi.PhysicalSize
	setPos    dpi.PhysicalPosition
}

func (f *fakeLinuxWinSys) SetSensitive(_ uintptr, en bool)         { f.sensitive = en }
func (f *fakeLinuxWinSys) IsSensitive(uintptr) bool                { return f.sensitive }
func (f *fakeLinuxWinSys) CurrentMonitor() (PhysicalRect, bool)    { return f.wa, f.hasMon }
func (f *fakeLinuxWinSys) OuterSize() dpi.PhysicalSize             { return f.outer }
func (f *fakeLinuxWinSys) SetOuterPosition(p dpi.PhysicalPosition) { f.setPos = p }

func TestWindowsMacLinuxWindowOps(t *testing.T) {
	// Windows
	ws := &fakeWinSys{
		hasMon:    true,
		workArea:  PhysicalRect{Position: dpi.PhysicalPosition{X: 0, Y: 0}, Size: dpi.PhysicalSize{Width: 1000, Height: 800}},
		outer:     dpi.PhysicalSize{Width: 400, Height: 500},
		inner:     dpi.PhysicalSize{Width: 2, Height: 2},
		decorated: true,
		dwmOK:     true,
		dwmRect:   MonitorRect{Top: 10, Bottom: 410},
	}
	WindowSetEnabledWindows(ws, 1, false)
	if WindowIsEnabledWindows(ws, 1) {
		t.Fatal("expected disabled")
	}
	WindowCenterWindows(ws, 1)
	if ws.setPos != (dpi.PhysicalPosition{X: 300, Y: 200}) {
		t.Fatalf("WindowCenterWindows pos = %+v want (300,200)", ws.setPos)
	}
	surf := &fakeSurface{}
	if err := WindowDrawSurfaceWindows(ws, surf, &RGBA{R: 0x11, G: 0x22, B: 0x33, A: 0xFF}); err != nil {
		t.Fatal(err)
	}
	if !surf.presented || surf.buf[0] != 0x00112233 {
		t.Fatalf("surface got presented=%v color=0x%x", surf.presented, surf.buf[0])
	}
	if err := WindowDrawSurfaceWindows(ws, &fakeSurface{resizeErr: errors.New("boom")}, nil); err == nil {
		t.Fatal("expected resize error")
	}

	// macOS ownership: sheet is released once; attached sheet is NOT released.
	ms := &fakeMacWinSys{mainThread: false}
	if err := WindowSetEnabledMacOS(ms, 10, false); !errors.Is(err, ErrNotMainThread) {
		t.Fatalf("off-main err = %v", err)
	}
	ms2 := &fakeMacWinSys{mainThread: true, sheetPtr: 0xBEEF}
	if err := WindowSetEnabledMacOS(ms2, 10, false); err != nil {
		t.Fatal(err)
	}
	wantMac := []string{"Frame", "InitSheetWindow", "SetAlphaValue", "BeginSheet", "Release"}
	if !reflect.DeepEqual(ms2.calls, wantMac) || !reflect.DeepEqual(ms2.released, []uintptr{0xBEEF}) || ms2.alpha != 0.5 {
		t.Fatalf("macOS disable calls=%v released=%v alpha=%v", ms2.calls, ms2.released, ms2.alpha)
	}
	msFail := &fakeMacWinSys{mainThread: true, sheetPtr: 0}
	if err := WindowSetEnabledMacOS(msFail, 10, false); !errors.Is(err, ErrSheetAllocFailed) {
		t.Fatalf("zero sheet err = %v", err)
	}
	ms3 := &fakeMacWinSys{mainThread: true, attached: 0xCAFE}
	if WindowIsEnabledMacOS(ms3, 10) {
		t.Fatal("expected disabled with attached sheet")
	}
	if err := WindowSetEnabledMacOS(ms3, 10, true); err != nil {
		t.Fatal(err)
	}
	if len(ms3.released) != 0 {
		t.Fatalf("borrowed attached sheet must NOT be released: %v", ms3.released)
	}
	WindowCenterMacOS(ms3, 10)

	// Linux
	ls := &fakeLinuxWinSys{
		hasMon: true,
		wa:     PhysicalRect{Position: dpi.PhysicalPosition{X: 10, Y: 20}, Size: dpi.PhysicalSize{Width: 800, Height: 600}},
		outer:  dpi.PhysicalSize{Width: 200, Height: 100},
	}
	WindowSetEnabledLinux(ls, 5, true)
	if !WindowIsEnabledLinux(ls, 5) {
		t.Fatal("expected sensitive")
	}
	WindowCenterLinux(ls)
	if ls.setPos != (dpi.PhysicalPosition{X: 310, Y: 270}) {
		t.Fatalf("WindowCenterLinux pos = %+v want (310,270)", ls.setPos)
	}
	MobileWindowSetEnabled(false)
	if !MobileWindowIsEnabled() {
		t.Fatal("mobile IsEnabled must be true")
	}
}

type fakeDialogSys struct {
	mbText, mbCaption string
	mbFlags           uint32
	tdCfg             TaskDialogConfig
	shellURL          string
	shellShow         int32
}

func (f *fakeDialogSys) MessageBoxW(_ uintptr, text, cap string, flags uint32) int32 {
	f.mbText, f.mbCaption, f.mbFlags = text, cap, flags
	return 1
}
func (f *fakeDialogSys) TaskDialogIndirect(cfg TaskDialogConfig) int32 {
	f.tdCfg = cfg
	return 0
}
func (f *fakeDialogSys) ShellExecuteW(url string, show int32) {
	f.shellURL, f.shellShow = url, show
}

func TestDialogAndPermissions(t *testing.T) {
	ds := &fakeDialogSys{}
	if err := DialogError(ds, false, false, "x"); !errors.Is(err, ErrDialogUnsupported) {
		t.Fatalf("non-windows dialog err = %v", err)
	}
	if err := DialogError(ds, true, false, `See <A href="https://example.com">docs</A>`); err != nil {
		t.Fatal(err)
	}
	if ds.mbText != "See docs" || ds.mbCaption != "Error" || ds.mbFlags != MBIconError {
		t.Fatalf("MessageBoxW got (%q, %q, %x)", ds.mbText, ds.mbCaption, ds.mbFlags)
	}
	if err := DialogError(ds, true, true, `<A href="https://example.com">click</A>`); err != nil {
		t.Fatal(err)
	}
	if ds.tdCfg.Flags != (TDFAllowDialogCancellation|TDFEnableHyperlinks) || ds.tdCfg.MainIcon != TDErrorIcon {
		t.Fatalf("TaskDialogConfig = %+v", ds.tdCfg)
	}
	ds.tdCfg.OnHyperlink("https://example.com")
	if ds.shellURL != "https://example.com" || ds.shellShow != SWShowNormal {
		t.Fatalf("ShellExecuteW got (%q, %d)", ds.shellURL, ds.shellShow)
	}
	// Permissions round-trip + unknown -> Other
	for k := wry.PermissionKindMicrophone; k <= wry.PermissionKindOther; k++ {
		if got := FromWryPermissionKind(k); int(got) != int(k) {
			t.Fatalf("perm kind %d -> %d", k, got)
		}
	}
	if FromWryPermissionKind(wry.PermissionKind(999)) != PermissionKindOther {
		t.Fatal("unknown kind must map to Other")
	}
	if ToWryPermissionResponse(PermissionResponseAllow) != wry.PermissionResponseAllow ||
		ToWryPermissionResponse(PermissionResponseDeny) != wry.PermissionResponseDeny ||
		ToWryPermissionResponse(PermissionResponseDefault) != wry.PermissionResponseDefault ||
		ToWryPermissionResponse(PermissionResponse(99)) != wry.PermissionResponseDefault {
		t.Fatal("PermissionResponse mapping mismatch")
	}
}

func TestRuntimeSmallUpstreamFixture(t *testing.T) {
	p := filepath.Join("testdata", "runtime_small.jsonl")
	f, err := os.Open(p)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	rows := 0
	for sc.Scan() {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		var c string
		_ = json.Unmarshal(m["case"], &c)
		switch c {
		case "remove_hyperlink":
			var in, want string
			_ = json.Unmarshal(m["input"], &in)
			_ = json.Unmarshal(m["output"], &want)
			if got := RemoveHyperlink(in); got != want {
				t.Fatalf("RemoveHyperlink(%q) = %q want %q", in, got, want)
			}
		case "center":
			var waX, waY, wantX, wantY int32
			var waW, waH, winW, winH uint32
			_ = json.Unmarshal(m["wa_x"], &waX)
			_ = json.Unmarshal(m["wa_y"], &waY)
			_ = json.Unmarshal(m["wa_w"], &waW)
			_ = json.Unmarshal(m["wa_h"], &waH)
			_ = json.Unmarshal(m["win_w"], &winW)
			_ = json.Unmarshal(m["win_h"], &winH)
			_ = json.Unmarshal(m["x"], &wantX)
			_ = json.Unmarshal(m["y"], &wantY)
			got := CalculateWindowCenterPosition(
				dpi.PhysicalSize{Width: winW, Height: winH},
				PhysicalRect{Position: dpi.PhysicalPosition{X: waX, Y: waY}, Size: dpi.PhysicalSize{Width: waW, Height: waH}},
			)
			if got.X != wantX || got.Y != wantY {
				t.Fatalf("center got %+v want (%d,%d)", got, wantX, wantY)
			}
		}
		rows++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if rows != 58 {
		t.Fatalf("fixture row count = %d, want 58", rows)
	}
}

func TestWorkAreaGeometry(t *testing.T) {
	rect := GdkWorkarea{X: -1280, Y: 11, Width: 1280, Height: 889}
	for _, tt := range []struct {
		layout MonitorLayout
		scale  uint32
	}{
		{rt.GTKLogicalWorkArea, 1}, {rt.PhysicalWorkArea, 2},
	} {
		area := gtkWorkArea(tt.layout, rect, 2)
		if area.Position.X != -1280*int32(tt.scale) || area.Position.Y != 11*int32(tt.scale) || area.Size.Width != 1280*tt.scale || area.Size.Height != 889*tt.scale {
			t.Errorf("%d: %+v", tt.layout, area)
		}
	}
	m := fakeMonitor{pos: dpi.PhysicalPosition{X: -2880, Y: 144}, size: dpi.PhysicalSize{Width: 2880, Height: 1800}, sf: 2}
	screen := &NSScreenInfo{
		Frame:        NSRectF64{X: -1500, Y: -60, Width: 1440, Height: 900},
		VisibleFrame: NSRectF64{X: -1480, Y: -30, Width: 1420, Height: 840},
	}
	for _, tt := range []struct {
		layout MonitorLayout
		x, y   int32
	}{
		{rt.CocoaVisibleOrigin, -2960, -60}, {rt.CocoaMonitorY, -2840, 144}, {rt.PhysicalWorkArea, -2840, 204},
	} {
		mode := tt.layout
		area := monitorWorkAreaMacOS(screen, m, mode)
		if area.Position.X != tt.x || area.Position.Y != tt.y || area.Size.Width != 2840 || area.Size.Height != 1680 {
			t.Errorf("%d: %+v", tt.layout, area)
		}
		pos := m.pos
		if tt.layout == rt.CocoaVisibleOrigin {
			pos = dpi.PhysicalPosition{}
		}
		if got := monitorWorkAreaMacOS(nil, m, mode); got.Position != pos || got.Size != m.size {
			t.Errorf("fallback %d: %+v", tt.layout, got)
		}
	}
}
