//go:build linux && !android

// Real purego bindings for libunity (taskbar.go) and GDK display/monitor/seat/
// device functions (monitor.go, util.go). Kept in separate sync.Once loaders
// from gdk_sys_linux.go so a missing library or symbol never disables
// unrelated keyboard/icon calls.
//
// Ownership:
// - gdk_display_get_default, gdk_display_get_monitor,
//   gdk_display_get_primary_monitor, gdk_display_get_monitor_at_point,
//   gdk_display_get_default_seat, gdk_seat_get_pointer, and
//   gdk_monitor_get_model return borrowed pointers owned by GDK; never freed.
// - unity_inspector_get_default is borrowed. The launcher entry transfers full.
//   Use unity.h void setters and 32-bit gboolean, correcting tao's declarations.

package linux

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

type gdkDisplayBindings struct {
	ref                      func(uintptr) uintptr
	unref                    func(uintptr)
	displayGetDefault        func() uintptr
	displayGetNMonitors      func(display uintptr) int32
	displayGetMonitor        func(display uintptr, number int32) uintptr
	displayGetPrimaryMonitor func(display uintptr) uintptr
	displayGetMonitorAtPoint func(display uintptr, x, y int32) uintptr
	monitorGetModel          func(monitor uintptr) *byte
	monitorGetGeometry       func(monitor uintptr, rect *GdkRectangle)
	monitorGetScaleFactor    func(monitor uintptr) int32
	displayGetDefaultSeat    func(display uintptr) uintptr
	seatGetPointer           func(seat uintptr) uintptr
	deviceGetPositionDouble  func(device uintptr, screen *uintptr, x, y *float64)
}

var (
	gdkDispOnce sync.Once
	gdkDispFns  *gdkDisplayBindings
	gdkDispErr  error
)

func loadGDKDisplayLib() (*gdkDisplayBindings, error) {
	gdkDispOnce.Do(func() {
		const lib = "libgdk-3.so.0"
		h, err := purego.Dlopen(lib, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			gdkDispErr = fmt.Errorf("dlopen %s: %w", lib, err)
			return
		}
		var b gdkDisplayBindings
		syms := []struct {
			fn   any
			name string
		}{
			{&b.ref, "g_object_ref"}, {&b.unref, "g_object_unref"},
			{&b.displayGetDefault, "gdk_display_get_default"},
			{&b.displayGetNMonitors, "gdk_display_get_n_monitors"},
			{&b.displayGetMonitor, "gdk_display_get_monitor"},
			{&b.displayGetPrimaryMonitor, "gdk_display_get_primary_monitor"},
			{&b.displayGetMonitorAtPoint, "gdk_display_get_monitor_at_point"},
			{&b.monitorGetModel, "gdk_monitor_get_model"},
			{&b.monitorGetGeometry, "gdk_monitor_get_geometry"},
			{&b.monitorGetScaleFactor, "gdk_monitor_get_scale_factor"},
			{&b.displayGetDefaultSeat, "gdk_display_get_default_seat"},
			{&b.seatGetPointer, "gdk_seat_get_pointer"},
			{&b.deviceGetPositionDouble, "gdk_device_get_position_double"},
		}
		for _, s := range syms {
			if err := registerSym(s.fn, h, lib, s.name); err != nil {
				_ = purego.Dlclose(h)
				gdkDispErr = err
				return
			}
		}
		gdkDispFns = &b
	})
	return gdkDispFns, gdkDispErr
}

// GDKDisplayLoadError reports any failure loading GDK display/monitor/seat symbols.
func GDKDisplayLoadError() error {
	_, err := loadGDKDisplayLib()
	return err
}

func goStringFromC(p *byte) (string, bool) {
	if p == nil {
		return "", false
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n)), true
}

func (p *puregoGDKDisplay) Ref(v uintptr)   { p.f.ref(v) }
func (p *puregoGDKDisplay) Unref(v uintptr) { p.f.unref(v) }

// PuregoGDKDisplaySys returns a GdkDisplaySys backed by libgdk-3.so.0 via purego.
func PuregoGDKDisplaySys() (GdkDisplaySys, error) {
	f, err := loadGDKDisplayLib()
	if err != nil {
		return nil, err
	}
	return &puregoGDKDisplay{f: f}, nil
}

type puregoGDKDisplay struct{ f *gdkDisplayBindings }

func (p *puregoGDKDisplay) GdkDisplayGetDefault() uintptr {
	return p.f.displayGetDefault()
}
func (p *puregoGDKDisplay) GdkDisplayGetNMonitors(display uintptr) int32 {
	if display == 0 {
		return 0
	}
	return p.f.displayGetNMonitors(display)
}
func (p *puregoGDKDisplay) GdkDisplayGetMonitor(display uintptr, number int32) uintptr {
	if display == 0 {
		return 0
	}
	return p.f.displayGetMonitor(display, number)
}
func (p *puregoGDKDisplay) GdkDisplayGetPrimaryMonitor(display uintptr) uintptr {
	if display == 0 {
		return 0
	}
	return p.f.displayGetPrimaryMonitor(display)
}
func (p *puregoGDKDisplay) GdkDisplayGetMonitorAtPoint(display uintptr, x, y int32) uintptr {
	if display == 0 {
		return 0
	}
	return p.f.displayGetMonitorAtPoint(display, x, y)
}
func (p *puregoGDKDisplay) GdkMonitorGetModel(monitor uintptr) (string, bool) {
	if monitor == 0 {
		return "", false
	}
	return goStringFromC(p.f.monitorGetModel(monitor))
}
func (p *puregoGDKDisplay) GdkMonitorGetGeometry(monitor uintptr) GdkRectangle {
	var r GdkRectangle
	if monitor == 0 {
		return r
	}
	p.f.monitorGetGeometry(monitor, &r)
	return r
}
func (p *puregoGDKDisplay) GdkMonitorGetScaleFactor(monitor uintptr) float64 {
	if monitor == 0 {
		return 1.0
	}
	return float64(p.f.monitorGetScaleFactor(monitor))
}

func (u *unityBindings) Unref(v uintptr) { u.unref(v) }

type unityBindings struct {
	unref              func(uintptr)
	entryForDesktopID  func(id string) uintptr
	inspectorDefault   func() uintptr
	inspectorIsRunning func(inspector uintptr) int32
	setProgress        func(entry uintptr, value float64)
	setProgressVisible func(entry uintptr, visible int32)
	setCount           func(entry uintptr, value int64)
	setCountVisible    func(entry uintptr, visible int32)
}

func (u *unityBindings) InspectorGetDefault() uintptr { return u.inspectorDefault() }
func (u *unityBindings) InspectorGetUnityRunning(insp uintptr) bool {
	return u.inspectorIsRunning(insp) == 1
}
func (u *unityBindings) LauncherEntryGetForDesktopID(id string) uintptr {
	return u.entryForDesktopID(id)
}
func (u *unityBindings) SetProgress(entry uintptr, value float64) {
	u.setProgress(entry, value)
}
func (u *unityBindings) SetProgressVisible(entry uintptr, visible int32) {
	u.setProgressVisible(entry, visible)
}
func (u *unityBindings) SetCount(entry uintptr, value int64) {
	u.setCount(entry, value)
}
func (u *unityBindings) SetCountVisible(entry uintptr, visible int32) {
	u.setCountVisible(entry, visible)
}

var (
	unityOnce sync.Once
	unityVal  *unityBindings
	unityErr  error
)

// PuregoUnityLoader tries libunity.so.4, libunity.so.6, and libunity.so.9 in
// exact upstream order, returning an error listing all attempted libraries if
// none can be opened or resolved.
func PuregoUnityLoader() (UnityLib, error) {
	unityOnce.Do(func() {
		var errs []string
		for _, lib := range UnityLibNames {
			h, err := purego.Dlopen(lib, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", lib, err))
				continue
			}
			var b unityBindings
			syms := []struct {
				fn   any
				name string
			}{
				{&b.unref, "g_object_unref"},
				{&b.entryForDesktopID, "unity_launcher_entry_get_for_desktop_id"},
				{&b.inspectorDefault, "unity_inspector_get_default"},
				{&b.inspectorIsRunning, "unity_inspector_get_unity_running"},
				{&b.setProgress, "unity_launcher_entry_set_progress"},
				{&b.setProgressVisible, "unity_launcher_entry_set_progress_visible"},
				{&b.setCount, "unity_launcher_entry_set_count"},
				{&b.setCountVisible, "unity_launcher_entry_set_count_visible"},
			}
			symFailed := false
			for _, s := range syms {
				if err := registerSym(s.fn, h, lib, s.name); err != nil {
					errs = append(errs, err.Error())
					symFailed = true
					break
				}
			}
			if symFailed {
				_ = purego.Dlclose(h)
			} else {
				unityVal = &b
				return
			}
		}
		unityErr = fmt.Errorf("libunity unavailable (%s)", strings.Join(errs, "; "))
	})
	if unityErr != nil {
		return nil, unityErr
	}
	return unityVal, nil
}
