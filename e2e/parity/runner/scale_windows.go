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
