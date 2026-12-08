//go:build windows

package windows

import (
	"fmt"
	"math"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
)

const (
	monitorDefaultToNull    = 0
	monitorDefaultToPrimary = 1
	mdtEffectiveDPI         = 0
)

var (
	procMonitorFromPoint    = user32DLL.NewProc("MonitorFromPoint")
	procEnumDisplayMonitors = user32DLL.NewProc("EnumDisplayMonitors")
	procGetDpiForMonitor    = shcoreDLL.NewProc("GetDpiForMonitor")

	enumMonitorsMu       sync.Mutex
	enumMonitorsFound    []uintptr
	enumMonitorsCallback = syscall.NewCallback(func(hMon, _, _, _ uintptr) uintptr {
		enumMonitorsFound = append(enumMonitorsFound, hMon)
		return 1
	})
)

// monitorInfoEx is MONITORINFOEXW.
type monitorInfoEx struct {
	MONITORINFO
	device [32]uint16
}

// pointArg packs a POINT for a by-value argument.
func pointArg(x, y int32) uintptr {
	return uintptr(uint32(x)) | uintptr(uint32(y))<<32
}

func monitorScale(hMon uintptr) float64 {
	if procGetDpiForMonitor.Find() != nil {
		return 1
	}
	var dx, dy uint32
	if hr, _, _ := procGetDpiForMonitor.Call(hMon, mdtEffectiveDPI, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); hr != 0 || dx == 0 {
		return 1
	}
	return float64(dx) / 96
}

// monitorFromRects builds Tauri's Monitor from GetMonitorInfoW rectangles,
// which are already physical pixels with the primary display's top-left at
// the origin (tao and tauri-runtime-wry read the same fields).
func monitorFromRects(name string, monitor, work RECT, scale float64) core.Monitor {
	m := core.Monitor{
		Position: core.MonitorPos{X: monitor.Left, Y: monitor.Top},
		Size:     core.MonitorSize{Width: uint32(monitor.Right - monitor.Left), Height: uint32(monitor.Bottom - monitor.Top)},
		WorkArea: core.MonitorRect{
			Position: core.MonitorPos{X: work.Left, Y: work.Top},
			Size:     core.MonitorSize{Width: uint32(work.Right - work.Left), Height: uint32(work.Bottom - work.Top)},
		},
		ScaleFactor: scale,
	}
	if name != "" {
		m.Name = &name
	}
	return m
}

func describeMonitor(hMon uintptr) (core.Monitor, error) {
	mi := monitorInfoEx{MONITORINFO: MONITORINFO{CbSize: uint32(unsafe.Sizeof(monitorInfoEx{}))}}
	if ok, _, e := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return core.Monitor{}, fmt.Errorf("GetMonitorInfoW: %v", e)
	}
	return monitorFromRects(syscall.UTF16ToString(mi.device[:]), mi.RcMonitor, mi.RcWork, monitorScale(hMon)), nil
}

func describeMonitorPtr(hMon uintptr) (*core.Monitor, error) {
	if hMon == 0 {
		return nil, nil
	}
	m, err := describeMonitor(hMon)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// AvailableMonitors implements plugin.MonitorController (EnumDisplayMonitors).
func (a *App) AvailableMonitors() ([]core.Monitor, error) {
	enumMonitorsMu.Lock()
	enumMonitorsFound = nil
	ok, _, e := procEnumDisplayMonitors.Call(0, 0, enumMonitorsCallback, 0)
	handles := enumMonitorsFound
	enumMonitorsFound = nil
	enumMonitorsMu.Unlock()
	if ok == 0 {
		return nil, fmt.Errorf("EnumDisplayMonitors: %v", e)
	}
	out := make([]core.Monitor, 0, len(handles))
	for _, h := range handles {
		m, err := describeMonitor(h)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// PrimaryMonitor implements plugin.MonitorController.
func (a *App) PrimaryMonitor() (*core.Monitor, error) {
	h, _, _ := procMonitorFromPoint.Call(pointArg(0, 0), monitorDefaultToPrimary)
	return describeMonitorPtr(h)
}

// MonitorFromPoint implements plugin.MonitorController: the monitor containing
// the physical point, or nil (MONITOR_DEFAULTTONULL, as tao).
func (a *App) MonitorFromPoint(x, y float64) (*core.Monitor, error) {
	if x < math.MinInt32 || x > math.MaxInt32 || y < math.MinInt32 || y > math.MaxInt32 {
		return nil, nil
	}
	h, _, _ := procMonitorFromPoint.Call(pointArg(int32(x), int32(y)), monitorDefaultToNull)
	return describeMonitorPtr(h)
}

// CurrentMonitor implements plugin.MonitorController: the monitor nearest the
// window (MonitorFromWindow, MONITOR_DEFAULTTONEAREST, as tao).
func (a *App) CurrentMonitor(label string) (*core.Monitor, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return nil, fmt.Errorf("window %q not found", label)
	}
	w.mu.Lock()
	hwnd, closed := w.hwnd, w.closed
	w.mu.Unlock()
	if closed || hwnd == 0 {
		return nil, ErrWindowClosed
	}
	h, _, _ := procMonitorFromWindow.Call(hwnd, MONITOR_DEFAULTTONEAREST)
	return describeMonitorPtr(h)
}
