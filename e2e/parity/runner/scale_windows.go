//go:build windows

package main

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

// Hosted runners have one display, so a window cannot be moved to a monitor
// with another scale. Changing the scale of that display reaches the app the
// same way: WM_DPICHANGED with a new suggested rectangle.
//
// The Settings app does this through two undocumented DisplayConfig device-info
// types (-3 reads the scale step, -4 sets it relative to the recommended one).

type displayPathInfo struct {
	sourceAdapter [2]uint32
	sourceID      uint32
	_             [60]byte
}

var (
	pGetDisplayConfigBufferSizes = user32.NewProc("GetDisplayConfigBufferSizes")
	pQueryDisplayConfig          = user32.NewProc("QueryDisplayConfig")
	pDisplayConfigGetDeviceInfo  = user32.NewProc("DisplayConfigGetDeviceInfo")
	pDisplayConfigSetDeviceInfo  = user32.NewProc("DisplayConfigSetDeviceInfo")
)

type scaleGet struct {
	typ, size       int32
	adapter         [2]uint32
	id              uint32
	min, cur, limit int32
}

type scaleSet struct {
	typ, size int32
	adapter   [2]uint32
	id        uint32
	rel       int32
}

// changeScale raises the display scale by one step and returns how to put it
// back; that function checks that the old scale is really in effect.
func changeScale() (func() error, error) {
	const onlyActive = 2
	var paths, modes uint32
	if rc := call(pGetDisplayConfigBufferSizes, onlyActive, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&modes))); rc != 0 || paths == 0 {
		return nil, fmt.Errorf("the display scale cannot be changed: GetDisplayConfigBufferSizes returned %d with %d paths", rc, paths)
	}
	if size := unsafe.Sizeof(displayPathInfo{}); size != 72 {
		return nil, fmt.Errorf("DISPLAYCONFIG_PATH_INFO is %d bytes here, want 72", size)
	}
	pathBuf := make([]displayPathInfo, paths)
	modeBuf := make([][64]byte, modes)
	if rc := call(pQueryDisplayConfig, onlyActive, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&pathBuf[0])),
		uintptr(unsafe.Pointer(&modes)), uintptr(unsafe.Pointer(&modeBuf[0])), 0); rc != 0 {
		return nil, fmt.Errorf("the display scale cannot be changed: QueryDisplayConfig: %w", syscall.Errno(rc))
	}
	read := func() (scaleGet, error) {
		g := scaleGet{typ: -3, adapter: pathBuf[0].sourceAdapter, id: pathBuf[0].sourceID}
		g.size = int32(unsafe.Sizeof(g))
		if rc := call(pDisplayConfigGetDeviceInfo, uintptr(unsafe.Pointer(&g))); rc != 0 {
			return g, fmt.Errorf("the display does not report scale steps: %w", syscall.Errno(rc))
		}
		return g, nil
	}
	get, err := read()
	if err != nil {
		return nil, err
	}
	if get.limit <= get.cur {
		return nil, constraint{fmt.Sprintf("the display offers no larger scale (steps %d to %d, current %d)", get.min, get.limit, get.cur)}
	}
	set := func(rel int32) error {
		s := scaleSet{typ: -4, adapter: get.adapter, id: get.id, rel: rel}
		s.size = int32(unsafe.Sizeof(s))
		if rc := call(pDisplayConfigSetDeviceInfo, uintptr(unsafe.Pointer(&s))); rc != 0 {
			return fmt.Errorf("set display scale: %w", syscall.Errno(rc))
		}
		time.Sleep(1500 * time.Millisecond)
		return nil
	}
	restore := func() error {
		if err := set(get.cur); err != nil {
			return err
		}
		now, err := read()
		if err == nil && now.cur != get.cur {
			err = fmt.Errorf("the display is at scale step %d, want %d", now.cur, get.cur)
		}
		return err
	}
	return restore, set(get.cur + 1)
}

// toMainDisplay has nothing to do: the display itself changes its scale.
func (r *run) toMainDisplay() error { return nil }

type winMonitorInfoEx struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
	szDevice  [32]uint16
}

type sourceDeviceName struct {
	typ, size int32
	adapter   [2]uint32
	id        uint32
	name      [32]uint16
}

var (
	shcore            = syscall.NewLazyDLL("shcore.dll")
	pEnumDisplayMons  = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfoW  = user32.NewProc("GetMonitorInfoW")
	pGetDpiForMonitor = shcore.NewProc("GetDpiForMonitor")
)

type winMon struct {
	device  string
	primary bool
	rect    winRect
	dpi     uint32
}

func enumWinMonitors() []winMon {
	var mons []winMon
	cb := syscall.NewCallback(func(hMon, hdc, lprc, dwData uintptr) uintptr {
		mi := winMonitorInfoEx{cbSize: uint32(unsafe.Sizeof(winMonitorInfoEx{}))}
		if call(pGetMonitorInfoW, hMon, uintptr(unsafe.Pointer(&mi))) == 0 {
			return 1
		}
		var dx, dy uint32
		_ = call(pGetDpiForMonitor, hMon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy)))
		mons = append(mons, winMon{
			device:  syscall.UTF16ToString(mi.szDevice[:]),
			primary: mi.dwFlags&1 != 0,
			rect:    mi.rcMonitor,
			dpi:     dx,
		})
		return 1
	})
	_ = call(pEnumDisplayMons, 0, 0, cb, 0)
	return mons
}

// addSecondDisplay expects a second active monitor (for example Virtual Display
// Driver on a disposable CI runner), raises its scale by one step while leaving
// the primary monitor unchanged, and returns a restore function.
func addSecondDisplay() (displayRect, displayRect, func() error, error) {
	const onlyActive = 2
	var paths, modes uint32
	if rc := call(pGetDisplayConfigBufferSizes, onlyActive, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&modes))); rc != 0 || paths < 2 {
		return displayRect{}, displayRect{}, nil, constraint{fmt.Sprintf("hosted Windows runner has %d active display path(s), need 2", paths)}
	}
	if size := unsafe.Sizeof(displayPathInfo{}); size != 72 {
		return displayRect{}, displayRect{}, nil, fmt.Errorf("DISPLAYCONFIG_PATH_INFO is %d bytes here, want 72", size)
	}
	pathBuf := make([]displayPathInfo, paths)
	modeBuf := make([][64]byte, modes)
	if rc := call(pQueryDisplayConfig, onlyActive, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&pathBuf[0])),
		uintptr(unsafe.Pointer(&modes)), uintptr(unsafe.Pointer(&modeBuf[0])), 0); rc != 0 {
		return displayRect{}, displayRect{}, nil, fmt.Errorf("QueryDisplayConfig: %w", syscall.Errno(rc))
	}
	mons := enumWinMonitors()
	if len(mons) < 2 {
		return displayRect{}, displayRect{}, nil, constraint{fmt.Sprintf("hosted Windows runner has %d monitor(s), need 2", len(mons))}
	}
	var primary, second *winMon
	for i := range mons {
		if mons[i].primary && primary == nil {
			primary = &mons[i]
		} else if !mons[i].primary && second == nil {
			second = &mons[i]
		}
	}
	if primary == nil || second == nil {
		return displayRect{}, displayRect{}, nil, constraint{"could not identify primary and secondary monitors"}
	}
	var secondPath *displayPathInfo
	for i := range pathBuf[:paths] {
		n := sourceDeviceName{typ: 1, size: int32(unsafe.Sizeof(sourceDeviceName{})), adapter: pathBuf[i].sourceAdapter, id: pathBuf[i].sourceID}
		if call(pDisplayConfigGetDeviceInfo, uintptr(unsafe.Pointer(&n))) == 0 && syscall.UTF16ToString(n.name[:]) == second.device {
			secondPath = &pathBuf[i]
			break
		}
	}
	if secondPath == nil {
		return displayRect{}, displayRect{}, nil, fmt.Errorf("no active display config path matches secondary monitor %s", second.device)
	}
	read := func() (scaleGet, error) {
		g := scaleGet{typ: -3, adapter: secondPath.sourceAdapter, id: secondPath.sourceID}
		g.size = int32(unsafe.Sizeof(g))
		if rc := call(pDisplayConfigGetDeviceInfo, uintptr(unsafe.Pointer(&g))); rc != 0 {
			return g, fmt.Errorf("DisplayConfigGetDeviceInfo(%s): %w", second.device, syscall.Errno(rc))
		}
		return g, nil
	}
	get, err := read()
	if err != nil {
		return displayRect{}, displayRect{}, nil, err
	}
	set := func(rel int32) error {
		s := scaleSet{typ: -4, adapter: get.adapter, id: get.id, rel: rel}
		s.size = int32(unsafe.Sizeof(s))
		if rc := call(pDisplayConfigSetDeviceInfo, uintptr(unsafe.Pointer(&s))); rc != 0 {
			return fmt.Errorf("set display scale for %s: %w", second.device, syscall.Errno(rc))
		}
		return nil
	}
	toRect := func(r winRect) displayRect {
		return displayRect{X: float64(r.L), Y: float64(r.T), W: float64(r.R - r.L), H: float64(r.B - r.T)}
	}
	if second.dpi == primary.dpi {
		if get.limit <= get.cur {
			return displayRect{}, displayRect{}, nil, constraint{fmt.Sprintf("secondary display %s offers no larger scale (steps %d..%d, cur %d)", second.device, get.min, get.limit, get.cur)}
		}
		if err := set(get.cur + 1); err != nil {
			return displayRect{}, displayRect{}, nil, err
		}
		restore := func() error {
			err := set(get.cur)
			time.Sleep(1500 * time.Millisecond)
			return err
		}
		settled := false
		for range 50 {
			for _, m := range enumWinMonitors() {
				if m.device == second.device && m.dpi != primary.dpi {
					settled = true
					break
				}
			}
			if settled {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !settled {
			return displayRect{}, displayRect{}, restore, fmt.Errorf("secondary display %s DPI did not change from %d", second.device, primary.dpi)
		}
		time.Sleep(1500 * time.Millisecond)
		return toRect(primary.rect), toRect(second.rect), restore, nil
	}
	return toRect(primary.rect), toRect(second.rect), func() error { return nil }, nil
}
