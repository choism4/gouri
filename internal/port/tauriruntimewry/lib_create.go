// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: create_window, create_webview, the IPC handler and
// the focus listeners.
//
// Departures:
//   - NewWindowResponseCreate with a window that does not exist or has no webview denies the window,
//     where upstream panics.

package tauriruntimewry

import (
	"encoding/hex"
	"log/slog"
	"os"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
	jni "github.com/choism4/gouri/internal/port/wry/android"
)

// createWindow is create_window. It owns pending.
func createWindow(windowID tauriruntime.WindowID, webviewID WebviewID, eventLoop tao.EventLoopWindowTarget, c *Context, pending *tauriruntime.PendingWindow, afterWindowCreation func(tauriruntime.RawWindow)) (*windowWrapper, error) {
	defer pending.Close()
	builder, ok := pending.WindowBuilder.(WindowBuilderWrapper)
	if !ok {
		return nil, tauriruntime.InvalidArgumentError{What: "the window builder is not of this runtime"}
	}
	system := c.system.OS()
	attributes := &builder.inner.Window
	backgroundColor, isWindowTransparent := attributes.BackgroundColor, attributes.Transparent

	if system == OSMacOS && (builder.tabbingIdentifier == nil || attributes.Transparent || !attributes.Decorations) {
		builder.inner.Platform.AutomaticTabbing = false
	}
	if system.desktop() && (builder.preventOverflow != nil || builder.center) {
		if err := c.placeWindow(eventLoop, &builder); err != nil {
			slog.Error("Error creating window", "err", err)
			return nil, tauriruntime.CreateWindowError{}
		}
	}

	initialPosition, isFullscreen := attributes.Position, attributes.Fullscreen != nil
	if (system == OSMacOS || system == OSLinux) && isFullscreen && initialPosition != nil {
		// The window gets fullscreen on the monitor that it was placed on.
		monitors := eventLoop.AvailableMonitors()
		defer closeGTKMonitors(monitors...)
		if monitor, ok := findMonitorForPosition(monitors, initialPosition); ok {
			attributes.Fullscreen = &tao.Fullscreen{Monitor: &monitor}
		}
	}

	taoWindow, err := builder.inner.build(c.system, eventLoop)
	if err != nil {
		slog.Error("Error creating window", "err", err)
		return nil, tauriruntime.CreateWindowError{}
	}
	window := newSharedWindow(taoWindow, c)
	w := &windowWrapper{
		label:                pending.Label,
		inner:                window,
		windowEventListeners: eventListeners[WindowEventHandler]{},
	}
	// Upstream a local owns the window until it is returned, also while a panic unwinds.
	created := false
	defer func() {
		if !created {
			w.abandon()
		}
	}()

	// The position of the builder is that of the content, which is below the title bar.
	if system == OSMacOS && !isFullscreen && initialPosition != nil {
		window.SetOuterPosition(initialPosition)
	}
	c.WindowIDMap.Insert(window.Id(), windowID)
	if afterWindowCreation != nil {
		afterWindowCreation(c.system.RawWindow(window.Window))
	}

	focusedWebview := &focusCell{}
	window.multiwebview = pending.Multiwebview
	if pending.FixedWebviews && system == OSLinux {
		if gtk, ok := c.system.(gtkWebviewHost); ok {
			windows := c.mainThread.windows
			window.gtkRoom = gtk.addWebviewContainer(window.Window, func(size dpi.LogicalSizeF32) {
				if current := windows.get(windowID); current != nil && current.inner == window {
					current.sizeToRoom(size)
				}
			})
		}
	}
	if pending.Webview != nil {
		kind := webviewKindWindowContent
		if window.multiwebview {
			kind = webviewKindWindowChild
			w.hasChildren = true
		}
		webview, err := createWebview(kind, window, newWindowIDCell(windowID), webviewID, c, pending.Webview, focusedWebview)
		if err != nil {
			return nil, err
		}
		w.webviews = append(w.webviews, webview)
	}
	c.setWindowsFields(w, backgroundColor, isWindowTransparent, focusedWebview)
	created = true
	return w, nil
}

// placeWindow makes the window small enough for its monitor and centers it, as far as the builder says so.
func (c *Context) placeWindow(eventLoop tao.EventLoopWindowTarget, builder *WindowBuilderWrapper) error {
	attributes := &builder.inner.Window
	monitor, ok := eventLoop.PrimaryMonitor()
	if ok {
		defer closeGTKMonitors(monitor)
	}
	if attributes.Position != nil {
		monitors := eventLoop.AvailableMonitors()
		defer closeGTKMonitors(monitors...)
		monitor, ok = findMonitorForPosition(monitors, attributes.Position)
	}
	if !ok {
		return nil
	}
	scaleFactor := monitor.ScaleFactor()
	workArea := c.system.WorkArea(monitor, c.monitorLayout)
	desiredSize := attributes.InnerSize
	if desiredSize == nil {
		desiredSize = dpi.PhysicalSize{Width: 800, Height: 600}
	}
	clamped, err := attributes.InnerSizeConstraints.Clamp(desiredSize, scaleFactor)
	if err != nil {
		return err
	}
	innerSize, err := clamped.ToPhysicalU32(scaleFactor)
	if err != nil {
		return err
	}
	windowSize := innerSize

	// On Windows the shadow at the left and the right is part of the window. It counts for the position,
	// but not for the size. The one at the bottom does not matter.
	shadowWidth := uint32(0)
	if c.system.OS() == OSWindows && attributes.Decorations {
		if left, top, right, ok := c.system.AdjustWindowRect(); ok {
			shadowWidth = uint32(right - left)
			windowSize.Height += uint32(-top)
		}
	}

	if builder.preventOverflow != nil {
		margin, err := builder.preventOverflow.ToPhysicalU32(scaleFactor)
		if err != nil {
			return err
		}
		// This wraps around for a margin that is larger than the work area, as a release build does.
		constraint := dpi.PhysicalSize{
			Width:  workArea.Size.Width - margin.Width,
			Height: workArea.Size.Height - margin.Height,
		}
		if windowSize.Width > constraint.Width || windowSize.Height > constraint.Height {
			if windowSize.Width > constraint.Width {
				innerSize.Width -= min(innerSize.Width, windowSize.Width-constraint.Width)
				windowSize.Width = constraint.Width
			}
			if windowSize.Height > constraint.Height {
				innerSize.Height -= min(innerSize.Height, windowSize.Height-constraint.Height)
				windowSize.Height = constraint.Height
			}
			attributes.InnerSize = innerSize
		}
	}

	if builder.center {
		windowSize.Width += shadowWidth
		position, err := CalculateWindowCenterPosition(windowSize, workArea).ToLogicalF64(scaleFactor)
		if err != nil {
			return err
		}
		attributes.Position = position
	}
	return nil
}

// webviewKind is WebviewKind.
type webviewKind int

const (
	// webviewKindWindowContent is a webview that is the entire content of the window.
	webviewKindWindowContent webviewKind = iota
	// webviewKindWindowChild is a child of the window, which can have others too.
	webviewKindWindowChild
)

const webview2MissingMessage = `Could not find the WebView2 Runtime.

Make sure it is installed or download it from <A href="https://developer.microsoft.com/en-us/microsoft-edge/webview2">https://developer.microsoft.com/en-us/microsoft-edge/webview2</A>

You may have it installed on another user account, but it is not available for this one.
`

// openWebContext finds or makes the context of a webview. The first one of all is the only one that can be
// automated.
func (c *Context) openWebContext(key webContextKey, dataDirectory *string, label string, automationEnabled bool) *WebContext {
	contexts := c.mainThread.WebContext.contexts
	if webContext := contexts[key]; webContext != nil {
		webContext.ReferencedByWebviews[label] = struct{}{}
		return webContext
	}
	inner := wry.NewWebContextWithFactory(dataDirectory, c.system.WebContexts())
	inner.SetAllowsAutomation(automationEnabled && len(contexts) == 0)
	webContext := &WebContext{
		Inner:                     inner,
		ReferencedByWebviews:      map[string]struct{}{label: {}},
		RegisteredCustomProtocols: map[string]struct{}{},
	}
	contexts[key] = webContext
	return webContext
}

// createWebview is create_webview. It owns pending and borrows window.
func createWebview(kind webviewKind, window *sharedWindow, windowID *windowIDCell, id WebviewID, c *Context, pending *tauriruntime.PendingWebview, focusedWebview *focusCell) (*webviewWrapper, error) {
	defer pending.Close()
	system := c.system.OS()
	if !c.webviewRuntimeInstalled {
		if system == OSWindows && !c.debugAssertions {
			c.system.WebviewRuntimeMissing(webview2MissingMessage)
		}
		if system != OSMacOS {
			return nil, tauriruntime.WebviewRuntimeNotInstalledError{}
		}
		slog.Warn("WebKit webview runtime not found, attempting to create webview anyway.")
	}

	attributes, label := pending.WebviewAttributes, pending.Label
	if b := attributes.Bounds; b != nil && (b.Position == nil || b.Size == nil) {
		return nil, errNil("position or size")
	}
	automationEnabled := os.Getenv("TAURI_WEBVIEW_AUTOMATION") == "true"
	key := newWebContextKey(attributes.DataDirectory)
	webContext := c.openWebContext(key, attributes.DataDirectory, label, automationEnabled)

	if _, gtk := c.system.(gtkDocumentSource); system == OSLinux && gtk {
		if err := checkGTKContext(webContext.Inner.OS()); err != nil {
			delete(webContext.ReferencedByWebviews, label)
			return nil, tauriruntime.CreateWebviewError{Err: err}
		}
	}
	builder := wry.NewWebViewBuilderWithWebContextAndDefaults(webContext.Inner, c.debugAssertions).
		WithID(label).
		WithFocused(attributes.Focus).
		WithTransparent(attributes.Transparent).
		WithAcceptFirstMouse(attributes.AcceptFirstMouse).
		WithIncognito(attributes.Incognito).
		WithClipboard(attributes.Clipboard).
		WithHotkeysZoom(attributes.ZoomHotkeysEnabled).
		WithGeneralAutofillEnabled(attributes.GeneralAutofillEnabled)

	if pending.URL != "about:blank" {
		builder.WithURL(pending.URL)
	}
	if system == OSWindows || system == OSAndroid {
		builder.WithHTTPSScheme(attributes.UseHTTPSScheme)
	}
	if policy := attributes.BackgroundThrottling; policy != nil {
		switch *policy {
		case tauriutils.BackgroundThrottlingDisabled:
			builder.WithBackgroundThrottling(wry.BackgroundThrottlingDisabled)
		case tauriutils.BackgroundThrottlingSuspend:
			builder.WithBackgroundThrottling(wry.BackgroundThrottlingSuspend)
		case tauriutils.BackgroundThrottlingThrottle:
			builder.WithBackgroundThrottling(wry.BackgroundThrottlingThrottle)
		}
	}
	if attributes.JavaScriptDisabled {
		builder.WithJavaScriptDisabled()
	}
	if color := attributes.BackgroundColor; color != nil {
		builder.WithBackgroundColor(wry.RGBA(*color))
	}

	if attributes.DragDropHandlerEnabled {
		builder.WithDragDropHandler(func(event wry.DragDropEvent) bool {
			var message WebviewMessage
			if event := dragDropEvent(event); kind == webviewKindWindowContent {
				message = WebviewMessageSynthesizedWindowEvent{Event: SynthesizedWindowEventDragDrop{event}}
			} else {
				message = WebviewMessageWebviewEvent{Event: tauriruntime.WebviewEventDragDrop{Event: event}}
			}
			_ = c.Proxy.send(MessageWebview{WindowID: windowID.get(), WebviewID: id, Message: message})
			return true
		})
	}
	if handler := pending.NavigationHandler; handler != nil {
		builder.WithNavigationHandler(func(raw string) bool {
			u, err := url.Parse(raw)
			if ask := pending.Extension.Unreadable; err != nil && ask != nil { // not in Tauri
				return ask(raw)
			}
			return err != nil || handler(u)
		})
	}
	if handler := pending.NewWindowHandler; handler != nil {
		builder.WithNewWindowReqHandler(func(raw string, features wry.NewWindowFeatures) wry.NewWindowResponse {
			return c.newWindowRequested(handler, raw, features)
		})
	}
	if handler := pending.DocumentTitleChangedHandler; handler != nil {
		builder.WithDocumentTitleChangedHandler(handler)
	}
	if handler := pending.PermissionRequestHandler; handler != nil {
		builder.WithPermissionHandler(func(kind wry.PermissionKind) wry.PermissionResponse {
			return ToWryPermissionResponse(handler(FromWryPermissionKind(kind)))
		})
	}

	var bounds *webviewBounds
	if b := attributes.Bounds; b != nil {
		builder.WithBounds(rectToWry(*b))
		if attributes.AutoResize {
			scaleFactor := window.ScaleFactor()
			windowSize := window.webviewRoom(scaleFactor)
			bounds = &webviewBounds{}
			bounds.setPosition(orZero(b.Position.ToLogicalF32(scaleFactor)), windowSize)
			bounds.setSize(orZero(b.Size.ToLogicalF32(scaleFactor)), windowSize)
		}
	} else if window.multiwebview {
		builder.WithBounds(rectToWry(tauriruntime.Rect{Position: dpi.LogicalPosition{}, Size: window.InnerSize()}))
		bounds = &webviewBounds{widthRate: 1, heightRate: 1}
	}

	if handler := pending.DownloadHandler; handler != nil {
		builder.WithDownloadStartedHandler(func(raw string, path *string) bool {
			u, err := url.Parse(raw)
			return err == nil && handler(tauriruntime.DownloadEventRequested{URL: u, Destination: path})
		})
		builder.WithDownloadCompletedHandler(func(raw string, path *string, success bool) {
			if u, err := url.Parse(raw); err == nil {
				handler(tauriruntime.DownloadEventFinished{URL: u, Path: path, Success: success})
			}
		})
	}
	if handler := pending.OnPageLoadHandler; handler != nil {
		builder.WithOnPageLoadHandler(func(event wry.PageLoadEvent, raw string) {
			if u, err := url.Parse(raw); err == nil {
				e := tauriruntime.PageLoadEventStarted
				if event == wry.PageLoadFinished {
					e = tauriruntime.PageLoadEventFinished
				}
				handler(u, e)
			}
		})
	}
	if attributes.UserAgent != nil {
		builder.WithUserAgent(*attributes.UserAgent)
	}
	if attributes.ProxyURL != nil {
		config, err := parseProxyURL(attributes.ProxyURL)
		if err != nil {
			return nil, err
		}
		builder.WithProxyConfig(config)
	}

	if system == OSWindows {
		if attributes.AdditionalBrowserArgs != nil {
			builder.WithAdditionalBrowserArgs(*attributes.AdditionalBrowserArgs)
		}
		builder.WithTheme(wryTheme(window.Theme()))
		style := wry.ScrollBarStyleDefault
		if attributes.ScrollBarStyle == tauriruntime.ScrollBarStyleFluentOverlay {
			style = wry.ScrollBarStyleFluentOverlay
		}
		builder.WithScrollBarStyle(style)
		builder.WithBrowserExtensionsEnabled(attributes.BrowserExtensionsEnabled)
		builder.WithBrowserAcceleratorKeys(attributes.BrowserAcceleratorKeys)
		// The legacy Apple-only data store identifier must not change the
		// WebView2 profile of an existing Windows installation.
		if profileID := attributes.ProfileIdentifier; profileID != nil {
			builder.WithProfileName(hex.EncodeToString(profileID[:]))
		}
	}
	if (system == OSWindows || system == OSLinux) && attributes.ExtensionsPath != nil {
		builder.WithExtensionsPath(*attributes.ExtensionsPath)
	}

	if system == OSMacOS || system == OSIOS {
		profileID := attributes.ProfileIdentifier
		if profileID == nil {
			profileID = attributes.DataStoreIdentifier
		}
		if profileID != nil {
			builder.WithDataStoreIdentifier(*profileID)
		}
		builder.WithAllowLinkPreview(attributes.AllowLinkPreview)
		if handler := pending.OnWebContentProcessTerminateHandler; handler != nil {
			builder.WithOnWebContentProcessTerminateHandler(handler)
		} else {
			builder.WithOnWebContentProcessTerminateHandler(func() { c.reloadWebview(windowID.get(), id) })
		}
	}
	if system == OSIOS {
		builder.WithLimitNavigationsToAppBoundDomains(attributes.LimitNavigationsToAppBoundDomains)
		if attributes.InputAccessoryViewBuilder != nil {
			builder.WithInputAccessoryViewBuilder(attributes.InputAccessoryViewBuilder)
		}
	}
	if system == OSMacOS && attributes.TrafficLightPosition != nil {
		builder.WithTrafficLightInset(positionToWry(attributes.TrafficLightPosition))
	}

	// create_ipc_handler. Upstream delivers the message without a sender.
	var sender func(*http.Extensions)
	if system == OSLinux {
		sender = gtkSender(c.system, label, attributes.InitializationScripts)
	}
	handler := pending.IpcHandler
	builder.WithIPCHandler(func(request http.Request[string]) {
		if (system == OSIOS || system == OSMacOS) && !webKitMessageSender(label, request.Extensions) {
			return
		}
		if system == OSWindows && !windowsMessageSender(label, request.Extensions) {
			return
		}
		if system == OSAndroid && !androidMessageSender(label, request.Extensions) {
			return
		}
		if handler == nil {
			return
		}
		if sender != nil {
			sender(request.Extensions)
		}
		handler(tauriruntime.DetachedWebview{Label: label, Dispatcher: WryWebviewDispatcher{windowID, id, c}}, request)
	})
	extension := pending.Extension
	if system == OSMacOS {
		extension.WebKitViewHandlers = true
	}
	for _, script := range attributes.InitializationScripts {
		if script.GlobalDeclarations && script.ForMainFrameOnly && (system == OSLinux || system == OSMacOS) {
			extension.WebKitGlobals = script.Script
			continue
		}
		builder.WithInitializationScriptForMainOnly(script.Script, script.ForMainFrameOnly)
	}
	builder.WithExtension(extension)
	for scheme, protocol := range pending.UriSchemeProtocols {
		if system == OSLinux {
			// A context takes a scheme only once there.
			if _, ok := webContext.RegisteredCustomProtocols[scheme]; ok {
				continue
			}
			webContext.RegisteredCustomProtocols[scheme] = struct{}{}
		}
		builder.WithAsynchronousCustomProtocol(scheme, func(webviewID wry.WebViewID, request http.Request[[]byte], responder *wry.RequestAsyncResponder) {
			protocol(webviewID, request, responder.Respond)
		})
	}
	if c.devtools {
		builder.WithDevtools(attributes.Devtools == nil || *attributes.Devtools)
	}
	if handler := pending.OnWebviewCreated; system == OSAndroid && handler != nil {
		builder.OnWebViewCreated(func(context any) error { return handler(c.system.CreationContext(context)) })
	}

	// Transfer the platform references last. WebKitGTK only borrows its related view.
	switch system {
	case OSMacOS:
		if configuration := attributes.WebviewConfiguration.Take(); configuration != nil {
			builder.WithWebViewConfiguration(configuration)
		}
	case OSWindows:
		if environment := attributes.Environment.Take(); environment != nil {
			builder.WithEnvironment(environment)
		}
	case OSLinux:
		// pending.Close releases this reference on both success and failure.
		if relatedView := attributes.RelatedView.Get(); relatedView != nil {
			builder.WithRelatedView(relatedView)
		}
	}

	webview, err := c.buildWebview(kind, window, builder)
	if err != nil {
		return nil, tauriruntime.CreateWebviewError{Err: err}
	}
	created := false
	defer func() {
		if !created { // a panic
			_ = webview.Close()
		}
	}()

	if resize := c.system.ResizeHandler(); resize != nil && kind == webviewKindWindowContent {
		switch {
		case system == OSLinux:
			resize.AttachWebview(webview)
		case system == OSWindows && window.IsResizable() && !window.IsDecorated():
			resize.AttachWindow(window.Window)
		}
	}
	if system == OSWindows {
		c.addFocusChangeListeners(webview, windowID, id, focusedWebview, label)
		_ = c.system.AddFullscreenListener(webview, func(containsFullscreenElement bool) {
			_ = c.Proxy.send(MessageWindow{windowID.get(), WindowMessageSetFullscreen{Fullscreen: containsFullscreenElement}})
		})
	}

	if automationEnabled {
		key = webContextKey{}
	}
	created = true
	return &webviewWrapper{
		WebView:               webview,
		label:                 label,
		id:                    id,
		refs:                  1,
		contextStore:          c.mainThread.WebContext,
		webviewEventListeners: eventListeners[WebviewEventHandler]{},
		contextKey:            key,
		bounds:                bounds,
		system:                c.system,
	}, nil
}

func (c *Context) buildWebview(kind webviewKind, window *sharedWindow, builder *wry.WebViewBuilder) (*wry.WebView, error) {
	backend, handle := c.system.Webviews(), hasWindowHandle{c.system, window.Window}
	switch {
	case c.system.OS() == OSLinux:
		if room := window.gtkRoom; room != nil && kind == webviewKindWindowChild {
			return builder.BuildGTKWith(backend, room.widget)
		}
		// The box leaves room for a menu bar, and it can hold several webviews.
		vbox := c.system.DefaultVBox(window.Window)
		if vbox == nil { // upstream panics
			return nil, errNil("vbox")
		}
		return builder.BuildGTKWith(backend, vbox)
	case kind == webviewKindWindowChild:
		return builder.BuildAsChildWith(backend, handle)
	default:
		return builder.BuildWith(backend, handle)
	}
}

// dragDropEvent is the match in the drag and drop handler.
func dragDropEvent(event wry.DragDropEvent) tauriruntime.DragDropEvent {
	position := func(p [2]int32) dpi.PhysicalPositionF64 {
		return dpi.PhysicalPositionF64{X: float64(p[0]), Y: float64(p[1])}
	}
	switch event := event.(type) {
	case wry.DragDropEnter:
		return tauriruntime.DragDropEventEnter{Paths: event.Paths, Position: position(event.Position)}
	case wry.DragDropOver:
		return tauriruntime.DragDropEventOver{Position: position(event.Position)}
	case wry.DragDropDrop:
		return tauriruntime.DragDropEventDrop{Paths: event.Paths, Position: position(event.Position)}
	default:
		return tauriruntime.DragDropEventLeave{}
	}
}

// newWindowRequested is the handler for window.open.
func (c *Context) newWindowRequested(handler tauriruntime.NewWindowHandler, raw string, features wry.NewWindowFeatures) wry.NewWindowResponse {
	if raw == "" {
		raw = "about:blank"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return wry.NewWindowResponseDeny{}
	}
	lending := lend(c.system, c.releaseOnMainThread)
	defer lending.end()
	response := handler(u, tauriruntime.NewNewWindowFeatures(
		(*dpi.LogicalSize)(features.Size), (*dpi.LogicalPosition)(features.Position), c.system.LendOpener(features.Opener, lending)))
	switch response := response.(type) {
	case tauriruntime.NewWindowResponseAllow:
		return wry.NewWindowResponseAllow{}
	case tauriruntime.NewWindowResponseCreate:
		if !c.system.OS().desktop() {
			return wry.NewWindowResponseDeny{}
		}
		w := c.mainThread.windows.get(response.WindowID)
		if w == nil || len(w.webviews) == 0 {
			slog.Error("tauri-runtime-wry: the window for a new page does not exist or has no webview", "window", response.WindowID)
			return wry.NewWindowResponseDeny{}
		}
		native, err := c.system.NewWindowWebview(w.webviews[0].WebView)
		if err != nil {
			slog.Error("tauri-runtime-wry: cannot use the webview for a new page", "err", err)
			return wry.NewWindowResponseDeny{}
		}
		return wry.NewWindowResponseCreate{WebView: native}
	default:
		return wry.NewWindowResponseDeny{}
	}
}

// reloadWebview is what happens if the web content process ends and the application has no handler.
func (c *Context) reloadWebview(windowID tauriruntime.WindowID, id WebviewID) {
	w := c.mainThread.windows.get(windowID)
	if w == nil {
		slog.Error("failed to get window")
		return
	}
	webview := w.webview(id)
	if webview == nil {
		slog.Error("failed to find webview")
		return
	}
	webview.clone()
	defer webview.drop()
	if err := webview.Reload(); err != nil {
		slog.Error("failed to reload webview", "err", err)
		return
	}
	slog.Debug("webview reloaded")
}

// addFocusChangeListeners is add_focus_change_listeners (Windows). It keeps the runtime from reporting the
// focus twice, and remembers which webview had it.
func (c *Context) addFocusChangeListeners(webview *wry.WebView, windowID *windowIDCell, id WebviewID, focused *focusCell, label string) {
	send := func(hasFocus bool) {
		_ = c.Proxy.send(MessageWebview{WindowID: windowID.get(), WebviewID: id, Message: WebviewMessageSynthesizedWindowEvent{Event: SynthesizedWindowEventFocused{hasFocus}}})
	}
	gotErr, lostErr := c.system.AddFocusListeners(webview, func() {
		// The focus can also go from one webview of the window to another, which is no event of the window.
		alreadyFocused := focused.state.kind != focusBlured
		focused.state = focusState{kind: focusWebviewFocused, label: label, has: true}
		if !alreadyFocused {
			send(true)
		}
	}, func() {
		// If another webview has got the focus, it has reported that before this one lost it.
		if focused.state.kind == focusWebviewFocused && focused.state.label == label {
			focused.state = focusState{kind: focusBlured, label: label, has: true}
			send(false)
		}
	})
	if gotErr != nil {
		slog.Error("Failed to attach WebView2 `add_GotFocus` handler, `WindowEvent::Focused` will not be sent", "err", gotErr)
	} else if lostErr != nil {
		slog.Error("Failed to attach WebView2 `add_LostFocus` handler, `WindowEvent::Focused` will not be sent", "err", lostErr)
	}
}

// Android supplies the sender independently of the script, headers and request URI. Do not dispatch when that
// evidence is missing.
func androidMessageSender(label string, ext *http.Extensions) bool {
	doc, ok := http.GetExtension[jni.CommittedDocument](ext)
	if !ok || !doc.MainFrame || doc.URL == "" {
		slog.Warn("tauri-runtime-wry: missing Android main-frame document")
		return false
	}
	ext.Insert(tauriruntime.CommittedSender{Label: label, URL: doc.URL, MainFrame: true})
	return true
}

// Only WebKit's message frame can attest the sender. A protocol load
// has no equivalent caller proof, even when its target is the main frame.
func webKitMessageSender(label string, ext *http.Extensions) bool {
	sender, ok := http.GetExtension[wry.RequestSender](ext)
	if !ok || !sender.ThisWebView {
		slog.Warn("tauri-runtime-wry: missing or foreign WebKit sender")
		return false
	}
	ext.Insert(tauriruntime.CommittedSender{Label: label, URL: sender.URL, MainFrame: sender.MainFrame})
	return true
}

// WebView2's ICoreWebView2.add_WebMessageReceived fires only for the top-level
// document (iframes go to ICoreWebView2Frame2.add_WebMessageReceived), as
// proven by TestNativeMessageSources and TestNativeWebMessageSenderProof. Drop
// any message without a verified non-empty main-frame sender.
func windowsMessageSender(label string, ext *http.Extensions) bool {
	sender, ok := http.GetExtension[wry.RequestSender](ext)
	if !ok || !sender.ThisWebView || !sender.MainFrame || sender.URL == "" {
		slog.Warn("tauri-runtime-wry: missing or invalid WebView2 sender")
		return false
	}
	ext.Insert(tauriruntime.CommittedSender{Label: label, URL: sender.URL, MainFrame: true})
	return true
}
