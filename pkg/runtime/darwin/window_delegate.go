//go:build darwin && !ios

package darwin

import (
	"fmt"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

var (
	winDelegateOnce sync.Once
	winDelegateCls  pureobjc.Class
	winDelegateErr  error

	winDelegateMu   sync.RWMutex
	delegateWindows = make(map[pureobjc.ID]*Window)
)

func fullscreenDelegateWindow(self pureobjc.ID) (*Window, pureobjc.ID) {
	winDelegateMu.RLock()
	win := delegateWindows[self]
	winDelegateMu.RUnlock()
	if win == nil {
		return nil, 0
	}
	nsWin, _, ok := win.liveHandlesOnMain()
	if !ok {
		return nil, 0
	}
	return win, nsWin
}

func ensureWindowDelegateClass() (pureobjc.Class, error) {
	winDelegateOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			winDelegateErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("NSWindowDelegate"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriWindowDelegate",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("windowShouldClose:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) bool {
						allow := true
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							allow = win.closeRequested()
						})
						return allow
					},
				},
				{
					Cmd: objc.Sel("windowWillClose:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil {
								win.cleanupFromDelegate()
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidBecomeKey:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil {
								win.reapplyTrafficLightPositionOnMain()
								win.emitNativeEvent("tauri://focus", nil, true)
								if win.app != nil {
									if cb := win.app.getOnWindowFocusChanged(); cb != nil {
										callVoidCallbackSafe(win.app.Logger(), "on_window_focus_changed_panic", func() {
											cb(win.id, true)
										})
									}
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidResignKey:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil {
								win.emitNativeEvent("tauri://blur", nil, false)
								if win.app != nil {
									if cb := win.app.getOnWindowFocusChanged(); cb != nil {
										callVoidCallbackSafe(win.app.Logger(), "on_window_focus_changed_panic", func() {
											cb(win.id, false)
										})
									}
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidResize:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							win.reapplyTrafficLightPositionOnMain()
							width, height := win.InnerSize()
							win.emitEvent("tauri://resize", map[string]int{
								"width":  width,
								"height": height,
							})
							if win.app != nil {
								if cb := win.app.getOnWindowResized(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_resized_panic", func() {
										cb(win.id, width, height)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowWillStartLiveResize:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil && win.app != nil {
								if cb := win.app.getOnWindowLiveResize(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_live_resize_panic", func() {
										cb(win.id, true)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidEndLiveResize:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							win.reapplyTrafficLightPositionOnMain()
							if win.app != nil {
								if cb := win.app.getOnWindowLiveResize(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_live_resize_panic", func() {
										cb(win.id, false)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidDeminiaturize:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil {
								win.reapplyTrafficLightPositionOnMain()
							}
						})
					},
				},
				{
					// Moving to a display with a different scale factor (tao
					// windowDidChangeBackingProperties: -> ScaleFactorChanged).
					Cmd: objc.Sel("windowDidChangeBackingProperties:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							nsWin, _, ok := win.liveHandlesOnMain()
							if !ok {
								return
							}
							scale := windowScaleOnMain(nsWin)
							if notification != 0 {
								if info := notification.Send(objc.Sel("userInfo")); info != 0 {
									if old := info.Send(objc.Sel("objectForKey:"), objc.NSString("NSBackingPropertyOldScaleFactorKey")); old != 0 {
										if objc.SendFloat64(old, objc.Sel("doubleValue")) == scale {
											return // color space change only
										}
									}
								}
							}
							width, height := windowContentSizeOnMain(nsWin)
							win.emitEvent("tauri://scale-change", map[string]any{
								"scaleFactor": scale,
								"size":        map[string]int{"width": width, "height": height},
							})
							if win.app != nil {
								if cb := win.app.getOnWindowDPIChanged(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_dpi_changed_panic", func() {
										cb(win.id, scale)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidMove:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							// Tauri's Moved event carries the outer (frame) position.
							x, y := win.OuterPosition()
							win.emitEvent("tauri://move", map[string]int{
								"x": x,
								"y": y,
							})
						})
					},
				},
				{
					Cmd: objc.Sel("windowWillEnterFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						if win, _ := fullscreenDelegateWindow(self); win != nil {
							win.fullscreenTransitionOnMain()
						}
					},
				},
				{
					Cmd: objc.Sel("windowWillExitFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						if win, _ := fullscreenDelegateWindow(self); win != nil {
							win.fullscreenTransitionOnMain()
						}
					},
				},
				{
					Cmd: objc.Sel("windowDidFailToEnterFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _window pureobjc.ID) {
						objc.AutoreleasePool(func() {
							if win, nsWin := fullscreenDelegateWindow(self); win != nil {
								win.fullscreenSettledOnMain(nsWin, true)
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidFailToExitFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _window pureobjc.ID) {
						objc.AutoreleasePool(func() {
							if win, nsWin := fullscreenDelegateWindow(self); win != nil {
								win.fullscreenSettledOnMain(nsWin, false)
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidEnterFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							win, nsWin := fullscreenDelegateWindow(self)
							if win == nil {
								return
							}
							win.fullscreenSettledOnMain(nsWin, false)
							width, height := win.InnerSize()
							win.emitEvent("tauri://resize", map[string]int{
								"width":  width,
								"height": height,
							})
							if win.app != nil {
								if cb := win.app.getOnWindowResized(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_resized_panic", func() {
										cb(win.id, width, height)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidExitFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							win, nsWin := fullscreenDelegateWindow(self)
							if win == nil {
								return
							}
							win.fullscreenSettledOnMain(nsWin, true)
							win.reapplyTrafficLightPositionOnMain()
							width, height := win.InnerSize()
							win.emitEvent("tauri://resize", map[string]int{
								"width":  width,
								"height": height,
							})
							if win.app != nil {
								if cb := win.app.getOnWindowResized(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_resized_panic", func() {
										cb(win.id, width, height)
									})
								}
							}
						})
					},
				},
			},
		)
		if err != nil {
			winDelegateErr = fmt.Errorf("register GouriWindowDelegate: %w", err)
			return
		}
		winDelegateCls = cls
	})
	return winDelegateCls, winDelegateErr
}
