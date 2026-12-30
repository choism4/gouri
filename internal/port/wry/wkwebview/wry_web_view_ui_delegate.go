// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/wry_web_view_ui_delegate.rs. New windows and the
// panel for file uploads are macOS only.

package wkwebview

import (
	"log/slog"
	"slices"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// newWindow is a window that WebKit asked for and the application allowed. It has these references.
// webview is 0 until there is one.
type newWindow struct {
	nsWindow, webview, delegate ID
	closing, closed             bool
}

func (w *newWindow) drop() {
	w.closed = true
	if w.webview != 0 {
		sys.ViewRemoveFromSuperview(w.webview)
	}
	sys.Release(w.nsWindow)
	sys.Release(w.webview)
	sys.Release(w.delegate)
}

// newWindows is Rc<RefCell<Vec<NewWindow>>>. The delegate of each window in it has it too, so the
// windows stay open and alive after the web view that opened them has been closed, until the user closes
// them.
type newWindows struct{ all []*newWindow }

type wryNSWindowDelegateIvars struct {
	windows *newWindows
	entry   *newWindow
}

// Unlike upstream, let an allowed popup close its native window. AppKit
// sends windowWillClose: synchronously. Only that notification removes the
// entry, and either delegate can be called again during removal.
func (w *newWindow) close() {
	if w.nsWindow == 0 || w.closing || w.closed {
		return
	}
	w.closing = true
	mac.WindowClose(w.nsWindow)
}

// popupDidClose is webViewDidClose:. Keep the sender through WebKit's call.
func popupDidClose(self, webview ID) {
	sys.Autorelease(sys.Retain(webview))
	enterObject(windowDelegates, self, "webViewDidClose", func(d *wryNSWindowDelegateIvars) {
		if d.entry.webview == webview && webview != 0 {
			d.entry.close()
		}
	})
}

// ClosePopups runs on the main thread when the runtime ends. The openers
// may already be gone. Only the popup delegates still know all the windows.
func ClosePopups() {
	sys.AutoreleasePool(func() {
		for _, d := range windowDelegates {
			d.entry.close()
		}
	})
}

// popupWillClose is windowWillClose:. It gives up what may be the last references to the window that is
// being closed, so window is kept until the caller's autorelease pool ends. Upstream relies on AppKit for
// that.
func popupWillClose(self, window ID) {
	sys.Autorelease(sys.Retain(window))
	enterObject(windowDelegates, self, "windowWillClose", func(d *wryNSWindowDelegateIvars) {
		if d.entry.nsWindow == window && !d.entry.closed {
			d.windows.remove(window)
		}
	})
}

// newWryNSWindowDelegate returns an owned object, or 0.
func newWryNSWindowDelegate(windows *newWindows, entry *newWindow) ID {
	return newObject(windowDelegates, &wryNSWindowDelegateIvars{windows: windows, entry: entry}, mac.AllocWryNSWindowDelegate, sys.InitObject, func() {})
}

type wryWebViewUIDelegateIvars struct {
	newWindowReqHandler func(string, wry.NewWindowFeatures) wry.NewWindowResponse // nil on iOS
	newWindows          *newWindows
	permissionHandler   func(wry.PermissionKind) wry.PermissionResponse
	navigating          func(wry.Navigation) // of wry.Extension, can be nil
}

// uiRunOpenPanel is webView:runOpenPanelWithParameters:initiatedByFrame:completionHandler:. The panel
// runs the loop, so the application can do anything in here.
func uiRunOpenPanel(self, openPanelParams, handler ID) {
	// Wry retains the panel through the completion handler, including on
	// cancellation. WebKit can reenter the delegate while receiving the URLs.
	var openPanel ID
	answered(uiDelegates, self, "runOpenPanel", 0, func(*wryWebViewUIDelegateIvars) ID {
		// +[NSOpenPanel openPanel] returns nil when AppKit can't reach the
		// panel's XPC service, e.g. after the app bundle was replaced on
		// disk while running. Cancel the upload instead of panicking.
		openPanel = mac.OpenPanel()
		if openPanel == 0 {
			return 0
		}
		mac.OpenPanelSetCanChooseFiles(openPanel, true)
		mac.OpenPanelSetAllowsMultipleSelection(openPanel, mac.OpenPanelParametersAllowsMultipleSelection(openPanelParams))
		mac.OpenPanelSetCanChooseDirectories(openPanel, mac.OpenPanelParametersAllowsDirectories(openPanelParams))
		if mac.OpenPanelRunModal(openPanel) != nsModalResponseOK {
			return 0
		}
		return mac.OpenPanelURLs(openPanel)
	}, func(urls ID) {
		defer sys.Release(openPanel)
		defer sys.Release(urls)
		sys.CallBlockID(handler, urls)
	})
}

// uiRequestMediaCapturePermission is
// webView:requestMediaCapturePermissionForOrigin:initiatedByFrame:type:decisionHandler:. The system calls it since
// macOS 12 and iOS 15.
func uiRequestMediaCapturePermission(self ID, captureType int, decisionHandler ID) {
	answered(uiDelegates, self, "requestMediaCapturePermission", wkPermissionDecisionDeny, func(d *wryWebViewUIDelegateIvars) int {
		handler := d.permissionHandler
		if handler == nil {
			return wkPermissionDecisionGrant
		}
		// Call user's permission handler if set
		translateResponse := func(res wry.PermissionResponse) int {
			switch res {
			case wry.PermissionResponseAllow:
				return wkPermissionDecisionGrant
			case wry.PermissionResponseDefault:
				return wkPermissionDecisionPrompt
			default:
				return wkPermissionDecisionDeny
			}
		}
		switch captureType {
		case wkMediaCaptureTypeCamera:
			return translateResponse(handler(wry.PermissionKindCamera))
		case wkMediaCaptureTypeMicrophone:
			return translateResponse(handler(wry.PermissionKindMicrophone))
		case wkMediaCaptureTypeCameraAndMicrophone:
			mic := translateResponse(handler(wry.PermissionKindMicrophone))
			cam := translateResponse(handler(wry.PermissionKindCamera))
			switch {
			case mic == wkPermissionDecisionGrant && cam == wkPermissionDecisionGrant:
				return wkPermissionDecisionGrant
			case mic == wkPermissionDecisionDeny || cam == wkPermissionDecisionDeny:
				return wkPermissionDecisionDeny
			}
			return wkPermissionDecisionPrompt
		}
		return translateResponse(handler(wry.PermissionKindOther))
	}, func(decision int) { sys.CallBlockInt(decisionHandler, decision) })
}

// uiCreateWebView is
// webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:. The web view it returns is
// autoreleased; 0 opens nothing. WebKit raises an exception if it was not made with configuration.
func uiCreateWebView(self, webview, configuration, action, windowFeatures ID) ID {
	var created ID
	enterObject(uiDelegates, self, "createWebView", func(d *wryWebViewUIDelegateIvars) {
		created = d.createWebView(webview, configuration, action, windowFeatures)
	})
	return sys.Autorelease(created)
}

// createWebView returns an owned web view, or 0.
func (d *wryWebViewUIDelegateIvars) createWebView(webview, configuration, action, wkFeatures ID) ID {
	if d.newWindowReqHandler == nil {
		return 0
	}
	// Upstream panics if one of these is missing, for example the screen of a window that is not on one.
	// Wry unwraps request.URL(). If it is nil, pass the same empty string
	// as window.open("") to tauri-runtime-wry, which asks policy about about:blank.
	url, ok := requestAddress(sys.ActionRequest(action), true)
	if !ok {
		slog.Warn("wry: refused a new window with an unreadable request")
		return 0
	}
	currentWindow := sys.ViewWindow(webview)
	if currentWindow == 0 {
		slog.Warn("wry: refused a new window, the web view is in no window")
		return 0
	}
	defer sys.Release(currentWindow)
	screenFrame, ok := mac.WindowScreenFrame(currentWindow)
	if !ok {
		slog.Warn("wry: refused a new window, the window is on no screen")
		return 0
	}

	var features windowFeatures
	features.Width, features.Height = mac.WindowFeaturesWidth(wkFeatures), mac.WindowFeaturesHeight(wkFeatures)
	features.X, features.Y = mac.WindowFeaturesX(wkFeatures), mac.WindowFeaturesY(wkFeatures)
	// Lent to the application until it returns. It uses Clone for what it keeps.
	opener := NewOwned(sys.Retain(webview))
	defer opener.Release()
	target := NewOwned(sys.Retain(configuration))
	defer target.Release()
	request := wry.NewWindowFeatures{Opener: wry.NewWindowOpener{WebView: opener, TargetConfiguration: target}}
	if features.Width != nil && features.Height != nil {
		request.Size = &wry.LogicalSize{Width: *features.Width, Height: *features.Height}
	}
	if features.X != nil && features.Y != nil {
		request.Position = &tao.LogicalPosition{X: *features.X, Y: *features.Y}
	}

	tellNavigation(d.navigating, action, true)
	switch response := d.newWindowReqHandler(url, request).(type) {
	case wry.NewWindowResponseAllow:
		features.AllowsResizing = mac.WindowFeaturesAllowsResizing(wkFeatures)
		return d.openWindow(currentWindow, screenFrame, configuration, features)
	case wry.NewWindowResponseCreate:
		// Leave the application's UI delegate intact. As in wry, window.close()
		// does not close the managed native window or bypass its close policy.
		// The type says so in Rust. Every object of this package travels in an Owned, so its class is asked.
		// The reference is used up in every case, as upstream moves it in.
		created, ok := response.WebView.(Owned)
		if ok && created.Get() != 0 && mac.IsWKWebView(created.Get()) {
			return created.take()
		}
		slog.Error("wry: NewWindowResponseCreate needs a WKWebView in an Owned", "got", response.WebView)
		created.Release()
	}
	return 0
}

// openWindow makes the window for NewWindowResponseAllow and returns its web view, owned, or 0.
//
// Upstream quirk: the place on the screen ignores where the screen is, so it is wrong on all but the primary
// one.
func (d *wryWebViewUIDelegateIvars) openWindow(currentWindow ID, screenFrame NSRect, configuration ID, features windowFeatures) ID {
	defaults := mac.WindowFrame(currentWindow)
	or := func(v *float64, other float64) float64 {
		if v != nil {
			return *v
		}
		return other
	}
	size := NSSize{Width: or(features.Width, defaults.Size.Width), Height: or(features.Height, defaults.Size.Height)}
	position := NSPoint{X: or(features.X, defaults.Origin.X), Y: defaults.Origin.Y}
	if features.Y != nil {
		position.Y = screenFrame.Size.Height - *features.Y - size.Height
	}

	flags := nsWindowStyleMaskTitled | nsWindowStyleMaskClosable | nsWindowStyleMaskMiniaturizable
	if features.AllowsResizing == nil || *features.AllowsResizing {
		flags |= nsWindowStyleMaskResizable
	}

	// The window can be closed from inside each call below. Its delegate is made first and attached before
	// anything else happens to the window, so a close is always noticed; nothing is done with a closed window,
	// and WebKit gets no web view for it. Upstream attaches the delegate and adds the entry later, so such a
	// window would be shown again and stay for ever.
	windows := d.newWindows
	entry := &newWindow{}
	delegate := newWryNSWindowDelegate(windows, entry)
	if delegate == 0 {
		slog.Error("wry: the delegate of the new window cannot be created")
		return 0
	}
	// Disable auto-release when closing windows: NewWindow does that.
	window := mac.NewWindow(NSRect{Origin: position, Size: size}, flags)
	if window == 0 {
		slog.Error("wry: the new window cannot be created")
		sys.Release(delegate)
		return 0
	}
	entry.nsWindow, entry.delegate = window, delegate
	windows.all = append(windows.all, entry)
	// The entry can go away in each call.
	sys.Retain(window)
	defer sys.Release(window)
	sys.Retain(delegate) // the window does not keep it
	defer sys.Release(delegate)

	if mac.WindowSetDelegate(window, delegate); entry.closed {
		return 0
	}
	frame := mac.WindowFrame(window)
	webview := mac.NewWKWebView(frame, configuration)
	if webview == 0 {
		slog.Error("wry: the web view of the new window cannot be created")
		windows.remove(window)
		return 0
	}
	if entry.closed {
		sys.Release(webview)
		return 0
	}
	entry.webview = sys.Retain(webview) // the other reference is for the caller
	// Both delegate properties are weak. Use the popup's own delegate for
	// close only. It must not inherit the opener's UI or permission handlers.
	if sys.WebViewSetUIDelegate(webview, delegate); entry.closed {
		sys.Release(webview)
		return 0
	}
	if mac.WindowSetContentView(window, webview); !entry.closed {
		mac.WindowMakeKeyAndOrderFront(window)
	}
	if entry.closed {
		sys.Release(webview)
		return 0
	}
	return webview
}

func (w *newWindows) remove(window ID) {
	i := slices.IndexFunc(w.all, func(n *newWindow) bool { return n.nsWindow == window })
	if i < 0 {
		return
	}
	entry := w.all[i]
	w.all = slices.Delete(w.all, i, i+1)
	entry.drop()
}

// newWryWebViewUIDelegate returns an owned object, or 0. The handlers can be nil.
func newWryWebViewUIDelegate(
	newWindowReqHandler func(string, wry.NewWindowFeatures) wry.NewWindowResponse,
	permissionHandler func(wry.PermissionKind) wry.PermissionResponse,
) ID {
	return newObject(uiDelegates, &wryWebViewUIDelegateIvars{
		newWindowReqHandler: newWindowReqHandler,
		newWindows:          &newWindows{},
		permissionHandler:   permissionHandler,
	}, sys.AllocWryWebViewUIDelegate, sys.InitObject, func() {})
}
