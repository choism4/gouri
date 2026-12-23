// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: WryWindowDispatcher.

package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// WryWindowDispatcher is the handle to a window.
type WryWindowDispatcher struct {
	windowID tauriruntime.WindowID
	context  *Context
}

var _ tauriruntime.WindowDispatch = WryWindowDispatcher{}

func (d WryWindowDispatcher) send(message WindowMessage) error {
	return d.context.sendUserMessage(MessageWindow{d.windowID, message})
}

func (d WryWindowDispatcher) RunOnMainThread(f func()) error { return d.context.runOnMainThread(f) }

func (c *Context) runOnMainThread(f func()) error {
	if f == nil {
		return tauriruntime.InvalidArgumentError{What: "the function is nil"}
	}
	return c.sendUserMessage(MessageTask{f})
}

func (d WryWindowDispatcher) OnWindowEvent(f func(tauriruntime.WindowEvent)) tauriruntime.WindowEventID {
	id := d.context.nextWindowEventID()
	if f != nil {
		_ = d.context.Proxy.send(MessageWindow{d.windowID, WindowMessageAddEventListener{ID: id, Listener: f}})
	}
	return id
}

// Getters.

func (d WryWindowDispatcher) ScaleFactor() (float64, error) {
	return windowGetter(d, func(tx Reply[float64]) WindowMessage { return WindowMessageScaleFactor{Reply: tx} })
}

func (d WryWindowDispatcher) InnerPosition() (dpi.PhysicalPosition, error) {
	return windowGetterResult(d, func(tx Reply[result[dpi.PhysicalPosition]]) WindowMessage {
		return WindowMessageInnerPosition{Reply: tx}
	})
}

func (d WryWindowDispatcher) OuterPosition() (dpi.PhysicalPosition, error) {
	return windowGetterResult(d, func(tx Reply[result[dpi.PhysicalPosition]]) WindowMessage {
		return WindowMessageOuterPosition{Reply: tx}
	})
}

func (d WryWindowDispatcher) InnerSize() (dpi.PhysicalSize, error) {
	return windowGetter(d, func(tx Reply[dpi.PhysicalSize]) WindowMessage { return WindowMessageInnerSize{Reply: tx} })
}

func (d WryWindowDispatcher) OuterSize() (dpi.PhysicalSize, error) {
	return windowGetter(d, func(tx Reply[dpi.PhysicalSize]) WindowMessage { return WindowMessageOuterSize{Reply: tx} })
}

func (d WryWindowDispatcher) IsFullscreen() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsFullscreen{Reply: tx} })
}

func (d WryWindowDispatcher) IsMinimized() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsMinimized{Reply: tx} })
}

func (d WryWindowDispatcher) IsMaximized() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsMaximized{Reply: tx} })
}

func (d WryWindowDispatcher) IsFocused() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsFocused{Reply: tx} })
}

func (d WryWindowDispatcher) IsDecorated() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsDecorated{Reply: tx} })
}

func (d WryWindowDispatcher) IsResizable() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsResizable{Reply: tx} })
}

func (d WryWindowDispatcher) IsMaximizable() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsMaximizable{Reply: tx} })
}

func (d WryWindowDispatcher) IsMinimizable() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsMinimizable{Reply: tx} })
}

func (d WryWindowDispatcher) IsClosable() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsClosable{Reply: tx} })
}

func (d WryWindowDispatcher) IsVisible() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsVisible{Reply: tx} })
}

func (d WryWindowDispatcher) IsEnabled() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsEnabled{Reply: tx} })
}

func (d WryWindowDispatcher) IsAlwaysOnTop() (bool, error) {
	return windowGetter(d, func(tx Reply[bool]) WindowMessage { return WindowMessageIsAlwaysOnTop{Reply: tx} })
}

func (d WryWindowDispatcher) Title() (string, error) {
	return windowGetter(d, func(tx Reply[string]) WindowMessage { return WindowMessageTitle{Reply: tx} })
}

func (d WryWindowDispatcher) CurrentMonitor() (*tauriruntime.Monitor, error) {
	return windowGetter(d, func(tx Reply[*tauriruntime.Monitor]) WindowMessage {
		return WindowMessageCurrentMonitor{Reply: tx}
	})
}

func (d WryWindowDispatcher) PrimaryMonitor() (*tauriruntime.Monitor, error) {
	return windowGetter(d, func(tx Reply[*tauriruntime.Monitor]) WindowMessage {
		return WindowMessagePrimaryMonitor{Reply: tx}
	})
}

// MonitorFromPoint ignores that the message cannot be sent upstream, and then gets no answer.
func (d WryWindowDispatcher) MonitorFromPoint(x, y float64) (*tauriruntime.Monitor, error) {
	tx := NewReply[*tauriruntime.Monitor]()
	_ = d.send(WindowMessageMonitorFromPoint{Reply: tx, X: x, Y: y})
	return tx.recv()
}

func (d WryWindowDispatcher) AvailableMonitors() ([]tauriruntime.Monitor, error) {
	return windowGetter(d, func(tx Reply[[]tauriruntime.Monitor]) WindowMessage {
		return WindowMessageAvailableMonitors{Reply: tx}
	})
}

// GTKWindow is for Linux.
func (d WryWindowDispatcher) GTKWindow() (any, error) {
	if d.context.system.OS() != OSLinux {
		return nil, tauriruntime.UnsupportedError{}
	}
	return windowGetter(d, func(tx Reply[any]) WindowMessage { return WindowMessageGTKWindow{Reply: tx} })
}

// DefaultVBox is for Linux.
func (d WryWindowDispatcher) DefaultVBox() (any, error) {
	if d.context.system.OS() != OSLinux {
		return nil, tauriruntime.UnsupportedError{}
	}
	return windowGetter(d, func(tx Reply[any]) WindowMessage { return WindowMessageGTKBox{Reply: tx} })
}

// ActivityName is for Android.
func (d WryWindowDispatcher) ActivityName() (string, error) {
	if d.context.system.OS() != OSAndroid {
		return "", tauriruntime.UnsupportedError{}
	}
	return windowGetter(d, func(tx Reply[string]) WindowMessage { return WindowMessageActivityName{Reply: tx} })
}

// SceneIdentifier is for iOS.
func (d WryWindowDispatcher) SceneIdentifier() (string, error) {
	if d.context.system.OS() != OSIOS {
		return "", tauriruntime.UnsupportedError{}
	}
	return windowGetter(d, func(tx Reply[string]) WindowMessage { return WindowMessageSceneIdentifier{Reply: tx} })
}

// WindowHandle is get_raw_window_handle too.
func (d WryWindowDispatcher) WindowHandle() (any, error) {
	return windowGetterResult(d, func(tx Reply[result[any]]) WindowMessage { return WindowMessageRawWindowHandle{Reply: tx} })
}

func (d WryWindowDispatcher) Theme() (tauriutils.Theme, error) {
	return windowGetter(d, func(tx Reply[tauriutils.Theme]) WindowMessage { return WindowMessageTheme{Reply: tx} })
}

// Setters.

func (d WryWindowDispatcher) Center() error { return d.send(WindowMessageCenter{}) }

func (d WryWindowDispatcher) RequestUserAttention(requestType *tauriruntime.UserAttentionType) error {
	return d.send(WindowMessageRequestUserAttention{RequestType: clonePtr(requestType)})
}

// CreateWindow waits. Upstream warns that it hangs in a handler of the main thread; it runs at once there.
func (d WryWindowDispatcher) CreateWindow(pending *tauriruntime.PendingWindow, afterWindowCreation func(tauriruntime.RawWindow)) (tauriruntime.DetachedWindow, error) {
	return d.context.createWindow(pending, afterWindowCreation)
}

func (d WryWindowDispatcher) CreateWebview(pending *tauriruntime.PendingWebview) (tauriruntime.DetachedWebview, error) {
	return d.context.createWebview(d.windowID, pending)
}

func (d WryWindowDispatcher) SetResizable(resizable bool) error {
	return d.send(WindowMessageSetResizable{Resizable: resizable})
}

func (d WryWindowDispatcher) SetEnabled(enabled bool) error {
	return d.send(WindowMessageSetEnabled{Enabled: enabled})
}

func (d WryWindowDispatcher) SetMaximizable(maximizable bool) error {
	return d.send(WindowMessageSetMaximizable{Maximizable: maximizable})
}

func (d WryWindowDispatcher) SetMinimizable(minimizable bool) error {
	return d.send(WindowMessageSetMinimizable{Minimizable: minimizable})
}

func (d WryWindowDispatcher) SetClosable(closable bool) error {
	return d.send(WindowMessageSetClosable{Closable: closable})
}

func (d WryWindowDispatcher) SetTitle(title string) error {
	return d.send(WindowMessageSetTitle{Title: title})
}

func (d WryWindowDispatcher) Maximize() error   { return d.send(WindowMessageMaximize{}) }
func (d WryWindowDispatcher) Unmaximize() error { return d.send(WindowMessageUnmaximize{}) }
func (d WryWindowDispatcher) Minimize() error   { return d.send(WindowMessageMinimize{}) }
func (d WryWindowDispatcher) Unminimize() error { return d.send(WindowMessageUnminimize{}) }
func (d WryWindowDispatcher) Show() error       { return d.send(WindowMessageShow{}) }
func (d WryWindowDispatcher) Hide() error       { return d.send(WindowMessageHide{}) }

// Close is always queued, as the event loop has to handle it.
func (d WryWindowDispatcher) Close() error {
	return d.context.Proxy.send(MessageWindow{d.windowID, WindowMessageClose{}})
}

// Destroy is always queued, as the event loop has to handle it.
func (d WryWindowDispatcher) Destroy() error {
	return d.context.Proxy.send(MessageWindow{d.windowID, WindowMessageDestroy{}})
}

func (d WryWindowDispatcher) SetDecorations(decorations bool) error {
	return d.send(WindowMessageSetDecorations{Decorations: decorations})
}

func (d WryWindowDispatcher) SetShadow(enable bool) error {
	return d.send(WindowMessageSetShadow{Enable: enable})
}

func (d WryWindowDispatcher) SetAlwaysOnBottom(alwaysOnBottom bool) error {
	return d.send(WindowMessageSetAlwaysOnBottom{AlwaysOnBottom: alwaysOnBottom})
}

func (d WryWindowDispatcher) SetAlwaysOnTop(alwaysOnTop bool) error {
	return d.send(WindowMessageSetAlwaysOnTop{AlwaysOnTop: alwaysOnTop})
}

func (d WryWindowDispatcher) SetVisibleOnAllWorkspaces(visibleOnAllWorkspaces bool) error {
	return d.send(WindowMessageSetVisibleOnAllWorkspaces{VisibleOnAllWorkspaces: visibleOnAllWorkspaces})
}

func (d WryWindowDispatcher) SetContentProtected(protected bool) error {
	return d.send(WindowMessageSetContentProtected{Protected: protected})
}

func errNil(what string) error {
	return tauriruntime.InvalidArgumentError{What: "the " + what + " is nil"}
}

func (d WryWindowDispatcher) SetSize(size dpi.Size) error {
	if size == nil {
		return errNil("size")
	}
	return d.send(WindowMessageSetSize{Size: size})
}

func (d WryWindowDispatcher) SetMinSize(size dpi.Size) error {
	return d.send(WindowMessageSetMinSize{Size: size})
}

func (d WryWindowDispatcher) SetMaxSize(size dpi.Size) error {
	return d.send(WindowMessageSetMaxSize{Size: size})
}

func (d WryWindowDispatcher) SetSizeConstraints(constraints tauriruntime.WindowSizeConstraints) error {
	return d.send(WindowMessageSetSizeConstraints{Constraints: constraints})
}

func (d WryWindowDispatcher) SetPosition(position dpi.Position) error {
	if position == nil {
		return errNil("position")
	}
	return d.send(WindowMessageSetPosition{Position: position})
}

func (d WryWindowDispatcher) SetFullscreenOnMonitor(position dpi.PhysicalPositionF64) error {
	return d.send(WindowMessageSetFullscreenOnMonitor{Position: position})
}

func (d WryWindowDispatcher) SetFullscreen(fullscreen bool) error {
	return d.send(WindowMessageSetFullscreen{Fullscreen: fullscreen})
}

// SetSimpleFullscreen is for macOS.
func (d WryWindowDispatcher) SetSimpleFullscreen(enable bool) error {
	if d.context.system.OS() != OSMacOS {
		return nil
	}
	return d.send(WindowMessageSetSimpleFullscreen{Enable: enable})
}

func (d WryWindowDispatcher) SetFocus() error { return d.send(WindowMessageSetFocus{}) }

func (d WryWindowDispatcher) SetFocusable(focusable bool) error {
	return d.send(WindowMessageSetFocusable{Focusable: focusable})
}

func (d WryWindowDispatcher) SetIcon(icon tauriruntime.Icon) error {
	i, err := taoIcon(d.context.system, icon)
	if err != nil {
		return err
	}
	return d.send(WindowMessageSetIcon{Icon: i})
}

func (d WryWindowDispatcher) SetSkipTaskbar(skip bool) error {
	return d.send(WindowMessageSetSkipTaskbar{Skip: skip})
}

func (d WryWindowDispatcher) SetCursorGrab(grab bool) error {
	return d.send(WindowMessageSetCursorGrab{Grab: grab})
}

func (d WryWindowDispatcher) SetCursorVisible(visible bool) error {
	return d.send(WindowMessageSetCursorVisible{Visible: visible})
}

func (d WryWindowDispatcher) SetCursorIcon(icon tauriruntime.CursorIcon) error {
	return d.send(WindowMessageSetCursorIcon{Icon: icon})
}

func (d WryWindowDispatcher) SetCursorPosition(position dpi.Position) error {
	if position == nil {
		return errNil("position")
	}
	return d.send(WindowMessageSetCursorPosition{Position: position})
}

func (d WryWindowDispatcher) SetIgnoreCursorEvents(ignore bool) error {
	return d.send(WindowMessageSetIgnoreCursorEvents{Ignore: ignore})
}

func (d WryWindowDispatcher) StartDragging() error { return d.send(WindowMessageDragWindow{}) }

func (d WryWindowDispatcher) StartResizeDragging(direction tauriruntime.ResizeDirection) error {
	return d.send(WindowMessageResizeDragWindow{Direction: direction})
}

func (d WryWindowDispatcher) SetBadgeCount(count *int64, desktopFilename *string) error {
	return d.send(WindowMessageSetBadgeCount{Count: clonePtr(count), DesktopFilename: clonePtr(desktopFilename)})
}

func (d WryWindowDispatcher) SetBadgeLabel(label *string) error {
	return d.send(WindowMessageSetBadgeLabel{Label: clonePtr(label)})
}

func (d WryWindowDispatcher) SetOverlayIcon(icon *tauriruntime.Icon) error {
	var i *tao.Icon
	if icon != nil {
		converted, err := taoIcon(d.context.system, *icon)
		if err != nil {
			return err
		}
		i = &converted
	}
	return d.send(WindowMessageSetOverlayIcon{Icon: i})
}

func (d WryWindowDispatcher) SetProgressBar(progressState tauriruntime.ProgressBarState) error {
	progressState.Status = clonePtr(progressState.Status)
	progressState.Progress = clonePtr(progressState.Progress)
	progressState.DesktopFilename = clonePtr(progressState.DesktopFilename)
	return d.send(WindowMessageSetProgressBar{State: progressState})
}

func (d WryWindowDispatcher) SetTitleBarStyle(style tauriutils.TitleBarStyle) error {
	return d.send(WindowMessageSetTitleBarStyle{Style: style})
}

func (d WryWindowDispatcher) SetTrafficLightPosition(position dpi.Position) error {
	if position == nil {
		return errNil("position")
	}
	return d.send(WindowMessageSetTrafficLightPosition{Position: position})
}

func (d WryWindowDispatcher) SetTheme(theme *tauriutils.Theme) error {
	return d.send(WindowMessageSetTheme{Theme: clonePtr(theme)})
}

func (d WryWindowDispatcher) SetBackgroundColor(color *tauriutils.Color) error {
	return d.send(WindowMessageSetBackgroundColor{Color: clonePtr(color)})
}
