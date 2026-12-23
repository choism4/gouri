// Tests written for the Go translation; upstream has no unit tests for monitor.rs.

package windows

import (
	"math"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

type monitorFake struct {
	fakeUser32
	list     []MonitorHandle
	primary  MonitorHandle
	fromPt   MonitorHandle
	lastPt   POINT
	lastFlag uint32
	monInfo  map[MonitorHandle]MONITORINFOEXW
	monDPI   map[MonitorHandle]uint32
	modes    []DEVMODEW
}

func installMonitorFake(t *testing.T) *monitorFake {
	t.Helper()
	info1 := MONITORINFOEXW{RcMonitor: RECT{0, 0, 1920, 1080}}
	copy(info1.SzDevice[:], encodeWide(`\\.\DISPLAY1`))
	info2 := MONITORINFOEXW{RcMonitor: RECT{1920, 0, 5760, 2160}}
	copy(info2.SzDevice[:], encodeWide(`\\.\DISPLAY2`))
	f := &monitorFake{
		list:    []MonitorHandle{leftMonitor, sideMonitor},
		primary: leftMonitor,
		fromPt:  sideMonitor,
		monInfo: map[MonitorHandle]MONITORINFOEXW{leftMonitor: info1, sideMonitor: info2},
		monDPI:  map[MonitorHandle]uint32{leftMonitor: 96, sideMonitor: 144},
	}
	old := sys
	sys = f
	t.Cleanup(func() { sys = old })
	return f
}

func (f *monitorFake) EnumDisplayMonitors(fn func(MonitorHandle) bool) {
	id := registerMonitorEnum(fn)
	defer unregisterMonitorEnum(id)
	for _, m := range f.list {
		if !dispatchMonitorEnum(id, m) {
			break
		}
	}
}
func (f *monitorFake) MonitorFromPoint(pt POINT, flags uint32) MonitorHandle {
	f.lastPt = pt
	f.lastFlag = flags
	return f.fromPt
}
func (f *monitorFake) GetMonitorInfo(m MonitorHandle) (MONITORINFOEXW, bool) {
	info, ok := f.monInfo[m]
	return info, ok
}
func (f *monitorFake) GetDpiForMonitor(m MonitorHandle, _ int32) (uint32, uint32, bool, bool) {
	if d, ok := f.monDPI[m]; ok {
		return d, d, true, true
	}
	return 0, 0, false, true
}
func (f *monitorFake) EnumDisplaySettingsEx(_ []uint16, modeNum uint32, _ uint32) (DEVMODEW, bool) {
	if int(modeNum) >= len(f.modes) {
		return DEVMODEW{}, false
	}
	return f.modes[modeNum], true
}

func TestMonitorEnumerationAndOpaqueIDCleanup(t *testing.T) {
	f := installMonitorFake(t)
	got := AvailableMonitors()
	if len(got) != 2 || got[0] != leftMonitor || got[1] != sideMonitor {
		t.Fatalf("AvailableMonitors = %v", got)
	}
	monitorEnumMu.Lock()
	remaining := len(monitorEnumTable)
	monitorEnumMu.Unlock()
	if remaining != 0 {
		t.Fatalf("monitorEnumTable leaked %d entries", remaining)
	}

	// Panic inside callback is recovered and stops enumeration.
	var seen []MonitorHandle
	id := registerMonitorEnum(func(m MonitorHandle) bool {
		seen = append(seen, m)
		panic("boom")
	})
	if cont := dispatchMonitorEnum(id, leftMonitor); cont {
		t.Fatal("expected dispatchMonitorEnum to return false on panic")
	}
	unregisterMonitorEnum(id)
	if dispatchMonitorEnum(id, leftMonitor) {
		t.Fatal("expected unregistered ID to return false")
	}
	if len(seen) != 1 || seen[0] != leftMonitor {
		t.Fatalf("seen = %v", seen)
	}

	// PrimaryMonitor passes (0,0) and MONITOR_DEFAULTTOPRIMARY.
	f.fromPt = leftMonitor
	if p := PrimaryMonitor(); p != leftMonitor || f.lastPt != (POINT{}) || f.lastFlag != MONITOR_DEFAULTTOPRIMARY {
		t.Fatalf("PrimaryMonitor got (%v, pt=%v, flags=%d)", p, f.lastPt, f.lastFlag)
	}
}

func TestMonitorFromPointSaturation(t *testing.T) {
	f := installMonitorFake(t)

	for _, tc := range []struct {
		name string
		x, y float64
		want POINT
	}{
		{"normal truncates toward zero", 1920.9, -12.9, POINT{1920, -12}},
		{"NaN becomes 0", math.NaN(), math.NaN(), POINT{0, 0}},
		{"overflow saturates", 1e30, -1e30, POINT{math.MaxInt32, math.MinInt32}},
	} {
		f.fromPt = sideMonitor
		m, ok := FromPoint(tc.x, tc.y)
		if !ok || m != sideMonitor || f.lastPt != tc.want || f.lastFlag != MONITOR_DEFAULTTONULL {
			t.Errorf("%s: got (%v,%v,pt=%v,flags=%d), want (2,true,%v,0)", tc.name, m, ok, f.lastPt, f.lastFlag, tc.want)
		}
	}

	f.fromPt = 0
	if _, ok := FromPoint(99999, 99999); ok {
		t.Fatal("expected false when MonitorFromPoint returns 0")
	}
}

func TestMonitorHandleQueriesAndGoneMonitor(t *testing.T) {
	installMonitorFake(t)
	if name, ok := sideMonitor.NameOK(); !ok || name != `\\.\DISPLAY2` {
		t.Fatalf("NameOK = (%q, %v)", name, ok)
	}
	if sideMonitor.Name() != `\\.\DISPLAY2` {
		t.Fatalf("Name = %q", sideMonitor.Name())
	}
	if sideMonitor.DPI() != 144 || sideMonitor.ScaleFactor() != 1.5 {
		t.Fatalf("DPI/ScaleFactor = %d / %v", sideMonitor.DPI(), sideMonitor.ScaleFactor())
	}
	if sideMonitor.Hmonitor() != uintptr(sideMonitor) || NewMonitorHandle(uintptr(sideMonitor)) != sideMonitor {
		t.Fatal("Hmonitor/NewMonitorHandle mismatch")
	}
	if sideMonitor.String() != "MonitorHandle(2)" {
		t.Fatalf("String = %q", sideMonitor.String())
	}
	if leftMonitor.CompareHandle(sideMonitor) >= 0 {
		t.Fatal("expected leftMonitor < sideMonitor")
	}

	gone := MonitorHandle(99)
	if name, ok := gone.NameOK(); ok || name != "" {
		t.Fatalf("gone NameOK = (%q, %v)", name, ok)
	}
	if gone.Size() != (tao.PhysicalSize{}) || gone.Position() != (tao.PhysicalPosition{}) {
		t.Fatal("gone Size/Position should be zero")
	}
	if gone.DPI() != 96 || gone.ScaleFactor() != 1.0 {
		t.Fatalf("gone DPI/ScaleFactor = %d/%v, want 96/1.0", gone.DPI(), gone.ScaleFactor())
	}
	if _, err := gone.nativeIdentifier(); err == nil {
		t.Fatal("expected error from gone nativeIdentifier")
	}
}

func TestMonitorVideoModesDedupOrderAndErrors(t *testing.T) {
	f := installMonitorFake(t)
	req := DM_BITSPERPEL | DM_PELSWIDTH | DM_PELSHEIGHT | DM_DISPLAYFREQUENCY
	f.modes = []DEVMODEW{
		{DmFields: req, DmPelsWidth: 1920, DmPelsHeight: 1080, DmBitsPerPel: 32, DmDisplayFrequency: 60, DmDisplayFlags: 1},
		{DmFields: req, DmPelsWidth: 1920, DmPelsHeight: 1080, DmBitsPerPel: 32, DmDisplayFrequency: 60, DmDisplayFlags: 2}, // duplicate
		{DmFields: req, DmPelsWidth: 1920, DmPelsHeight: 1080, DmBitsPerPel: 32, DmDisplayFrequency: 144},
		{DmFields: req, DmPelsWidth: 3840, DmPelsHeight: 2160, DmBitsPerPel: 32, DmDisplayFrequency: 60},
		{DmFields: req, DmPelsWidth: 1920, DmPelsHeight: 1080, DmBitsPerPel: 16, DmDisplayFrequency: 60},
		{DmFields: req, DmPelsWidth: 1920, DmPelsHeight: 1200, DmBitsPerPel: 32, DmDisplayFrequency: 60},
	}
	modes, err := leftMonitor.VideoModesList()
	if err != nil {
		t.Fatal(err)
	}
	if len(modes) != 5 {
		t.Fatalf("len(modes) = %d, want 5", len(modes))
	}
	// First duplicate entry should be kept (DmDisplayFlags == 1).
	if modes[3].RefreshRate != 60 || modes[3].BitDepth != 32 || modes[3].NativeVideoMode.DmDisplayFlags != 1 {
		t.Fatalf("duplicate preservation mismatch: %+v", modes[3])
	}
	// Order: 3840x2160, 1920x1200, 1920x1080@144, 1920x1080@60(32), 1920x1080@60(16).
	if modes[0].Size.Width != 3840 || modes[1].Size.Height != 1200 || modes[2].RefreshRate != 144 || modes[4].BitDepth != 16 {
		t.Fatalf("unexpected mode order: %+v", modes)
	}

	// The first of equal modes wins whatever the number of modes: a sort that is not
	// stable only shows with more than a dozen.
	f.modes = nil
	for i := uint32(0); i < 30; i++ {
		f.modes = append(f.modes, DEVMODEW{DmFields: req, DmPelsWidth: 800 + i%5, DmPelsHeight: 600, DmBitsPerPel: 32, DmDisplayFrequency: 60, DmDisplayFlags: i})
	}
	many, err := leftMonitor.VideoModesList()
	if err != nil || len(many) != 5 {
		t.Fatalf("%d modes, error %v; want 5", len(many), err)
	}
	for i, m := range many {
		if first := uint32(4 - i); m.Size.Width != 800+first || m.NativeVideoMode.DmDisplayFlags != first {
			t.Errorf("mode %d: width %d of entry %d, want width %d of entry %d", i, m.Size.Width, m.NativeVideoMode.DmDisplayFlags, 800+first, first)
		}
	}

	// VideoMode.Hash/Equal ignore NativeVideoMode.
	a, b := modes[3], modes[3]
	b.NativeVideoMode.DmDisplayFlags = 99
	if !a.Equal(&b) || a.Hash() != b.Hash() {
		t.Fatal("Equal/Hash should ignore NativeVideoMode")
	}
	if a.Equal(nil) {
		t.Fatal("Equal(nil) should be false")
	}
	if a.String() != "VideoMode { size: (1920, 1080), bit_depth: 32, refresh_rate: 60, monitor: MonitorHandle(1) }" {
		t.Fatalf("String = %q", a.String())
	}

	// Missing required fields returns an error instead of panicking.
	f.modes = []DEVMODEW{{DmFields: DM_PELSWIDTH}}
	if _, err := leftMonitor.VideoModesList(); err == nil {
		t.Fatal("expected error when mode is missing required fields")
	}

	// Gone monitor returns empty list without error.
	if list, err := MonitorHandle(99).VideoModesList(); err != nil || len(list) != 0 {
		t.Fatalf("gone VideoModesList = (%v, %v)", list, err)
	}

	// Adapters implement tao.PlatformMonitorHandle and tao.PlatformVideoMode.
	f.modes = []DEVMODEW{{DmFields: req, DmPelsWidth: 1280, DmPelsHeight: 720, DmBitsPerPel: 32, DmDisplayFrequency: 60}}
	tm := leftMonitor.ToTaoMonitorHandle()
	if native, ok := tm.Inner().(interface{ Hmonitor() uintptr }); !ok || native.Hmonitor() != uintptr(leftMonitor) {
		t.Errorf("Hmonitor of %v", tm.Inner())
	}
	if !tm.Equal(leftMonitor.ToTaoMonitorHandle()) || tm.Compare(sideMonitor.ToTaoMonitorHandle()) >= 0 {
		t.Fatal("tao.MonitorHandle adapter Equal/Compare mismatch")
	}
	vms := tm.VideoModes()
	if len(vms) != 1 {
		t.Fatalf("adapter VideoModes len = %d", len(vms))
	}
	defer vms[0].Close()
	if vms[0].Size().Width != 1280 || vms[0].BitDepth() != 32 || vms[0].RefreshRate() != 60 {
		t.Fatalf("adapter VideoMode mismatch: %v", vms[0])
	}
	if vms[0].DebugString() == "" || !vms[0].Equal(vms[0]) {
		t.Fatal("adapter VideoMode DebugString/Equal mismatch")
	}
	if !vms[0].Monitor().Equal(tm) {
		t.Fatal("adapter VideoMode Monitor mismatch")
	}
	if tm.String() != "MonitorHandle(1)" {
		t.Fatalf("adapter MonitorHandle String = %q", tm.String())
	}
	if name, ok := tm.Name(); !ok || name != `\\.\DISPLAY1` {
		t.Fatalf("adapter MonitorHandle Name = (%q,%v)", name, ok)
	}
	if tm.Size().Width != 1920 || tm.Position().X != 0 || tm.ScaleFactor() != 1.0 {
		t.Fatalf("adapter MonitorHandle geometry mismatch")
	}
	// Missing required fields in adapter VideoModes returns nil.
	f.modes = []DEVMODEW{{DmFields: DM_PELSWIDTH}}
	if got := tm.VideoModes(); got != nil {
		t.Fatalf("expected nil on invalid mode, got %v", got)
	}
}
