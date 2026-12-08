//go:build darwin

package darwin

import (
	"fmt"
	"sync"
	"time"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

// ShowApp is @tauri-apps/api/app show(): NSApp unhide: (tao), which shows
// the application's windows again without focusing a particular one.
func (a *App) ShowApp() error {
	objc.DispatchMainSync(func() { sharedApplication().Send(objc.Sel("unhide:"), uintptr(0)) })
	return nil
}

// HideApp is @tauri-apps/api/app hide(): NSApp hide: (tao).
func (a *App) HideApp() error {
	objc.DispatchMainSync(func() { sharedApplication().Send(objc.Sel("hide:"), uintptr(0)) })
	return nil
}

// IsAppHidden reports NSApp isHidden.
func (a *App) IsAppHidden() bool {
	var hidden bool
	objc.DispatchMainSync(func() { hidden = objc.SendBool(sharedApplication(), objc.Sel("isHidden")) })
	return hidden
}

// dockShowTimeout is tao's DOCK_SHOW_TIMEOUT: a Dock hide within this long
// of a Dock show is ignored, because the asynchronous foreground transform
// may still be running and a hide/show/hide/show burst leaves extra Dock
// icons behind.
const dockShowTimeout = time.Second

const (
	kCurrentProcess                          = 2
	kProcessTransformToForegroundApplication = int32(1)
	kProcessTransformToUIElementApplication  = int32(4)
)

type processSerialNumber struct {
	high, low uint32
}

var (
	transformProcessTypeOnce sync.Once
	transformProcessTypeFn   func(psn *processSerialNumber, transformState int32) int32
	transformProcessTypeErr  error
)

func transformProcessType() (func(*processSerialNumber, int32) int32, error) {
	transformProcessTypeOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			transformProcessTypeErr = fmt.Errorf("darwin: dlopen ApplicationServices: %w", err)
			return
		}
		purego.RegisterLibFunc(&transformProcessTypeFn, lib, "TransformProcessType")
	})
	return transformProcessTypeFn, transformProcessTypeErr
}

// dockState is tao's last_dock_show.
type dockState struct {
	mu       sync.Mutex
	lastShow time.Time
}

// SetDockVisibility is setDockVisibility, as tao and Tauri do it. Showing
// transforms the process to a foreground application and records the time.
// Hiding is ignored within dockShowTimeout of a show; otherwise every window
// gets setCanHide:NO, so the windows stay on screen while the app becomes a
// UI element, and the process is transformed to a UI element (no Dock icon).
// Like tao, a failing TransformProcessType status is not an error (it is
// logged). Like Tauri's set_dock_visibility command, the window that was
// focused before is focused again afterwards.
func (a *App) SetDockVisibility(visible bool) error {
	transform, err := transformProcessType()
	if err != nil {
		return err
	}
	a.dock.mu.Lock()
	defer a.dock.mu.Unlock()
	psn := processSerialNumber{high: 0, low: kCurrentProcess}
	if !visible && !a.dock.lastShow.IsZero() && time.Since(a.dock.lastShow) < dockShowTimeout {
		return nil
	}
	if visible {
		a.dock.lastShow = time.Now()
	}
	var status int32
	objc.DispatchMainSync(func() {
		app := sharedApplication()
		focused := app.Send(objc.Sel("keyWindow"))
		if visible {
			status = transform(&psn, kProcessTransformToForegroundApplication)
		} else {
			windows := app.Send(objc.Sel("windows"))
			count := objc.SendUintptr(windows, objc.Sel("count"))
			for i := uintptr(0); i < count; i++ {
				windows.Send(objc.Sel("objectAtIndex:"), i).Send(objc.Sel("setCanHide:"), false)
			}
			status = transform(&psn, kProcessTransformToUIElementApplication)
		}
		// retain focus (Tauri: focused_window.set_focus())
		if focused != 0 {
			focused.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0))
			if !a.smokeTest {
				app.Send(objc.Sel("activateIgnoringOtherApps:"), true)
			}
		}
	})
	if status != 0 && a.logger != nil {
		a.logger.Warn("TransformProcessType failed", "visible", visible, "status", status)
	}
	return nil
}
