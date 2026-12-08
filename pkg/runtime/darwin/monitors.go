//go:build darwin

package darwin

import (
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

var (
	cgOnce                 sync.Once
	cgDisplayModelNumber   func(display uint32) uint32
	errNoMonitorScreenInfo = errors.New("darwin: NSScreen has no screens")
)

func loadCoreGraphics() {
	cgOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&cgDisplayModelNumber, lib, "CGDisplayModelNumber")
	})
}

// screenInfo is one NSScreen in AppKit points (bottom-left origin).
type screenInfo struct {
	displayID uint32
	frame     objc.NSRect
	visible   objc.NSRect
	scale     float64
}

// roundPhysical converts points to physical pixels with Rust's f64::round, as
// tauri's dpi crate does.
func roundPhysical(points, scale float64) float64 { return math.Round(points * scale) }

// monitorFromScreen builds Tauri's Monitor from an NSScreen, following tao
// (position and size from the display bounds, top-left origin of the primary
// display) and tauri-runtime-wry (work area from visibleFrame).
func monitorFromScreen(s screenInfo, primaryHeight float64, name *string) core.Monitor {
	scale := s.scale
	if scale <= 0 {
		scale = 1
	}
	// Top-left logical position, as CGDisplayBounds reports it.
	x := s.frame.Origin.X
	y := primaryHeight - (s.frame.Origin.Y + s.frame.Size.Height)
	workX := x + (s.visible.Origin.X - s.frame.Origin.X)
	workY := y + (s.frame.Origin.Y + s.frame.Size.Height) - (s.visible.Origin.Y + s.visible.Size.Height)
	return core.Monitor{
		Name:     name,
		Position: core.MonitorPos{X: int32(roundPhysical(x, scale)), Y: int32(roundPhysical(y, scale))},
		Size:     core.MonitorSize{Width: uint32(roundPhysical(s.frame.Size.Width, scale)), Height: uint32(roundPhysical(s.frame.Size.Height, scale))},
		WorkArea: core.MonitorRect{
			Position: core.MonitorPos{X: int32(roundPhysical(workX, scale)), Y: int32(roundPhysical(workY, scale))},
			Size:     core.MonitorSize{Width: uint32(roundPhysical(s.visible.Size.Width, scale)), Height: uint32(roundPhysical(s.visible.Size.Height, scale))},
		},
		ScaleFactor: scale,
	}
}

// containsPoint is CGRectContainsPoint on the screen's top-left point bounds.
func (s screenInfo) containsPoint(primaryHeight, px, py float64) bool {
	x := s.frame.Origin.X
	y := primaryHeight - (s.frame.Origin.Y + s.frame.Size.Height)
	return px >= x && px < x+s.frame.Size.Width && py >= y && py < y+s.frame.Size.Height
}

func screenInfoOnMain(screen pureobjc.ID) screenInfo {
	info := screenInfo{
		frame:   objc.SendRect(screen, objc.Sel("frame")),
		visible: objc.SendRect(screen, objc.Sel("visibleFrame")),
		scale:   objc.SendFloat64(screen, objc.Sel("backingScaleFactor")),
	}
	desc := screen.Send(objc.Sel("deviceDescription"))
	if num := desc.Send(objc.Sel("objectForKey:"), objc.NSString("NSScreenNumber")); num != 0 {
		info.displayID = uint32(objc.SendUintptr(num, objc.Sel("unsignedIntValue")))
	}
	return info
}

// screensOnMain returns every NSScreen; screens[0] holds the menu bar and is
// the primary display (CGMainDisplayID). Main thread.
func screensOnMain() ([]screenInfo, error) {
	arr := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
	n := uintptr(0)
	if arr != 0 {
		n = objc.SendUintptr(arr, objc.Sel("count"))
	}
	if n == 0 {
		return nil, errNoMonitorScreenInfo
	}
	out := make([]screenInfo, 0, n)
	for i := uintptr(0); i < n; i++ {
		out = append(out, screenInfoOnMain(arr.Send(objc.Sel("objectAtIndex:"), i)))
	}
	return out, nil
}

// monitorName is tao's macOS name: "Monitor #<CGDisplayModelNumber>".
func monitorName(displayID uint32) *string {
	loadCoreGraphics()
	if cgDisplayModelNumber == nil {
		return nil
	}
	name := fmt.Sprintf("Monitor #%d", cgDisplayModelNumber(displayID))
	return &name
}

func toMonitor(s screenInfo, primaryHeight float64) core.Monitor {
	return monitorFromScreen(s, primaryHeight, monitorName(s.displayID))
}

// AvailableMonitors implements plugin.MonitorController.
func (a *App) AvailableMonitors() ([]core.Monitor, error) {
	var (
		out []core.Monitor
		err error
	)
	objc.DispatchMainSync(func() {
		var screens []screenInfo
		if screens, err = screensOnMain(); err != nil {
			return
		}
		ph := screens[0].frame.Size.Height
		for _, s := range screens {
			out = append(out, toMonitor(s, ph))
		}
	})
	return out, err
}

// PrimaryMonitor implements plugin.MonitorController.
func (a *App) PrimaryMonitor() (*core.Monitor, error) {
	var (
		m   *core.Monitor
		err error
	)
	objc.DispatchMainSync(func() {
		var screens []screenInfo
		if screens, err = screensOnMain(); err != nil {
			return
		}
		v := toMonitor(screens[0], screens[0].frame.Size.Height)
		m = &v
	})
	return m, err
}

// MonitorFromPoint implements plugin.MonitorController. Like tao, the point is
// tested against the display bounds in points with a top-left origin.
func (a *App) MonitorFromPoint(x, y float64) (*core.Monitor, error) {
	var (
		m   *core.Monitor
		err error
	)
	objc.DispatchMainSync(func() {
		var screens []screenInfo
		if screens, err = screensOnMain(); err != nil {
			return
		}
		ph := screens[0].frame.Size.Height
		for _, s := range screens {
			if s.containsPoint(ph, x, y) {
				v := toMonitor(s, ph)
				m = &v
				return
			}
		}
	})
	return m, err
}

// CurrentMonitor implements plugin.MonitorController: the screen the window
// is on (NSWindow screen), or nil when it is on none.
func (a *App) CurrentMonitor(label string) (*core.Monitor, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return nil, fmt.Errorf("window %q not found", label)
	}
	var (
		m      *core.Monitor
		errOut error
	)
	err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		screen := nsWin.Send(objc.Sel("screen"))
		if screen == 0 {
			return
		}
		screens, err := screensOnMain()
		if err != nil {
			errOut = err
			return
		}
		v := toMonitor(screenInfoOnMain(screen), screens[0].frame.Size.Height)
		m = &v
	})
	if err != nil {
		return nil, err
	}
	return m, errOut
}
