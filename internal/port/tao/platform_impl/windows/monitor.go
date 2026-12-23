// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/monitor.rs.
//
// Departure from upstream panics:
// - nativeIdentifier returns an error when GetMonitorInfoW fails instead of
//   panicking via unwrap().
// - MonitorHandle.VideoModes returns an error if EnumDisplaySettingsExW
//   returns a mode missing required fields instead of panicking via assert!. The
//   shared tao.MonitorHandle has no error to return, so it logs the error and has no
//   modes then.

package windows

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"log/slog"
	"math"
	"slices"
	"sync"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// VideoMode is a display mode of one monitor.
type VideoMode struct {
	Size            tao.PhysicalSize
	BitDepth        uint16
	RefreshRate     uint16
	Monitor         MonitorHandle
	NativeVideoMode DEVMODEW
}

// Equal compares what upstream's PartialEq compares: not the native mode.
func (m *VideoMode) Equal(o *VideoMode) bool {
	if m == nil || o == nil {
		return m == o
	}
	return m.Size == o.Size && m.BitDepth == o.BitDepth && m.RefreshRate == o.RefreshRate && m.Monitor == o.Monitor
}

// Hash computes a hash matching upstream's Hash impl (size, bit_depth,
// refresh_rate, monitor — excluding NativeVideoMode).
func (m VideoMode) Hash() uint64 {
	h := fnv.New64a()
	var buf [16]byte
	buf[0], buf[1], buf[2], buf[3] = byte(m.Size.Width), byte(m.Size.Width>>8), byte(m.Size.Width>>16), byte(m.Size.Width>>24)
	buf[4], buf[5], buf[6], buf[7] = byte(m.Size.Height), byte(m.Size.Height>>8), byte(m.Size.Height>>16), byte(m.Size.Height>>24)
	buf[8], buf[9] = byte(m.BitDepth), byte(m.BitDepth>>8)
	buf[10], buf[11] = byte(m.RefreshRate), byte(m.RefreshRate>>8)
	v := uint64(m.Monitor)
	buf[12], buf[13], buf[14], buf[15] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
	_, _ = h.Write(buf[:])
	var hi [4]byte
	hi[0], hi[1], hi[2], hi[3] = byte(v>>32), byte(v>>40), byte(v>>48), byte(v>>56)
	_, _ = h.Write(hi[:])
	return h.Sum64()
}

// String matches upstream's Debug impl for VideoMode (omitting NativeVideoMode).
func (m VideoMode) String() string {
	return fmt.Sprintf(
		"VideoMode { size: (%d, %d), bit_depth: %d, refresh_rate: %d, monitor: %s }",
		m.Size.Width, m.Size.Height, m.BitDepth, m.RefreshRate, m.Monitor.String(),
	)
}

// ToTaoVideoMode wraps m in a reference-counted tao.VideoMode.
// The caller owns the returned handle and must call Close() when done.
func (m VideoMode) ToTaoVideoMode() tao.VideoMode {
	vm := m
	return tao.NewVideoMode(&videoModeHandle{mode: vm})
}

// videoModeHandle adapts VideoMode to tao.PlatformVideoMode. On Windows,
// DEVMODEW is plain value data with no native object to release, so Close is a
// no-op; reference counting and closed-handle checks live in tao.VideoMode.
type videoModeHandle struct {
	mode VideoMode
}

func (v *videoModeHandle) String() string { return v.mode.String() }
func (v *videoModeHandle) Size() dpi.PhysicalSize {
	return dpi.PhysicalSize{Width: v.mode.Size.Width, Height: v.mode.Size.Height}
}
func (v *videoModeHandle) BitDepth() uint16    { return v.mode.BitDepth }
func (v *videoModeHandle) RefreshRate() uint16 { return v.mode.RefreshRate }
func (v *videoModeHandle) Monitor() tao.MonitorHandle {
	return v.mode.Monitor.ToTaoMonitorHandle()
}
func (v *videoModeHandle) Equal(other tao.PlatformVideoMode) bool {
	o, ok := other.(*videoModeHandle)
	if !ok {
		return false
	}
	return v.mode.Equal(&o.mode)
}
func (v *videoModeHandle) Close() {}

// videoModeFromPlatform extracts a copy of VideoMode from a tao.PlatformVideoMode.
func videoModeFromPlatform(p tao.PlatformVideoMode) (*VideoMode, bool) {
	v, ok := p.(*videoModeHandle)
	if !ok || v == nil {
		return nil, false
	}
	mode := v.mode
	return &mode, true
}

// compareVideoMode orders video modes as tao's RootVideoMode Ord does:
// monitor ascending, then size (width, height), refresh rate, and bit depth
// descending.
func compareVideoMode(a, b VideoMode) int {
	if c := a.Monitor.CompareHandle(b.Monitor); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Size.Width, b.Size.Width); c != 0 {
		return -c
	}
	if c := cmp.Compare(a.Size.Height, b.Size.Height); c != 0 {
		return -c
	}
	if c := cmp.Compare(a.RefreshRate, b.RefreshRate); c != 0 {
		return -c
	}
	return -cmp.Compare(a.BitDepth, b.BitDepth)
}

// MonitorHandle is an HMONITOR.
type MonitorHandle uintptr

// NewMonitorHandle is MonitorHandle::new.
func NewMonitorHandle(hmonitor uintptr) MonitorHandle { return MonitorHandle(hmonitor) }

// Hmonitor is MonitorHandle::hmonitor.
func (m MonitorHandle) Hmonitor() uintptr { return uintptr(m) }

// String matches upstream's Debug impl for MonitorHandle.
func (m MonitorHandle) String() string {
	return fmt.Sprintf("MonitorHandle(%d)", int64(m))
}

// CompareHandle compares two MonitorHandles using signed isize order,
// matching upstream MonitorHandle(isize) Ord.
func (m MonitorHandle) CompareHandle(other MonitorHandle) int {
	return cmp.Compare(int64(m), int64(other))
}

// ToTaoMonitorHandle adapts m to tao.MonitorHandle without breaking slice 0's
// MonitorHandle.Name() string signature.
func (m MonitorHandle) ToTaoMonitorHandle() tao.MonitorHandle {
	return tao.NewMonitorHandle(monitorHandleAdapter{m: m})
}

type monitorHandleAdapter struct {
	m MonitorHandle
}

// Hmonitor is MonitorHandleExtWindows::hmonitor.
func (a monitorHandleAdapter) Hmonitor() uintptr { return a.m.Hmonitor() }

func (a monitorHandleAdapter) String() string       { return a.m.String() }
func (a monitorHandleAdapter) Name() (string, bool) { return a.m.NameOK() }
func (a monitorHandleAdapter) Size() dpi.PhysicalSize {
	s := a.m.Size()
	return dpi.PhysicalSize{Width: s.Width, Height: s.Height}
}
func (a monitorHandleAdapter) Position() dpi.PhysicalPosition {
	p := a.m.Position()
	return dpi.PhysicalPosition{X: p.X, Y: p.Y}
}
func (a monitorHandleAdapter) ScaleFactor() float64 { return a.m.ScaleFactor() }
func (a monitorHandleAdapter) VideoModes() []tao.VideoMode {
	list, err := a.m.VideoModesList()
	if err != nil {
		slog.Error("tao: EnumDisplaySettingsExW returned invalid mode", "monitor", a.m, "err", err)
		return nil
	}
	out := make([]tao.VideoMode, len(list))
	for i := range list {
		out[i] = list[i].ToTaoVideoMode()
	}
	return out
}
func (a monitorHandleAdapter) Equal(other tao.PlatformMonitorHandle) bool {
	o, ok := other.(monitorHandleAdapter)
	return ok && a.m == o.m
}
func (a monitorHandleAdapter) Compare(other tao.PlatformMonitorHandle) int {
	o, ok := other.(monitorHandleAdapter)
	if !ok {
		return -1
	}
	return a.m.CompareHandle(o.m)
}

func monitorHandleFromPlatform(p tao.PlatformMonitorHandle) (MonitorHandle, bool) {
	a, ok := p.(monitorHandleAdapter)
	if !ok {
		return 0, false
	}
	return a.m, true
}

// monitorEnumTable stores active EnumDisplayMonitors callbacks by opaque ID so
// no raw Go pointer ever crosses into LPARAM.
var (
	monitorEnumMu     sync.Mutex
	monitorEnumNextID uintptr
	monitorEnumTable  = make(map[uintptr]func(MonitorHandle) bool)
)

func registerMonitorEnum(fn func(MonitorHandle) bool) uintptr {
	monitorEnumMu.Lock()
	defer monitorEnumMu.Unlock()
	monitorEnumNextID++
	id := monitorEnumNextID
	monitorEnumTable[id] = fn
	return id
}

func unregisterMonitorEnum(id uintptr) {
	monitorEnumMu.Lock()
	defer monitorEnumMu.Unlock()
	delete(monitorEnumTable, id)
}

// dispatchMonitorEnum is called by the package-level monitor_enum_proc
// callback. It recovers panics so a Go panic never unwinds through a native
// Win32 frame.
func dispatchMonitorEnum(id uintptr, monitor MonitorHandle) (cont bool) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("tao: panic in monitor_enum_proc", "recover", r)
			cont = false
		}
	}()
	monitorEnumMu.Lock()
	fn := monitorEnumTable[id]
	monitorEnumMu.Unlock()
	if fn == nil {
		return false
	}
	return fn(monitor)
}

// AvailableMonitors is available_monitors.
func AvailableMonitors() []MonitorHandle {
	var monitors []MonitorHandle
	sys.EnumDisplayMonitors(func(h MonitorHandle) bool {
		monitors = append(monitors, h)
		return true // continue enumeration
	})
	return monitors
}

// PrimaryMonitor is primary_monitor.
func PrimaryMonitor() MonitorHandle {
	return sys.MonitorFromPoint(POINT{X: 0, Y: 0}, MONITOR_DEFAULTTOPRIMARY)
}

func currentMonitor(hwnd HWND) MonitorHandle {
	return sys.MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST)
}

// FromPoint is from_point. Coordinates are converted with Rust `as i32`
// semantics (truncate toward zero, saturate, NaN -> 0).
func FromPoint(x, y float64) (MonitorHandle, bool) {
	h := sys.MonitorFromPoint(POINT{X: castI32(x), Y: castI32(y)}, MONITOR_DEFAULTTONULL)
	if h == 0 {
		return 0, false
	}
	return h, true
}

// castI32 matches Rust `f as i32`: truncate toward zero, saturate at int32
// bounds, and turn NaN into 0.
func castI32(f float64) int32 {
	switch {
	case math.IsNaN(f):
		return 0
	case f >= math.MaxInt32:
		return math.MaxInt32
	case f <= math.MinInt32:
		return math.MinInt32
	default:
		return int32(f)
	}
}

// getMonitorInfo is get_monitor_info.
func getMonitorInfo(hmonitor MonitorHandle) (MONITORINFOEXW, error) {
	info, ok := sys.GetMonitorInfo(hmonitor)
	if !ok {
		return MONITORINFOEXW{}, fmt.Errorf("GetMonitorInfoW failed for monitor %#x", uintptr(hmonitor))
	}
	return info, nil
}

// nativeIdentifier is the device name, NUL terminated for ChangeDisplaySettingsExW.
// Upstream panics when the monitor is gone.
func (m MonitorHandle) nativeIdentifier() ([]uint16, error) {
	info, ok := sys.GetMonitorInfo(m)
	if !ok {
		return nil, fmt.Errorf("monitor %#x is gone", uintptr(m))
	}
	return append(trimNUL(info.SzDevice[:]), 0), nil
}

// Name returns the device name, "" when the monitor is gone.
func (m MonitorHandle) Name() string {
	name, _ := m.NameOK()
	return name
}

// NameOK is MonitorHandle::name: returns ("", false) when the monitor is gone.
func (m MonitorHandle) NameOK() (string, bool) {
	info, err := getMonitorInfo(m)
	if err != nil {
		return "", false
	}
	return string(utf16.Decode(trimNUL(info.SzDevice[:]))), true
}

func trimNUL(s []uint16) []uint16 {
	for i, c := range s {
		if c == 0 {
			return append([]uint16(nil), s[:i]...)
		}
	}
	return append([]uint16(nil), s...)
}

// Size returns the monitor size in physical pixels, zero when it is gone.
func (m MonitorHandle) Size() tao.PhysicalSize {
	info, ok := sys.GetMonitorInfo(m)
	if !ok {
		return tao.PhysicalSize{}
	}
	return tao.PhysicalSize{
		Width:  uint32(info.RcMonitor.Right - info.RcMonitor.Left),
		Height: uint32(info.RcMonitor.Bottom - info.RcMonitor.Top),
	}
}

// Position returns the top left corner in physical pixels, zero when it is gone.
func (m MonitorHandle) Position() tao.PhysicalPosition {
	info, ok := sys.GetMonitorInfo(m)
	if !ok {
		return tao.PhysicalPosition{}
	}
	return tao.PhysicalPosition{X: info.RcMonitor.Left, Y: info.RcMonitor.Top}
}

// DPI is MonitorHandle::dpi.
func (m MonitorHandle) DPI() uint32 {
	if dpi, ok := GetMonitorDPI(m); ok {
		return dpi
	}
	return USER_DEFAULT_SCREEN_DPI
}

// ScaleFactor is MonitorHandle::scale_factor.
func (m MonitorHandle) ScaleFactor() float64 {
	return dpiToScaleFactor(m.DPI())
}

// VideoModesList is MonitorHandle::video_modes. It deduplicates modes using
// upstream's BTreeSet order (monitor ascending; width, height, refresh rate,
// bit depth descending).
//
// Departure from upstream: returns an error if EnumDisplaySettingsExW yields a
// mode missing any of DM_BITSPERPEL | DM_PELSWIDTH | DM_PELSHEIGHT |
// DM_DISPLAYFREQUENCY instead of panicking via assert!.
func (m MonitorHandle) VideoModesList() ([]VideoMode, error) {
	info, err := getMonitorInfo(m)
	if err != nil {
		return nil, nil
	}

	deviceName := append(trimNUL(info.SzDevice[:]), 0)
	const requiredFields = DM_BITSPERPEL | DM_PELSWIDTH | DM_PELSHEIGHT | DM_DISPLAYFREQUENCY

	var modes []VideoMode
	for i := uint32(0); ; i++ {
		mode, ok := sys.EnumDisplaySettingsEx(deviceName, i, 0)
		if !ok {
			break
		}
		if mode.DmFields&requiredFields != requiredFields {
			return nil, fmt.Errorf("EnumDisplaySettingsExW mode %d missing required fields: got %#x, want %#x", i, mode.DmFields, requiredFields)
		}
		modes = append(modes, VideoMode{
			Size:            tao.PhysicalSize{Width: mode.DmPelsWidth, Height: mode.DmPelsHeight},
			BitDepth:        uint16(mode.DmBitsPerPel),
			RefreshRate:     uint16(mode.DmDisplayFrequency),
			Monitor:         m,
			NativeVideoMode: mode,
		})
	}

	// Inserting into a BTreeSet keeps the first of several equal modes, and they can
	// differ in the native mode. So the sort must not change their order.
	slices.SortStableFunc(modes, compareVideoMode)
	modes = slices.CompactFunc(modes, func(a, b VideoMode) bool { return a.Equal(&b) })
	return modes, nil
}
