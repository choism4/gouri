// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: handle_user_message and inner_size.
//
// Upstream ends every case with tx.send(…).unwrap(). A message that finds no window or webview is
// dropped without an answer, and the getter fails.

package tauriruntimewry

import (
	"log/slog"
	"math"
	"strconv"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

// handleUserMessage does what message says and drops it. It runs on the main thread, and nested when the
// application or the system calls the runtime while it is running.
func (c *Context) handleUserMessage(eventLoop tao.EventLoopWindowTarget, message Message) {
	c.enter()
	defer c.leave()
	defer dropMessage(message)
	windows := c.mainThread.windows
	switch m := message.(type) {
	case MessageRelease:
		m.Release()
	case MessageTask:
		m.Task()
	case MessageSetActivationPolicy:
		if c.system.OS() == OSMacOS {
			c.system.SetActivationPolicyAtRuntime(eventLoop, m.ActivationPolicy)
		}
	case MessageSetDockVisibility:
		if c.system.OS() == OSMacOS {
			c.system.SetDockVisibilityAtRuntime(eventLoop, m.Visible)
		}
	case MessageRequestExit:
		// Upstream panics. It is always queued, and handleEventLoop takes it.
		slog.Error("tauri-runtime-wry: cannot handle RequestExit on the main thread")
	case MessageApplication:
		c.handleApplicationMessage(eventLoop, m.Message)
	case MessageWindow:
		if w := windows.get(m.WindowID); w != nil && w.inner != nil {
			c.handleWindowMessage(w, m.Message)
		}
	case MessageWebview:
		// A worker may have queued this during the native move. A call
		// inside the move still sees the old window until it succeeds.
		if m.parent != nil {
			m.WindowID = m.parent.get()
		}
		if reparent, ok := m.Message.(WebviewMessageReparent); ok && c.system.OS().desktop() {
			c.reparent(m.WindowID, m.WebviewID, reparent)
			return
		}
		if w := windows.get(m.WindowID); w != nil && w.inner != nil {
			if webview := w.webview(m.WebviewID); webview != nil {
				c.handleWebviewMessage(m.WindowID, w.inner, webview, m.Message)
			}
		}
	case MessageCreateWebview:
		w := windows.get(m.WindowID)
		if w == nil || w.inner == nil {
			return
		}
		window := w.inner.clone()
		defer window.drop()
		webview, err := m.handler(window, createWebviewOptions{w.focusedWebview})
		if err != nil {
			m.Send(err)
			return
		}
		c.addWebview(m.WindowID, webview)
		m.Send(nil)
	case MessageCreateWindow:
		window, err := m.handler(eventLoop)
		if err != nil {
			m.Send(err)
			return
		}
		windows.insert(m.WindowID, window)
		m.Send(nil)
	case MessageCreateRawWindow:
		label, builder := m.Handler()
		window, err := c.createRawWindow(eventLoop, m.WindowID, label, builder)
		m.Send(result[WeakWindow]{window, err})
	case MessageUserEvent:
	case MessageEventLoopWindowTarget:
		c.handleEventLoopWindowTargetMessage(eventLoop, m.Message)
	default:
		slog.Error("tauri-runtime-wry: unknown message", "message", message)
	}
}

// addWebview gives a new webview to its window. If the window has been removed meanwhile, the webview is
// closed.
func (c *Context) addWebview(windowID tauriruntime.WindowID, webview *webviewWrapper) {
	w := c.mainThread.windows.get(windowID)
	if w == nil {
		webview.drop()
		return
	}
	w.webviews = append(w.webviews, webview)
	w.hasChildren = true
}

func (c *Context) createRawWindow(eventLoop tao.EventLoopWindowTarget, windowID tauriruntime.WindowID, label string, builder TaoWindowBuilder) (WeakWindow, error) {
	backgroundColor, isWindowTransparent := builder.Window.BackgroundColor, builder.Window.Transparent
	defer builder.Window.WindowIcon.Close()
	taoWindow, err := builder.build(c.system, eventLoop)
	if err != nil {
		return WeakWindow{}, tauriruntime.CreateWindowError{}
	}
	c.WindowIDMap.Insert(taoWindow.Id(), windowID)
	window := newSharedWindow(taoWindow, c)
	w := &windowWrapper{
		label:                label,
		inner:                window,
		windowEventListeners: eventListeners[WindowEventHandler]{},
	}
	created := false
	defer func() {
		if !created { // a panic
			w.abandon()
		}
	}()
	c.setWindowsFields(w, backgroundColor, isWindowTransparent, &focusCell{})
	created = true
	c.mainThread.windows.insert(windowID, w)
	return WeakWindow{window}, nil
}

// setWindowsFields fills the fields of WindowWrapper that are for Windows.
func (c *Context) setWindowsFields(w *windowWrapper, backgroundColor *RGBA, isWindowTransparent bool, focusedWebview *focusCell) {
	if c.system.OS() != OSWindows {
		return
	}
	w.backgroundColor, w.isWindowTransparent, w.focusedWebview = backgroundColor, isWindowTransparent, focusedWebview
	if !isWindowTransparent {
		return
	}
	if surface, err := c.system.NewSurface(w.inner.Window); err == nil {
		w.surface = &windowSurface{surface, w.inner.clone()}
		surface.Draw(w.inner.Window, backgroundColor)
	}
}

func (c *Context) handleApplicationMessage(eventLoop tao.EventLoopWindowTarget, message ApplicationMessage) {
	switch m := message.(type) {
	case ApplicationMessageShow:
		if c.system.OS() == OSMacOS {
			c.system.ShowApplication(eventLoop)
		}
	case ApplicationMessageHide:
		if c.system.OS() == OSMacOS {
			c.system.HideApplication(eventLoop)
		}
	case ApplicationMessageFetchDataStoreIdentifiers:
		err := wry.FetchDataStoreIdentifiersWith(c.system.Webviews(), m.Callback)
		if m.reply.answer != nil {
			m.reply.Send(err)
		} else if err != nil {
			slog.Error("failed to fetch data store identifiers", "err", err)
		}
	case ApplicationMessageRemoveDataStore:
		wry.RemoveDataStoreWith(c.system.Webviews(), m.UUID, func(err error) {
			if err != nil {
				err = tauriruntime.FailedToRemoveDataStoreError{}
			}
			m.Callback(err)
		})
	default:
		slog.Error("tauri-runtime-wry: unknown message", "message", message)
	}
}

func (c *Context) handleEventLoopWindowTargetMessage(eventLoop tao.EventLoopWindowTarget, message EventLoopWindowTargetMessage) {
	switch m := message.(type) {
	case EventLoopWindowTargetMessageCursorPosition:
		m.Send(cursorPosition(eventLoop))
	case EventLoopWindowTargetMessagePrimaryMonitor:
		m.Send(c.monitorIf(eventLoop.PrimaryMonitor()))
	case EventLoopWindowTargetMessageMonitorFromPoint:
		m.Send(c.monitorIf(eventLoop.MonitorFromPoint(m.X, m.Y)))
	case EventLoopWindowTargetMessageAvailableMonitors:
		m.Send(c.monitors(eventLoop.AvailableMonitors()))
	case EventLoopWindowTargetMessageSetTheme:
		eventLoop.SetTheme(toTaoTheme(m.Theme))
		// On macOS the theme is that of the application, but each window has to know it too, or it would
		// not send an event for the change.
		if c.system.OS() == OSMacOS {
			for _, id := range c.mainThread.windows.ids() {
				if w := c.mainThread.windows.get(id); w != nil && w.inner != nil {
					window := w.inner.clone()
					window.SetTheme(toTaoTheme(m.Theme))
					window.drop()
				}
			}
		}
	case EventLoopWindowTargetMessageSetDeviceEventFilter:
		eventLoop.SetDeviceEventFilter(deviceEventFilter(m.Filter))
	default:
		slog.Error("tauri-runtime-wry: unknown message", "message", message)
	}
}

// sendResult is Result::map_err(|_| Error::FailedToSendMessage).
func sendResult[T any, E error](value T, err E) result[T] {
	if any(err) != nil {
		return result[T]{err: tauriruntime.FailedToSendMessageError{}}
	}
	return result[T]{value: value}
}

func (c *Context) handleWindowMessage(w *windowWrapper, message WindowMessage) {
	os := c.system.OS()
	window := w.inner.clone()
	defer window.drop()
	webviews := w.cloneWebviews()
	defer func() { dropWebviews(webviews) }()
	hasChildren, focusedWebview := w.hasChildren, w.focusedWebview

	switch m := message.(type) {
	case WindowMessageAddEventListener:
		w.windowEventListeners[m.ID] = m.Listener

	// Getters.

	case WindowMessageScaleFactor:
		m.Send(window.ScaleFactor())
	case WindowMessageInnerPosition:
		m.Send(sendResult(window.InnerPosition()))
	case WindowMessageOuterPosition:
		m.Send(sendResult(window.OuterPosition()))
	case WindowMessageInnerSize:
		m.Send(c.innerSize(window, webviews, hasChildren))
	case WindowMessageOuterSize:
		m.Send(window.OuterSize())
	case WindowMessageIsFullscreen:
		fullscreen := window.Fullscreen()
		if os == OSLinux && fullscreen != nil && fullscreen.Monitor != nil {
			closeGTKMonitors(*fullscreen.Monitor)
		}
		if fullscreen != nil && fullscreen.Exclusive != nil {
			fullscreen.Exclusive.Close() // it is a reference of ours
		}
		m.Send(fullscreen != nil)
	case WindowMessageIsMinimized:
		m.Send(window.IsMinimized())
	case WindowMessageIsMaximized:
		m.Send(window.IsMaximized())
	case WindowMessageIsFocused:
		if os == OSWindows && hasChildren {
			// A webview has the focus then, and not the window.
			m.Send(focusedWebview.state.kind != focusBlured)
		} else {
			m.Send(window.IsFocused())
		}
	case WindowMessageIsDecorated:
		m.Send(window.IsDecorated())
	case WindowMessageIsResizable:
		m.Send(window.IsResizable())
	case WindowMessageIsMaximizable:
		m.Send(window.IsMaximizable())
	case WindowMessageIsMinimizable:
		m.Send(window.IsMinimizable())
	case WindowMessageIsClosable:
		m.Send(window.IsClosable())
	case WindowMessageIsVisible:
		m.Send(window.IsVisible())
	case WindowMessageTitle:
		m.Send(window.Title())
	case WindowMessageCurrentMonitor:
		m.Send(c.monitorIf(window.CurrentMonitor()))
	case WindowMessagePrimaryMonitor:
		m.Send(c.monitorIf(window.PrimaryMonitor()))
	case WindowMessageMonitorFromPoint:
		m.Send(c.monitorIf(window.MonitorFromPoint(m.X, m.Y)))
	case WindowMessageAvailableMonitors:
		m.Send(c.monitors(window.AvailableMonitors()))
	case WindowMessageGTKWindow:
		m.Send(ownedGTK(c.system, c.system.GTKWindow(window.Window)))
	case WindowMessageGTKBox:
		if box := c.system.DefaultVBox(window.Window); box != nil { // upstream panics without one
			m.Send(ownedGTK(c.system, box))
		}
	case WindowMessageActivityName:
		m.Send(c.system.ActivityName(window.Window))
	case WindowMessageSceneIdentifier:
		m.Send(c.system.SceneIdentifier(window.Window))
	case WindowMessageRawWindowHandle:
		handle, err := c.system.WindowHandle(window.Window)
		m.Send(result[any]{handle, err})
	case WindowMessageTheme:
		m.Send(mapTheme(window.Theme()))
	case WindowMessageIsEnabled:
		m.Send(c.system.IsEnabled(window.Window))
	case WindowMessageIsAlwaysOnTop:
		m.Send(window.IsAlwaysOnTop())

	// Setters.

	case WindowMessageCenter:
		c.system.Center(window.Window)
	case WindowMessageRequestUserAttention:
		if m.RequestType == nil {
			window.RequestUserAttention(nil)
			return
		}
		requestType := userAttentionType(*m.RequestType)
		window.RequestUserAttention(&requestType)
	case WindowMessageSetResizable:
		window.SetResizable(m.Resizable)
		if h := c.system.ResizeHandler(); os == OSWindows && h != nil {
			if !m.Resizable {
				h.DetachWindow(window.Window)
			} else if !window.IsDecorated() {
				h.AttachWindow(window.Window)
			}
		}
	case WindowMessageSetMaximizable:
		window.SetMaximizable(m.Maximizable)
	case WindowMessageSetMinimizable:
		window.SetMinimizable(m.Minimizable)
	case WindowMessageSetClosable:
		window.SetClosable(m.Closable)
	case WindowMessageSetTitle:
		window.SetTitle(m.Title)
	case WindowMessageMaximize:
		window.SetMaximized(true)
	case WindowMessageUnmaximize:
		window.SetMaximized(false)
	case WindowMessageMinimize:
		window.SetMinimized(true)
	case WindowMessageUnminimize:
		window.SetMinimized(false)
	case WindowMessageSetEnabled:
		c.system.SetEnabled(window.Window, m.Enabled)
	case WindowMessageShow:
		window.SetVisible(true)
	case WindowMessageHide:
		window.SetVisible(false)
	case WindowMessageClose:
		// Upstream panics here and for Destroy. They are always queued, and handleEventLoop takes them.
		slog.Error("tauri-runtime-wry: cannot handle `WindowMessage::Close` on the main thread")
	case WindowMessageDestroy:
		slog.Error("tauri-runtime-wry: cannot handle `WindowMessage::Destroy` on the main thread")
	case WindowMessageSetDecorations:
		window.SetDecorations(m.Decorations)
		if h := c.system.ResizeHandler(); os == OSWindows && h != nil {
			if m.Decorations {
				h.DetachWindow(window.Window)
			} else if window.IsResizable() {
				h.AttachWindow(window.Window)
			}
		}
	case WindowMessageSetShadow:
		switch os {
		case OSWindows:
			c.system.SetShadow(window.Window, m.Enable)
			if h := c.system.ResizeHandler(); h != nil {
				h.UpdateDragRegion(window.Window, m.Enable)
			}
		case OSMacOS:
			c.system.SetShadow(window.Window, m.Enable)
		}
	case WindowMessageSetAlwaysOnBottom:
		window.SetAlwaysOnBottom(m.AlwaysOnBottom)
	case WindowMessageSetAlwaysOnTop:
		window.SetAlwaysOnTop(m.AlwaysOnTop)
	case WindowMessageSetVisibleOnAllWorkspaces:
		window.SetVisibleOnAllWorkspaces(m.VisibleOnAllWorkspaces)
	case WindowMessageSetContentProtected:
		window.SetContentProtection(m.Protected)
	case WindowMessageSetSize:
		window.SetInnerSize(m.Size)
	case WindowMessageSetMinSize:
		window.SetMinInnerSize(m.Size)
	case WindowMessageSetMaxSize:
		window.SetMaxInnerSize(m.Size)
	case WindowMessageSetSizeConstraints:
		window.SetInnerSizeConstraints(taoSizeConstraints(m.Constraints))
	case WindowMessageSetPosition:
		window.SetOuterPosition(m.Position)
	case WindowMessageSetFullscreen:
		c.setFullscreen(window, borderless(m.Fullscreen))
	case WindowMessageSetFullscreenOnMonitor:
		position := m.Position.CastI32()
		monitors := window.AvailableMonitors()
		defer closeGTKMonitors(monitors...)
		if monitor, ok := findMonitorForPosition(monitors, position); ok {
			c.setFullscreen(window, &tao.Fullscreen{Monitor: &monitor})
		}
	case WindowMessageSetSimpleFullscreen:
		if os == OSMacOS {
			c.system.SetSimpleFullscreen(window.Window, m.Enable)
		}
	case WindowMessageSetFocus:
		window.SetFocus()
	case WindowMessageSetFocusable:
		window.SetFocusable(m.Focusable)
	case WindowMessageSetIcon:
		window.SetWindowIcon(&m.Icon) // tao takes a reference of its own
	case WindowMessageSetSkipTaskbar:
		if os == OSWindows || os == OSLinux {
			_ = c.system.SetSkipTaskbar(window.Window, m.Skip)
		}
	case WindowMessageSetCursorGrab:
		_ = window.SetCursorGrab(m.Grab)
	case WindowMessageSetCursorVisible:
		window.SetCursorVisible(m.Visible)
	case WindowMessageSetCursorIcon:
		window.SetCursorIcon(cursorIcon(m.Icon))
	case WindowMessageSetCursorPosition:
		_ = window.SetCursorPosition(m.Position)
	case WindowMessageSetIgnoreCursorEvents:
		_ = window.SetIgnoreCursorEvents(m.Ignore)
	case WindowMessageDragWindow:
		_ = window.DragWindow()
	case WindowMessageResizeDragWindow:
		_ = window.DragResizeWindow(resizeDirection(m.Direction))
	case WindowMessageRequestRedraw:
		window.RequestRedraw()
	case WindowMessageSetBadgeCount:
		switch os {
		case OSIOS:
			count := int64(0)
			if m.Count != nil {
				count = min(max(*m.Count, math.MinInt32), math.MaxInt32)
			}
			c.system.SetBadgeCount(window.Window, &count, nil)
		case OSMacOS:
			var label *string
			if m.Count != nil {
				s := strconv.FormatInt(*m.Count, 10)
				label = &s
			}
			c.system.SetBadgeLabel(window.Window, label)
		case OSLinux:
			c.system.SetBadgeCount(window.Window, m.Count, m.DesktopFilename)
		}
	case WindowMessageSetBadgeLabel:
		if os == OSMacOS {
			c.system.SetBadgeLabel(window.Window, m.Label)
		}
	case WindowMessageSetOverlayIcon:
		if os == OSWindows {
			c.system.SetOverlayIcon(window.Window, m.Icon)
		}
	case WindowMessageSetProgressBar:
		window.SetProgressBar(progressBarState(m.State))
	case WindowMessageSetTitleBarStyle:
		if os == OSMacOS {
			if transparent, fullsize, ok := titleBarStyle(m.Style); ok {
				c.system.SetTitlebarTransparent(window.Window, transparent)
				c.system.SetFullsizeContentView(window.Window, fullsize)
			}
		}
	case WindowMessageSetTrafficLightPosition:
		if os == OSMacOS {
			c.system.SetTrafficLightInset(window.Window, m.Position)
		}
	case WindowMessageSetTheme:
		window.SetTheme(toTaoTheme(m.Theme))
	case WindowMessageSetBackgroundColor:
		window.SetBackgroundColor(toTaoColor(m.Color))
	default:
		slog.Error("tauri-runtime-wry: unknown window message", "message", message)
	}
}

// setFullscreen reports an error, which upstream's set_fullscreen has not.
func (c *Context) setFullscreen(window *sharedWindow, fullscreen *tao.Fullscreen) {
	if err := window.SetFullscreen(fullscreen); err != nil {
		slog.Error("failed to set fullscreen", "err", err)
	}
}

// reparent moves a webview to another window. The system can call back while it does, and upstream panics
// then, as the store is borrowed. Here the webview stays in the old window until it is moved, so that it can
// be used and closed. It is closed if it cannot be added to the new window.
func (c *Context) reparent(windowID tauriruntime.WindowID, webviewID WebviewID, m WebviewMessageReparent) {
	windows := c.mainThread.windows
	var webview *webviewWrapper
	if w := windows.get(windowID); w != nil {
		webview = w.webview(webviewID)
	}
	if webview == nil || webview.moving {
		m.Send(tauriruntime.FailedToSendMessageError{})
		return
	}
	take := func() bool {
		w := windows.get(windowID)
		if w == nil {
			return false
		}
		taken := w.takeWebview(webviewID)
		if taken != nil {
			taken.drop()
		}
		return taken != nil
	}
	newParent := windows.get(m.WindowID)
	if newParent == nil || newParent.inner == nil {
		take()
		return // no answer: the getter fails, where upstream panics
	}
	webview.clone()
	defer webview.drop()
	window := newParent.inner.clone()
	webview.moving = true
	err := c.system.Reparent(webview.WebView, window.Window)
	webview.moving = false
	window.drop()
	if !take() {
		m.Send(nil) // closed meanwhile
		return
	}
	if err != nil {
		slog.Error("failed to reparent webview", "err", err)
		m.Send(tauriruntime.FailedToSendMessageError{})
		return
	}
	// The window could not be gone in Rust, as the store is borrowed all the time.
	if newParent = windows.get(m.WindowID); newParent == nil || newParent.inner == nil {
		m.Send(tauriruntime.FailedToSendMessageError{})
		return
	}
	newParent.webviews = append(newParent.webviews, webview.clone())
	if m.cell != nil { // a message made by another package has none, and no dispatcher follows
		m.cell.set(m.WindowID)
	}
	m.Send(nil)
}

// webviewBounds are WebviewBounds: where a webview is, in parts of the size of its window.
type webviewBounds struct{ xRate, yRate, widthRate, heightRate float32 }

func (b *webviewBounds) setPosition(position dpi.LogicalPositionF32, windowSize dpi.LogicalSizeF32) {
	b.xRate, b.yRate = position.X/windowSize.Width, position.Y/windowSize.Height
}

func (b *webviewBounds) setSize(size, windowSize dpi.LogicalSizeF32) {
	b.widthRate, b.heightRate = size.Width/windowSize.Width, size.Height/windowSize.Height
}

func (c *Context) handleWebviewMessage(windowID tauriruntime.WindowID, window *sharedWindow, webview *webviewWrapper, message WebviewMessage) {
	window = window.clone()
	defer window.drop()
	webview.clone()
	defer webview.drop()

	report := func(text string, err error) {
		if err != nil {
			slog.Error(text, "err", err)
		}
	}
	// windowSize is window.inner_size() in logical pixels.
	windowSize := func(scaleFactor float64) dpi.LogicalSizeF32 {
		return orZero(window.InnerSize().ToLogicalF32(scaleFactor))
	}

	switch m := message.(type) {
	case WebviewMessageWebviewEvent, WebviewMessageSynthesizedWindowEvent, WebviewMessageReparent:
		// Already handled.
	case WebviewMessageAddEventListener:
		webview.webviewEventListeners[m.ID] = m.Listener
	case WebviewMessageEvaluateScript:
		report("failed to evaluate script", webview.EvaluateScript(m.Script))
	case WebviewMessageEvaluateScriptWithCallback:
		report("failed to evaluate script", webview.EvaluateScriptWithCallback(m.Script, m.Callback))
	case WebviewMessageNavigate:
		if err := webview.LoadURL(m.URL.String()); err != nil {
			slog.Error("failed to navigate", "url", m.URL.String(), "err", err)
		}
	case WebviewMessageReload:
		report("failed to reload", webview.Reload())
	case WebviewMessageShow:
		report("failed to change webview visibility", webview.SetVisible(true))
	case WebviewMessageHide:
		report("failed to change webview visibility", webview.SetVisible(false))
	case WebviewMessagePrint:
		_ = webview.Print()
	case WebviewMessageClose:
		if w := c.mainThread.windows.get(windowID); w != nil {
			if closed := w.takeWebview(webview.id); closed != nil {
				closed.drop()
			}
		}
	case WebviewMessageSetBounds:
		if b := webview.bounds; b != nil {
			scaleFactor := window.ScaleFactor()
			size := windowSize(scaleFactor)
			b.setSize(orZero(m.Bounds.Size.ToLogicalF32(scaleFactor)), size)
			b.setPosition(orZero(m.Bounds.Position.ToLogicalF32(scaleFactor)), size)
		}
		report("failed to set webview size", webview.SetBounds(rectToWry(m.Bounds)))
	case WebviewMessageSetSize:
		bounds, err := webview.Bounds()
		if err != nil {
			report("failed to get webview bounds", err)
			return
		}
		bounds.Size = sizeToWry(m.Size)
		if b := webview.bounds; b != nil {
			scaleFactor := window.ScaleFactor()
			b.setSize(orZero(m.Size.ToLogicalF32(scaleFactor)), windowSize(scaleFactor))
		}
		report("failed to set webview size", webview.SetBounds(bounds))
	case WebviewMessageSetPosition:
		bounds, err := webview.Bounds()
		if err != nil {
			report("failed to get webview bounds", err)
			return
		}
		bounds.Position = positionToWry(m.Position)
		if b := webview.bounds; b != nil {
			scaleFactor := window.ScaleFactor()
			b.setPosition(orZero(m.Position.ToLogicalF32(scaleFactor)), windowSize(scaleFactor))
		}
		report("failed to set webview position", webview.SetBounds(bounds))
	case WebviewMessageSetZoom:
		report("failed to set webview zoom", webview.Zoom(m.ScaleFactor))
	case WebviewMessageSetBackgroundColor:
		color := wry.RGBA{R: 255, G: 255, B: 255, A: 255}
		if m.Color != nil {
			color = wry.RGBA(*m.Color)
		}
		report("failed to set webview background color", webview.SetBackgroundColor(color))
	case WebviewMessageClearAllBrowsingData:
		report("failed to clear webview browsing data", webview.ClearAllBrowsingData())

	// Getters.

	case WebviewMessageURL:
		m.Send(sendResult(webview.URL()))
	case WebviewMessageCookies:
		m.Send(sendResult(webview.Cookies()))
	case WebviewMessageSetCookie:
		report("failed to set webview cookie", webview.SetCookie(&m.Cookie))
	case WebviewMessageDeleteCookie:
		report("failed to delete webview cookie", webview.DeleteCookie(&m.Cookie))
	case WebviewMessageCookiesForURL:
		m.Send(sendResult(webview.CookiesForURL(m.URL.String())))
	case WebviewMessageBounds:
		bounds, err := webview.Bounds()
		m.Send(sendResult(rectFromWry(bounds), err))
	case WebviewMessagePosition:
		bounds, err := webview.Bounds()
		if err != nil {
			m.Send(sendResult(dpi.PhysicalPosition{}, err))
			return
		}
		m.Send(sendResult(positionFromWry(bounds.Position).ToPhysicalI32(window.ScaleFactor())))
	case WebviewMessageSize:
		bounds, err := webview.Bounds()
		if err != nil {
			m.Send(sendResult(dpi.PhysicalSize{}, err))
			return
		}
		m.Send(sendResult(sizeFromWry(bounds.Size).ToPhysicalU32(window.ScaleFactor())))
	case WebviewMessageSetFocus:
		report("failed to focus webview", webview.Focus())
	case WebviewMessageSetAutoResize:
		bounds, err := webview.Bounds()
		if err != nil {
			report("failed to get webview bounds", err)
			return
		}
		webview.bounds = nil
		if m.AutoResize {
			scaleFactor := window.ScaleFactor()
			size := windowSize(scaleFactor)
			webview.bounds = &webviewBounds{}
			webview.bounds.setSize(orZero(sizeFromWry(bounds.Size).ToLogicalF32(scaleFactor)), size)
			webview.bounds.setPosition(orZero(positionFromWry(bounds.Position).ToLogicalF32(scaleFactor)), size)
		}
	case WebviewMessageWithWebview:
		platform, release := c.system.Webview(window.Window, webview.WebView)
		if release != nil {
			defer release()
		}
		m.F(platform)

	// Devtools.

	case WebviewMessageOpenDevTools:
		webview.OpenDevtools()
	case WebviewMessageCloseDevTools:
		webview.CloseDevtools()
	case WebviewMessageIsDevToolsOpen:
		m.Send(webview.IsDevtoolsOpen())
	default:
		slog.Error("tauri-runtime-wry: unknown webview message", "message", message)
	}
}

// innerSize is inner_size. On macOS the content view of a window with one webview that fills it is higher
// than what can be seen of it if there is a title bar, and the webview has the size that counts.
func (c *Context) innerSize(window *sharedWindow, webviews []*webviewWrapper, hasChildren bool) dpi.PhysicalSize {
	if c.system.OS() == OSMacOS && !hasChildren && len(webviews) > 0 {
		logical := c.system.WebviewFrameSize(webviews[0].WebView)
		return orZero(logical.ToPhysicalU32(window.ScaleFactor()))
	}
	return window.InnerSize()
}
