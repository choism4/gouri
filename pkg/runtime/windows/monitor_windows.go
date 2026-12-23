//go:build windows

package windows

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

func monitorInfoFromHandle(hMon uintptr) (*core.MonitorInfo, bool) {
	if hMon == 0 {
		return nil, false
	}
	var mi MONITORINFOEXW
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	ok, _, _ := syswin32.ProcGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	if ok == 0 {
		return nil, false
	}
	var namePtr *string
	if name := syswin32.UTF16SliceToString(mi.SzDevice[:]); name != "" {
		namePtr = &name
	}
	scale := ScaleFactorFromDPI(syswin32.GetMonitorDPI(hMon))
	info := &core.MonitorInfo{
		Name: namePtr,
		Position: core.MonitorPosition{
			X: int(mi.RcMonitor.Left),
			Y: int(mi.RcMonitor.Top),
		},
		Size: core.MonitorSize{
			Width:  int(mi.RcMonitor.Right - mi.RcMonitor.Left),
			Height: int(mi.RcMonitor.Bottom - mi.RcMonitor.Top),
		},
		WorkArea: core.MonitorWorkArea{
			Position: core.MonitorPosition{
				X: int(mi.RcWork.Left),
				Y: int(mi.RcWork.Top),
			},
			Size: core.MonitorSize{
				Width:  int(mi.RcWork.Right - mi.RcWork.Left),
				Height: int(mi.RcWork.Bottom - mi.RcWork.Top),
			},
		},
		ScaleFactor: scale,
	}
	return info, true
}

var (
	enumMonitorsOnce sync.Once
	enumMonitorsCB   uintptr
	enumMonitorsMu   sync.Mutex
	enumMonitorsList []core.MonitorInfo
)

func ensureEnumMonitorsCallback() uintptr {
	enumMonitorsOnce.Do(func() {
		enumMonitorsCB = syscall.NewCallback(func(hMon, _, _, _ uintptr) uintptr {
			if info, ok := monitorInfoFromHandle(hMon); ok && info != nil {
				enumMonitorsList = append(enumMonitorsList, *info)
			}
			return 1 // continue enumeration
		})
	})
	return enumMonitorsCB
}

// CurrentMonitor returns the display currently hosting the window matching label.
func (a *App) CurrentMonitor(label string) (*core.MonitorInfo, error) {
	if a == nil {
		return nil, fmt.Errorf("window %q not found", label)
	}
	w, err := a.resolveTargetWindow(nil, label)
	if err != nil {
		return nil, err
	}
	hwnd := w.HWND()
	if hwnd == 0 {
		return nil, ErrWindowClosed
	}
	var out *core.MonitorInfo
	err = a.dispatchMainSync(func() {
		hMon, _, _ := syswin32.ProcMonitorFromWindow.Call(hwnd, MONITOR_DEFAULTTONEAREST)
		if info, ok := monitorInfoFromHandle(hMon); ok {
			out = info
		}
	})
	return out, err
}

// PrimaryMonitor returns the primary Win32 display monitor.
func (a *App) PrimaryMonitor() (*core.MonitorInfo, error) {
	var out *core.MonitorInfo
	err := a.dispatchMainSync(func() {
		// Point (0, 0) is always on the primary monitor in Win32 virtual screen coordinates.
		hMon, _, _ := syswin32.ProcMonitorFromPoint.Call(0, MONITOR_DEFAULTTONEAREST)
		if info, ok := monitorInfoFromHandle(hMon); ok {
			out = info
		}
	})
	return out, err
}

// AvailableMonitors returns all connected Win32 display monitors.
func (a *App) AvailableMonitors() ([]core.MonitorInfo, error) {
	var out []core.MonitorInfo
	err := a.dispatchMainSync(func() {
		enumMonitorsMu.Lock()
		enumMonitorsList = nil
		_, _, _ = syswin32.ProcEnumDisplayMonitors.Call(0, 0, ensureEnumMonitorsCallback(), 0)
		out = append([]core.MonitorInfo(nil), enumMonitorsList...)
		enumMonitorsList = nil
		enumMonitorsMu.Unlock()
	})
	return out, err
}

// MonitorFromPoint returns the display monitor containing physical point (x, y).
func (a *App) MonitorFromPoint(x, y float64) (*core.MonitorInfo, error) {
	var out *core.MonitorInfo
	err := a.dispatchMainSync(func() {
		// Win32 POINT (two int32 values) is packed into one 64-bit register on x64/arm64.
		ptPacked := uintptr(uint64(uint32(int32(x))) | (uint64(uint32(int32(y))) << 32))
		hMon, _, _ := syswin32.ProcMonitorFromPoint.Call(ptPacked, MONITOR_DEFAULTTONULL)
		if info, ok := monitorInfoFromHandle(hMon); ok {
			out = info
		}
	})
	return out, err
}
