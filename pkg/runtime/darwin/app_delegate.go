//go:build darwin && !ios

package darwin

import (
	"errors"
	"fmt"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsApplicationActivationPolicyRegular   = uintptr(0)
	nsApplicationActivationPolicyAccessory = uintptr(1)
	nsEventTypeApplicationDefined          = uintptr(15)
	nsTerminateCancel                      = uintptr(0)
	nsTerminateNow                         = uintptr(1)
)
var (
	appDelegateOnce sync.Once
	appDelegateCls  pureobjc.Class
	appDelegateErr  error

	appDelegateMu       sync.RWMutex
	appDelegateRegistry = make(map[pureobjc.ID]*App)
)
func (a *App) ensureNSAppOnMain() {
	if a.nsApp != 0 {
		return
	}
	nsApp := sharedApplication()
	a.mu.RLock()
	hasPolicy := a.hasActivationPolicy
	policy := uintptr(a.activationPolicy)
	smokeTest := a.smokeTest
	appIcon := append([]byte(nil), a.appIcon...)
	a.mu.RUnlock()

	if !hasPolicy {
		if smokeTest {
			policy = nsApplicationActivationPolicyAccessory
		} else {
			policy = nsApplicationActivationPolicyRegular
		}
	}
	nsApp.Send(objc.Sel("setActivationPolicy:"), policy)
	a.nsApp = nsApp
	if len(appIcon) > 0 {
		_ = applyAppIconOnMain(nsApp, appIcon)
	}
}
func applyAppIconOnMain(nsApp pureobjc.ID, data []byte) error {
	if nsApp == 0 {
		return errors.New("darwin: NSApplication unavailable")
	}
	if len(data) == 0 {
		nsApp.Send(objc.Sel("setApplicationIconImage:"), pureobjc.ID(0))
		return nil
	}
	imgCls := pureobjc.ID(objc.Class("NSImage"))
	if imgCls == 0 {
		return errors.New("darwin: AppKit NSImage class unavailable")
	}
	nsData := objc.NSData(data)
	if nsData == 0 {
		return errors.New("darwin: failed to allocate NSData for app icon")
	}
	img := imgCls.Send(objc.Sel("alloc")).Send(objc.Sel("initWithData:"), nsData)
	if img == 0 {
		return errors.New("darwin: NSImage initWithData: failed")
	}
	defer objc.Release(img)
	nsApp.Send(objc.Sel("setApplicationIconImage:"), img)
	return nil
}
// handleShouldTerminate answers applicationShouldTerminate: (Cmd+Q, the app
// menu Quit item, Dock quit, logout, restart and shutdown). Like Tauri's
// RunEvent::ExitRequested, the OnExitRequested hook may prevent the exit; only
// an explicit prevention cancels termination. Otherwise termination proceeds so
// system logout is never blocked, and applicationWillTerminate: runs the exit
// teardown before AppKit ends the process.
func (a *App) handleShouldTerminate() uintptr {
	if cb := a.getOnExitRequested(); cb != nil {
		allow := callBoolCallbackSafe(a.Logger(), "on_exit_requested_panic", true, cb)
		if !allow {
			a.Logger().Info("app_terminate_prevented")
			return nsTerminateCancel
		}
	}
	return nsTerminateNow
}

// handleWillTerminate runs from applicationWillTerminate: on the main thread.
// AppKit exits the process after it returns, so [NSApp run] never returns to
// Run; windows are torn down here so tauri://destroyed listeners still fire,
// matching tao's applicationWillTerminate -> LoopDestroyed.
func (a *App) handleWillTerminate() {
	a.mu.RLock()
	wins := append([]*Window(nil), a.windows...)
	a.mu.RUnlock()
	a.Logger().Info("app_will_terminate", "windows", len(wins))
	a.Quit()
	for _, w := range wins {
		if err := w.Close(); err != nil {
			a.Logger().Warn("app_will_terminate_close_failed", "label", w.id, "error", err.Error())
		}
	}
}

func (a *App) handleReopen(hasVisibleWindows bool) bool {
	if cb := a.getOnReopen(); cb != nil {
		return callBoolCallbackSafe(a.Logger(), "on_reopen_panic", true, func() bool {
			return cb(hasVisibleWindows)
		})
	}
	if !hasVisibleWindows {
		wins := a.Windows()
		if len(wins) > 0 {
			// Each does one thing only, as in Tauri.
			_ = wins[0].Show()
			_ = wins[0].Unminimize()
			_ = wins[0].Focus()
		}
	}
	return true
}

func (a *App) handleOpenURLs(urls []string) {
	if len(urls) == 0 {
		return
	}
	copied := append([]string(nil), urls...)
	if cb := a.getOnOpenURLs(); cb != nil {
		func() {
			defer func() {
				if r := recover(); r != nil {
					a.Logger().Error("on_open_urls_panic", "panic", fmt.Sprintf("%v", r))
				}
			}()
			cb(append([]string(nil), copied...))
		}()
	}
	_ = a.Emit("gouri://open-urls", copied)
}
func (a *App) initAppOnMain() error {
	a.ensureNSAppOnMain()
	if _, err := a.installMainMenuOnMain(); err != nil {
		return err
	}

	if a.appDelegate == 0 {
		cls, err := ensureAppDelegateClass()
		if err != nil {
			return err
		}
		del := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if del == 0 {
			return errors.New("alloc GouriAppDelegate returned nil")
		}
		appDelegateMu.Lock()
		appDelegateRegistry[del] = a
		appDelegateMu.Unlock()

		a.nsApp.Send(objc.Sel("setDelegate:"), del)
		a.appDelegate = del
	}
	return nil
}

func (a *App) cleanupOnExit() {
	a.mu.Lock()
	wins := append([]*Window(nil), a.windows...)
	a.windows = nil
	ownedSchemes := append([]pureobjc.ID(nil), a.ownedSchemeIDs...)
	a.ownedSchemeIDs = nil
	del := a.appDelegate
	a.appDelegate = 0
	menuTarget := a.menuTarget
	a.menuTarget = 0
	a.mu.Unlock()

	a.menuMu.Lock()
	a.menuItemIDs = nil
	a.menuItemEnabled = nil
	a.menuMu.Unlock()

	for _, w := range wins {
		_ = w.Close()
	}

	objc.AutoreleasePool(func() {
		if menuTarget != 0 {
			menuTargetMu.Lock()
			delete(menuTargetApps, menuTarget)
			menuTargetMu.Unlock()
			objc.Release(menuTarget)
		}
		if del != 0 {
			if a.nsApp != 0 {
				a.nsApp.Send(objc.Sel("setDelegate:"), pureobjc.ID(0))
			}
			appDelegateMu.Lock()
			delete(appDelegateRegistry, del)
			appDelegateMu.Unlock()
			objc.Release(del)
		}
		for _, id := range ownedSchemes {
			releaseObjCSchemeHandler(id)
		}
	})
}
var (
	appClassOnce sync.Once
	appClass     pureobjc.Class
	appClassErr  error
)

const nsEventTypeKeyUp = uintptr(11)

// ensureApplicationClass registers GouriApplication, an NSApplication subclass
// whose sendEvent: forwards the keyUp of Command shortcuts to the key window.
// AppKit swallows those keyUps (the keyDown went through performKeyEquivalent:),
// so pages never saw keyup for Cmd+<key>; tao's TaoApp applies the same fix.
// The super call uses the static NSApplication class, never the receiver's
// dynamic class, so it is safe if NSApp is isa-swizzled.
func ensureApplicationClass() (pureobjc.Class, error) {
	appClassOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			appClassErr = err
			return
		}
		superCls := pureobjc.GetClass("NSApplication")
		cls, err := pureobjc.RegisterClass(
			"GouriApplication",
			superCls,
			nil,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("sendEvent:"),
					Fn: func(self pureobjc.ID, cmd pureobjc.SEL, event pureobjc.ID) {
						if event != 0 &&
							objc.SendUintptr(event, objc.Sel("type")) == nsEventTypeKeyUp &&
							objc.SendUintptr(event, objc.Sel("modifierFlags"))&nsEventModifierFlagCommand != 0 {
							// Target the event's own window (the key window for real
							// keyboard input), falling back to keyWindow like tao.
							target := event.Send(objc.Sel("window"))
							if target == 0 {
								target = self.Send(objc.Sel("keyWindow"))
							}
							if target != 0 {
								target.Send(objc.Sel("sendEvent:"), event)
								return
							}
						}
						objc.SendSuperUintptrWithID(self, superCls, cmd, event)
					},
				},
			},
		)
		if err != nil {
			appClassErr = fmt.Errorf("register GouriApplication: %w", err)
			return
		}
		appClass = cls
	})
	return appClass, appClassErr
}

// sharedApplication returns NSApp, creating it as a GouriApplication when no
// application object exists yet. If something else created NSApp first, that
// instance is returned unchanged.
func sharedApplication() pureobjc.ID {
	cls, err := ensureApplicationClass()
	if err != nil || cls == 0 {
		return pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	}
	return pureobjc.ID(cls).Send(objc.Sel("sharedApplication"))
}

func ensureAppDelegateClass() (pureobjc.Class, error) {
	appDelegateOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			appDelegateErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("NSApplicationDelegate"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriAppDelegate",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("applicationShouldTerminate:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) uintptr {
						appDelegateMu.RLock()
						app := appDelegateRegistry[self]
						appDelegateMu.RUnlock()
						if app != nil {
							return app.handleShouldTerminate()
						}
						return nsTerminateCancel
					},
				},
				{
					Cmd: objc.Sel("applicationShouldHandleReopen:hasVisibleWindows:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID, hasVisibleWindows bool) bool {
						appDelegateMu.RLock()
						app := appDelegateRegistry[self]
						appDelegateMu.RUnlock()
						if app == nil {
							return true
						}
						return app.handleReopen(hasVisibleWindows)
					},
				},
				{
					Cmd: objc.Sel("application:openURLs:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID, urlsID pureobjc.ID) {
						objc.AutoreleasePool(func() {
							appDelegateMu.RLock()
							app := appDelegateRegistry[self]
							appDelegateMu.RUnlock()
							if app == nil {
								return
							}
							urls := objc.GoStringArray(urlsID)
							app.handleOpenURLs(urls)
						})
					},
				},
				{
					Cmd: objc.Sel("applicationShouldTerminateAfterLastWindowClosed:"),
					Fn: func(_self pureobjc.ID, _cmd pureobjc.SEL, _app pureobjc.ID) bool {
						return false
					},
				},
				{
					Cmd: objc.Sel("applicationWillTerminate:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						appDelegateMu.RLock()
						app := appDelegateRegistry[self]
						appDelegateMu.RUnlock()
						if app != nil {
							app.handleWillTerminate()
						}
					},
				},
				{
					Cmd: objc.Sel("applicationSupportsSecureRestorableState:"),
					Fn: func(_self pureobjc.ID, _cmd pureobjc.SEL, _app pureobjc.ID) bool {
						return true
					},
				},
			},
		)
		if err != nil {
			appDelegateErr = fmt.Errorf("register GouriAppDelegate: %w", err)
			return
		}
		appDelegateCls = cls
	})
	return appDelegateCls, appDelegateErr
}
