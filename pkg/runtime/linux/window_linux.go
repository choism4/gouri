//go:build linux

package linux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/ebitengine/purego"
)

// ErrWindowClosed is returned when operating on a closed Window.
var ErrWindowClosed = errors.New("linux: window is closed")

var _ core.Window = (*Window)(nil)

var (
	scriptMsgTrampolineOnce sync.Once
	scriptMsgTrampoline     uintptr

	destroyTrampolineOnce sync.Once
	destroyTrampoline     uintptr

	menuActivateTrampolineOnce sync.Once
	menuActivateTrampoline     uintptr

	windowRegistryMu sync.RWMutex
	windowNextID     atomic.Uintptr
	windowByID       = make(map[uintptr]*Window)

	menuActionMu     sync.RWMutex
	menuActionNextID atomic.Uintptr
	menuActions      = make(map[uintptr]menuActionBinding)
)

type menuActionBinding struct {
	app  *App
	win  *Window
	id   string
	role string
}

func ensureScriptMsgTrampoline() uintptr {
	scriptMsgTrampolineOnce.Do(func() {
		scriptMsgTrampoline = purego.NewCallback(func(_manager uintptr, jsResult uintptr, userData uintptr) {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win == nil || jsResult == 0 {
				return
			}
			raw := extractWebKitScriptMessage(win.libs, jsResult)
			if len(raw) == 0 {
				return
			}
			if win.tryHandleMainThreadWindowIPC(raw) {
				return
			}
			go win.handleIPCMessage(raw)
		})
	})
	return scriptMsgTrampoline
}

func ensureDestroyTrampoline() uintptr {
	destroyTrampolineOnce.Do(func() {
		destroyTrampoline = purego.NewCallback(func(_widget uintptr, userData uintptr) {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win != nil {
				win.cleanupFromDestroySignal()
			}
		})
	})
	return destroyTrampoline
}

func ensureMenuActivateTrampoline() uintptr {
	menuActivateTrampolineOnce.Do(func() {
		menuActivateTrampoline = purego.NewCallback(func(_item uintptr, userData uintptr) {
			menuActionMu.RLock()
			binding, ok := menuActions[userData]
			menuActionMu.RUnlock()
			if !ok || binding.app == nil {
				return
			}
			binding.app.dispatchMenuAction(binding)
		})
	})
	return menuActivateTrampoline
}

func extractWebKitScriptMessage(l *nativeLibs, jsResult uintptr) []byte {
	if l == nil || jsResult == 0 {
		return nil
	}
	jscVal := l.webkitJavascriptResultGetJSValue(jsResult)
	if jscVal == 0 {
		return nil
	}
	if l.jscValueIsString(jscVal) != 0 {
		cStr := l.jscValueToString(jscVal)
		if cStr == nil {
			return nil
		}
		s := cStringToGo(cStr)
		l.gFree(unsafe.Pointer(cStr))
		if s == "" {
			return nil
		}
		return []byte(s)
	}
	if l.jscValueToJSON != nil {
		isObj := l.jscValueIsObject != nil && l.jscValueIsObject(jscVal) != 0
		isArr := l.jscValueIsArray != nil && l.jscValueIsArray(jscVal) != 0
		if isObj || isArr {
			cJSON := l.jscValueToJSON(jscVal, 0)
			if cJSON == nil {
				return nil
			}
			raw := []byte(cStringToGo(cJSON))
			l.gFree(unsafe.Pointer(cJSON))
			return validateScriptMessageJSON(raw)
		}
	}
	return nil
}

// Window implements core.Window backed by GTK3 GtkWindow + WebKitGTK WebKitWebView.
type Window struct {
	id   string
	app  *App
	libs *nativeLibs

	mu             sync.Mutex
	closed         bool
	maximized      bool
	regID          uintptr
	gtkWin         uintptr
	webView        uintptr
	ucc            uintptr
	msgSignalID    uintptr
	destroySigID   uintptr
	menuActionIDs  []uintptr
}

// ID returns the window label/identifier.
func (w *Window) ID() string {
	return w.id
}

// NativeHandle returns the underlying GtkWindow pointer as uintptr (or 0 if closed).
func (w *Window) NativeHandle() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return w.gtkWin
}

// SetTitle updates the native GtkWindow title on the main thread.
func (w *Window) SetTitle(title string) {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return
	}
	gtkWin := w.gtkWin
	w.mu.Unlock()

	w.runOnMain(func() {
		w.libs.gtkWindowSetTitle(gtkWin, title)
	})
}

// SetSize resizes the native GtkWindow on the main thread.
func (w *Window) SetSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return
	}
	gtkWin := w.gtkWin
	w.mu.Unlock()

	w.runOnMain(func() {
		w.libs.gtkWindowResize(gtkWin, int32(width), int32(height))
	})
}

// Show makes the native GtkWindow visible and brings it to front on the main thread.
func (w *Window) Show() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	gtkWin := w.gtkWin
	w.mu.Unlock()

	DispatchMainSync(func() {
		w.libs.gtkWidgetShowAll(gtkWin)
		if w.app == nil || !w.app.smokeTest {
			w.libs.gtkWindowPresent(gtkWin)
		}
	})
	return nil
}

// Focus presents and focuses the native GtkWindow on the main thread.
func (w *Window) Focus() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	gtkWin := w.gtkWin
	w.mu.Unlock()

	DispatchMainSync(func() {
		w.libs.gtkWidgetShowAll(gtkWin)
		w.libs.gtkWindowPresent(gtkWin)
	})
	return nil
}

// Hide hides the native GtkWindow on the main thread.
func (w *Window) Hide() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	gtkWin := w.gtkWin
	w.mu.Unlock()

	DispatchMainSync(func() {
		w.libs.gtkWidgetHide(gtkWin)
	})
	return nil
}

// IsVisible reports whether the native GtkWindow is currently visible.
func (w *Window) IsVisible() bool {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return false
	}
	gtkWin := w.gtkWin
	w.mu.Unlock()

	var visible bool
	DispatchMainSync(func() {
		visible = w.libs.gtkWidgetGetVisible(gtkWin) != 0
	})
	return visible
}

// SetPosition moves the native GtkWindow to (x, y) on the main thread.
func (w *Window) SetPosition(x, y int) error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	gtkWin := w.gtkWin
	w.mu.Unlock()

	DispatchMainSync(func() {
		w.libs.gtkWindowMove(gtkWin, int32(x), int32(y))
	})
	return nil
}

// StartDragging initiates a native GTK3 window move drag using the current
// pointer coordinates and event timestamp.
func (w *Window) StartDragging() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	gtkWin := w.gtkWin
	w.mu.Unlock()

	DispatchMainSync(func() {
		if w.libs.gtkWindowBeginMoveDrag == nil {
			return
		}
		var rootX, rootY int32
		if w.libs.gdkDisplayGetDefault != nil &&
			w.libs.gdkDisplayGetDefaultSeat != nil &&
			w.libs.gdkSeatGetPointer != nil &&
			w.libs.gdkDeviceGetPosition != nil {
			if disp := w.libs.gdkDisplayGetDefault(); disp != 0 {
				if seat := w.libs.gdkDisplayGetDefaultSeat(disp); seat != 0 {
					if ptr := w.libs.gdkSeatGetPointer(seat); ptr != 0 {
						var screen uintptr
						w.libs.gdkDeviceGetPosition(ptr, &screen, &rootX, &rootY)
					}
				}
			}
		}
		var ts uint32
		if w.libs.gtkGetCurrentEventTime != nil {
			ts = w.libs.gtkGetCurrentEventTime()
		}
		w.libs.gtkWindowBeginMoveDrag(gtkWin, 1, rootX, rootY, ts)
	})
	return nil
}

// ToggleMaximize toggles the maximized state of the native GtkWindow on the main thread.
func (w *Window) ToggleMaximize() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	gtkWin := w.gtkWin
	w.mu.Unlock()

	DispatchMainSync(func() {
		isMax := false
		if w.libs.gtkWindowIsMaximized != nil {
			isMax = w.libs.gtkWindowIsMaximized(gtkWin) != 0
		} else {
			w.mu.Lock()
			isMax = w.maximized
			w.mu.Unlock()
		}
		if isMax {
			w.libs.gtkWindowUnmaximize(gtkWin)
			w.mu.Lock()
			w.maximized = false
			w.mu.Unlock()
		} else {
			w.libs.gtkWindowMaximize(gtkWin)
			w.mu.Lock()
			w.maximized = true
			w.mu.Unlock()
		}
	})
	return nil
}

// Eval evaluates JavaScript inside the window's WebKitWebView on the main thread.
func (w *Window) Eval(js string) error {
	w.mu.Lock()
	if w.closed || w.webView == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	wv := w.webView
	w.mu.Unlock()

	w.runOnMain(func() {
		w.libs.evalJS(wv, js)
	})
	return nil
}

// LoadURL navigates the WebKitWebView to rawURL (supports http://, https://, gouri://, about:, file://).
func (w *Window) LoadURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("loadURL: empty URL")
	}
	if _, err := url.Parse(rawURL); err != nil {
		return fmt.Errorf("loadURL: parse %q: %w", rawURL, err)
	}

	w.mu.Lock()
	if w.closed || w.webView == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	wv := w.webView
	w.mu.Unlock()

	w.runOnMain(func() {
		w.libs.webkitWebViewLoadURI(wv, rawURL)
	})
	return nil
}

// LoadHTML loads an inline HTML string into the WebKitWebView with an optional baseURL.
func (w *Window) LoadHTML(html, baseURL string) error {
	w.mu.Lock()
	if w.closed || w.webView == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	wv := w.webView
	w.mu.Unlock()

	w.runOnMain(func() {
		basePtr, keep := goStringToCBytes(baseURL)
		w.libs.webkitWebViewLoadHTML(wv, html, basePtr)
		runtime.KeepAlive(keep)
	})
	return nil
}

// Close closes the native GtkWindow and cleans up WebKitGTK/GObject resources.
func (w *Window) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	regID := w.regID
	gtkWin := w.gtkWin
	ucc := w.ucc
	msgSig := w.msgSignalID
	destroySig := w.destroySigID
	menuIDs := w.menuActionIDs
	w.gtkWin = 0
	w.webView = 0
	w.ucc = 0
	w.msgSignalID = 0
	w.destroySigID = 0
	w.menuActionIDs = nil
	w.mu.Unlock()

	cleanupWindowRegistry(regID, menuIDs)
	remaining := w.app.removeWindow(w)

	w.runOnMain(func() {
		cleanupGTKWindow(w.libs, gtkWin, ucc, msgSig, destroySig, true)
	})
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
	return nil
}

func (w *Window) cleanupFromDestroySignal() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	regID := w.regID
	ucc := w.ucc
	msgSig := w.msgSignalID
	menuIDs := w.menuActionIDs
	w.gtkWin = 0
	w.webView = 0
	w.ucc = 0
	w.msgSignalID = 0
	w.destroySigID = 0
	w.menuActionIDs = nil
	w.mu.Unlock()

	cleanupWindowRegistry(regID, menuIDs)
	remaining := w.app.removeWindow(w)
	cleanupGTKWindow(w.libs, 0, ucc, msgSig, 0, false)
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
}

func cleanupWindowRegistry(regID uintptr, menuIDs []uintptr) {
	if regID != 0 {
		windowRegistryMu.Lock()
		delete(windowByID, regID)
		windowRegistryMu.Unlock()
	}
	if len(menuIDs) > 0 {
		menuActionMu.Lock()
		for _, id := range menuIDs {
			delete(menuActions, id)
		}
		menuActionMu.Unlock()
	}
}

func cleanupGTKWindow(l *nativeLibs, gtkWin, ucc, msgSig, destroySig uintptr, closeWin bool) {
	if l == nil {
		return
	}
	if ucc != 0 {
		if msgSig != 0 {
			l.gSignalHandlerDisconnect(ucc, msgSig)
		}
		l.webkitUserContentManagerUnregisterScriptMessage(ucc, gouriMessageHandlerName)
		l.gObjectUnref(ucc)
	}
	if gtkWin != 0 {
		if destroySig != 0 {
			l.gSignalHandlerDisconnect(gtkWin, destroySig)
		}
		if closeWin {
			if gtkLoopRunning.Load() {
				l.gtkWindowClose(gtkWin)
			} else {
				l.gtkWidgetDestroy(gtkWin)
			}
		}
	}
}

func (w *Window) runOnMain(fn func()) {
	if IsMainThread() || !gtkLoopRunning.Load() {
		fn()
		return
	}
	DispatchMainAsync(fn)
}

func (w *Window) handleIPCMessage(raw []byte) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	ctx := ipc.WithWindowLabel(context.Background(), extractWindowLabelFromIPC(raw, w.id))

	if router := w.app.getRouter(); router != nil {
		evalJS, err := router(ctx, raw)
		if err != nil {
			w.app.logger.Error("ipc_router_error", "window", w.id, "error", err.Error())
			if evalJS == "" {
				var req core.InvokeRequest
				if json.Unmarshal(raw, &req) == nil && req.ID != "" {
					if js, mErr := buildResolveJS(core.NewInvokeErrorResponse(req.ID, err)); mErr == nil {
						evalJS = js
					}
				}
			}
		}
		if evalJS != "" {
			if evalErr := w.Eval(evalJS); evalErr != nil && !errors.Is(evalErr, ErrWindowClosed) {
				w.app.logger.Error("ipc_eval_error", "window", w.id, "error", evalErr.Error())
			}
		}
		return
	}

	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		w.app.logger.Error("ipc_decode_error", "window", w.id, "error", err.Error())
		return
	}

	var resp core.InvokeResponse
	handler := w.app.lookupHandler(req.Cmd)
	if handler != nil {
		data, err := invokeWithRecover(ctx, handler, req.Args)
		if err != nil {
			resp = core.NewInvokeErrorResponse(req.ID, err)
		} else {
			resp = core.NewInvokeResponse(req.ID, ipc.NormalizeNilSlices(data))
		}
	} else if handledResp, handled := w.app.handleBuiltinWindowCommand(w, req); handled {
		resp = handledResp
	} else if handledResp, handled := w.app.handleBuiltinDialogCommand(ctx, w, req); handled {
		resp = handledResp
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	w.resolveIPC(resp)
}

func (w *Window) resolveIPC(resp core.InvokeResponse) {
	if resp.ID == "" {
		return
	}
	evalJS, err := buildResolveJS(resp)
	if err != nil {
		w.app.logger.Error("ipc_encode_error", "window", w.id, "error", err.Error())
		fallback, fErr := buildResolveJS(core.NewInvokeErrorResponse(resp.ID, err))
		if fErr != nil {
			return
		}
		evalJS = fallback
	}
	if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
		w.app.logger.Error("ipc_eval_error", "window", w.id, "error", err.Error())
	}
}

func (w *Window) tryHandleMainThreadWindowIPC(raw []byte) bool {
	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return false
	}
	switch req.Cmd {
	case "plugin:window|start_dragging", "__gouri_internal_start_dragging",
		"plugin:window|toggle_maximize", "__gouri_internal_toggle_maximize":
	default:
		return false
	}
	resp, _ := w.app.handleBuiltinWindowCommand(w, req)
	w.resolveIPC(resp)
	return true
}

func (a *App) createWindowOnMain(opts core.WindowOptions) (*Window, error) {
	l := a.libs
	if err := ensureGTKInitialized(l); err != nil {
		return nil, err
	}

	a.mu.RLock()
	schemes := make(map[string]SchemeHandler, len(a.schemeHandlers))
	for k, v := range a.schemeHandlers {
		schemes[k] = v
	}
	initScripts := append([]string(nil), a.initScripts...)
	menuItems := cloneMenuItems(a.menuItems)
	smokeTest := a.smokeTest
	devMode := a.devMode
	a.mu.RUnlock()

	for scheme, handler := range schemes {
		registerSchemeOnWebContext(l, scheme, handler)
	}

	ucc := l.webkitUserContentManagerNew()
	if ucc == 0 {
		return nil, errors.New("linux: webkit_user_content_manager_new returned nil")
	}

	if l.webkitUserContentManagerRegisterScriptMessage(ucc, gouriMessageHandlerName) == 0 {
		l.gObjectUnref(ucc)
		return nil, errors.New("linux: webkit_user_content_manager_register_script_message_handler failed")
	}

	for _, src := range buildWindowInitScripts(opts.Label, initScripts) {
		script := l.webkitUserScriptNew(
			src,
			webkitUserContentInjectTopFrame,
			webkitUserScriptInjectAtDocumentStart,
			0,
			0,
		)
		if script != 0 {
			l.webkitUserContentManagerAddScript(ucc, script)
			l.webkitUserScriptUnref(script)
		}
	}

	webView := l.webkitWebViewNewWithUserContentManager(ucc)
	if webView == 0 {
		l.webkitUserContentManagerUnregisterScriptMessage(ucc, gouriMessageHandlerName)
		l.gObjectUnref(ucc)
		return nil, errors.New("linux: webkit_web_view_new_with_user_content_manager returned nil")
	}

	if l.webkitWebViewGetSettings != nil {
		if settings := l.webkitWebViewGetSettings(webView); settings != 0 {
			if l.webkitSettingsSetEnableJavaScript != nil {
				l.webkitSettingsSetEnableJavaScript(settings, 1)
			}
			if l.webkitSettingsSetMediaPlaybackRequiresUserGesture != nil {
				l.webkitSettingsSetMediaPlaybackRequiresUserGesture(settings, 0)
			}
			if devMode && l.webkitSettingsSetEnableDeveloperExtras != nil {
				l.webkitSettingsSetEnableDeveloperExtras(settings, 1)
			}
			if smokeTest && l.webkitSettingsSetHardwareAccelerationPolicy != nil {
				l.webkitSettingsSetHardwareAccelerationPolicy(settings, webkitHardwareAccelerationPolicyNever)
			}
		}
	}

	gtkWin := l.gtkWindowNew(gtkWindowToplevel)
	if gtkWin == 0 {
		l.webkitUserContentManagerUnregisterScriptMessage(ucc, gouriMessageHandlerName)
		l.gObjectUnref(ucc)
		return nil, errors.New("linux: gtk_window_new returned nil")
	}

	l.gtkWindowSetTitle(gtkWin, opts.Title)
	l.gtkWindowSetDefaultSize(gtkWin, int32(opts.Width), int32(opts.Height))
	l.gtkWindowSetResizable(gtkWin, gbool(opts.Resizable))
	l.gtkWindowSetPosition(gtkWin, gtkWinPosCenter)

	if opts.MinWidth > 0 || opts.MinHeight > 0 {
		minW := int32(opts.MinWidth)
		minH := int32(opts.MinHeight)
		if minW <= 0 {
			minW = -1
		}
		if minH <= 0 {
			minH = -1
		}
		l.gtkWidgetSetSizeRequest(gtkWin, minW, minH)
	}

	titleBarStyle := strings.ToLower(strings.TrimSpace(opts.TitleBarStyle))
	if titleBarStyle == "overlay" || titleBarStyle == "transparent" || opts.HiddenTitle {
		l.gtkWindowSetDecorated(gtkWin, 0)
	}

	if opts.Transparent {
		if l.gtkWidgetGetScreen != nil && l.gdkScreenGetRGBAVisual != nil && l.gtkWidgetSetVisual != nil {
			if screen := l.gtkWidgetGetScreen(gtkWin); screen != 0 {
				if visual := l.gdkScreenGetRGBAVisual(screen); visual != 0 {
					l.gtkWidgetSetVisual(gtkWin, visual)
				}
			}
		}
		if l.gtkWidgetSetAppPaintable != nil {
			l.gtkWidgetSetAppPaintable(gtkWin, 1)
		}
		if l.webkitWebViewSetBackgroundColor != nil {
			clear := gdkRGBA{Red: 0, Green: 0, Blue: 0, Alpha: 0}
			l.webkitWebViewSetBackgroundColor(webView, &clear)
		}
	}

	regID := windowNextID.Add(1)
	if regID == 0 {
		regID = windowNextID.Add(1)
	}

	w := &Window{
		id:      opts.Label,
		app:     a,
		libs:    l,
		regID:   regID,
		gtkWin:  gtkWin,
		webView: webView,
		ucc:     ucc,
	}

	if len(menuItems) > 0 && l.gtkMenuBarNew != nil {
		vbox := l.gtkBoxNew(gtkOrientationVertical, 0)
		if vbox != 0 {
			menuBar, actionIDs := a.buildGTKMenuBarOnMain(w, menuItems)
			w.menuActionIDs = actionIDs
			if menuBar != 0 {
				l.gtkBoxPackStart(vbox, menuBar, 0, 0, 0)
			}
			l.gtkBoxPackStart(vbox, webView, 1, 1, 0)
			l.gtkContainerAdd(gtkWin, vbox)
		} else {
			l.gtkContainerAdd(gtkWin, webView)
		}
	} else {
		l.gtkContainerAdd(gtkWin, webView)
	}

	windowRegistryMu.Lock()
	windowByID[regID] = w
	windowRegistryMu.Unlock()

	w.msgSignalID = l.gSignalConnectData(
		ucc,
		"script-message-received::"+gouriMessageHandlerName,
		ensureScriptMsgTrampoline(),
		regID,
		0,
		0,
	)
	w.destroySigID = l.gSignalConnectData(
		gtkWin,
		"destroy",
		ensureDestroyTrampoline(),
		regID,
		0,
		0,
	)

	if opts.IsVisible() {
		l.gtkWidgetShowAll(gtkWin)
	}

	return w, nil
}
