//go:build darwin && !ios

package darwin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	wkUserScriptInjectionTimeAtDocumentStart = int(0)
	gouriMessageHandlerName                  = "gouri"
)

var (
	msgHandlerOnce sync.Once
	msgHandlerCls  pureobjc.Class
	msgHandlerErr  error

	msgHandlerMu      sync.RWMutex
	msgHandlerWindows = make(map[pureobjc.ID]*Window)
)


func disableWebKitBackgroundThrottlingOnMain(webView pureobjc.ID) {
	prefs := webView.Send(objc.Sel("configuration")).Send(objc.Sel("preferences"))
	if prefs == 0 {
		return
	}
	for _, selName := range []string{
		"_setPageVisibilityBasedProcessSuppressionEnabled:",
		"_setHiddenPageDOMTimerThrottlingEnabled:",
		"_setHiddenPageDOMTimerThrottlingAutoIncreases:",
	} {
		sel := objc.Sel(selName)
		if objc.RespondsToSelector(prefs, sel) {
			prefs.Send(sel, false)
		}
	}
}

func disableWebKit60FPSCapOnMain(webView pureobjc.ID) {
	prefs := webView.Send(objc.Sel("configuration")).Send(objc.Sel("preferences"))
	prefsCls := objc.Class("WKPreferences")
	if prefs == 0 || prefsCls == 0 {
		return
	}
	featuresSel := objc.Sel("_features")
	setEnabledSel := objc.Sel("_setEnabled:forFeature:")
	if !objc.RespondsToSelector(pureobjc.ID(prefsCls), featuresSel) || !objc.RespondsToSelector(prefs, setEnabledSel) {
		return
	}
	features := pureobjc.ID(prefsCls).Send(featuresSel)
	if features == 0 {
		return
	}
	count := objc.SendUintptr(features, objc.Sel("count"))
	objAtSel := objc.Sel("objectAtIndex:")
	keySel := objc.Sel("key")
	for i := uintptr(0); i < count; i++ {
		feat := features.Send(objAtSel, i)
		if feat == 0 || !objc.RespondsToSelector(feat, keySel) {
			continue
		}
		if objc.GoString(feat.Send(keySel)) == "PreferPageRenderingUpdatesNear60FPSEnabled" {
			prefs.Send(setEnabledSel, false, feat)
			return
		}
	}
}

// enableWebInspectorOnMain turns on the Web Inspector in development, as Tauri
// does for debug builds (wry: setInspectable: on macOS 13.3+ for Safari's remote
// inspector, plus the developerExtrasEnabled preference for "Inspect Element").
func enableWebInspectorOnMain(webView pureobjc.ID) {
	if sel := objc.Sel("setInspectable:"); objc.RespondsToSelector(webView, sel) {
		webView.Send(sel, true)
	}
	prefs := webView.Send(objc.Sel("configuration")).Send(objc.Sel("preferences"))
	if prefs != 0 {
		yes := pureobjc.ID(objc.Class("NSNumber")).Send(objc.Sel("numberWithBool:"), true)
		prefs.Send(objc.Sel("setValue:forKey:"), yes, objc.NSString("developerExtrasEnabled"))
	}
}


func ensureMsgHandlerClass() (pureobjc.Class, error) {
	msgHandlerOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			msgHandlerErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("WKScriptMessageHandler"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriScriptMessageHandler",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("userContentController:didReceiveScriptMessage:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _ucc pureobjc.ID, message pureobjc.ID) {
						objc.AutoreleasePool(func() {
							msgHandlerMu.RLock()
							win := msgHandlerWindows[self]
							msgHandlerMu.RUnlock()
							if win == nil || message == 0 || win.disableIPC {
								return
							}

							raw := extractScriptMessageBody(message)
							if len(raw) == 0 {
								return
							}
							call := win.scriptMessageCall(message)
							if req, authErr := win.authorizeNativeIPC(raw, call); authErr != nil {
								if win.app != nil {
									win.app.Logger().Warn("ipc_permission_denied", "window", win.id, "origin", call.Origin, "cmd", req.Cmd, "error", authErr.Error())
								}
								if req.ID != "" {
									win.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
								}
								return
							}
							if win.tryHandleMainThreadWindowIPC(raw) {
								return
							}
							go win.handleNativeIPCMessage(raw, call)
						})
					},
				},
			},
		)
		if err != nil {
			msgHandlerErr = fmt.Errorf("register GouriScriptMessageHandler: %w", err)
			return
		}
		msgHandlerCls = cls
	})
	return msgHandlerCls, msgHandlerErr
}

func extractScriptMessageBody(message pureobjc.ID) []byte {
	body := message.Send(objc.Sel("body"))
	return extractScriptMessageBodyValue(body)
}

func extractScriptMessageBodyValue(body pureobjc.ID) []byte {
	if body == 0 {
		return nil
	}
	if objc.IsKindOfClass(body, objc.Class("NSString")) {
		return []byte(objc.GoString(body))
	}
	jsonCls := pureobjc.ID(objc.Class("NSJSONSerialization"))
	isValidSel := objc.Sel("isValidJSONObject:")
	if objc.RespondsToSelector(jsonCls, isValidSel) && objc.SendBoolWithID(jsonCls, isValidSel, body) {
		data := jsonCls.Send(objc.Sel("dataWithJSONObject:options:error:"), body, uintptr(0), pureobjc.ID(0))
		if data != 0 {
			return objc.GoBytes(data)
		}
	}
	return nil
}

func (w *Window) extractIPCWindowLabel(raw []byte) string {
	var envelope struct {
		WindowLabel string `json:"windowLabel"`
	}
	if json.Unmarshal(raw, &envelope) == nil {
		if trimmed := strings.TrimSpace(envelope.WindowLabel); trimmed != "" {
			return trimmed
		}
	}
	if trimmed := strings.TrimSpace(w.id); trimmed != "" {
		return trimmed
	}
	return core.DefaultWindowLabel
}

// authorizeNativeIPC decides whether a message is a call the page may make.
func (w *Window) authorizeNativeIPC(raw []byte, call ipc.PageCall) (core.InvokeRequest, error) {
	var req core.InvokeRequest
	_ = json.Unmarshal(raw, &req)
	if err := invokekey.CheckMessage(raw); err != nil {
		return req, fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return req, w.authorizeIPC(call, req.Cmd)
}

// authorizeIPC decides whether the page may call cmd in this window.
func (w *Window) authorizeIPC(call ipc.PageCall, cmd string) error {
	if w.disableIPC {
		return fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	if err := w.app.ipcGuard().Authorize(call, cmd); err != nil {
		return fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return nil
}

func (w *Window) handleNativeIPCMessage(raw []byte, call ipc.PageCall) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	if evalJS, handled := w.app.ipcResponses.ServeMessage(raw); handled {
		if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
			w.app.logger.Error("ipc_eval_error", "window", w.id, "error", err.Error())
		}
		return
	}
	if req, authErr := w.authorizeNativeIPC(raw, call); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", call.Origin, "cmd", req.Cmd, "error", authErr.Error())
		if req.ID != "" {
			w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		}
		return
	}

	w.dispatchIPCMessage(w.app.ipcGuard().Context(context.Background(), call), raw)
}

func (w *Window) dispatchIPCMessage(ctx context.Context, raw []byte) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	var respStore *ipc.ResponseStore
	if w.hasIPCResponseScheme && w.app != nil && w.app.ipcResponses != nil &&
		ipc.CanUseIPCResponseScheme(ipc.OriginFromContext(ctx), ipc.PageURLFromContext(ctx)) {
		respStore = w.app.ipcResponses
		ctx = ipc.WithResponseStore(ctx, respStore)
	}

	if w.app != nil && w.app.directInflight != nil && w.app.directInflight.HasActive() {
		var meta struct {
			ID  string `json:"id"`
			Cmd string `json:"cmd"`
		}
		if json.Unmarshal(raw, &meta) == nil && meta.ID != "" && meta.Cmd != "" {
			if inflight, claimed := w.app.directInflight.Claim(w.id, meta.ID, meta.Cmd, ipc.OriginFromContext(ctx)); claimed {
				if entry, ok := inflight.Wait(ctx); ok {
					evalJS := ipc.FormatResolveEntryJSWithStore(meta.ID, entry, respStore)
					if evalErr := w.Eval(evalJS); evalErr != nil && !errors.Is(evalErr, ErrWindowClosed) {
						w.app.logger.Error("ipc_eval_error", "window", w.id, "cmd", meta.Cmd, "error", evalErr.Error())
					}
				}
				return
			}
		}
	}

	if directIPC := w.app.getDirectIPC(); directIPC != nil {
		var envelope struct {
			ID      string            `json:"id"`
			Cmd     string            `json:"cmd"`
			Args    json.RawMessage   `json:"args,omitempty"`
			Headers map[string]string `json:"headers"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			w.app.logger.Error("ipc_decode_error", "window", w.id, "error", err.Error())
			return
		}
		if len(envelope.Headers) > 0 {
			ctx = ipc.WithHeaders(ctx, envelope.Headers)
		}
		resp := directIPC(ctx, core.InvokeRequest{
			ID:   envelope.ID,
			Cmd:  envelope.Cmd,
			Args: envelope.Args,
		})
		evalJS, err := ipc.FormatResolveJSWithStore(resp, respStore)
		if err != nil {
			w.app.logger.Error("ipc_encode_error", "window", w.id, "cmd", envelope.Cmd, "error", err.Error())
			fallback, _ := json.Marshal(core.NewInvokeErrorResponse(envelope.ID, err))
			evalJS = resolveEvalJS(fallback)
		}
		if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
			w.app.logger.Error("ipc_eval_error", "window", w.id, "cmd", envelope.Cmd, "error", err.Error())
		}
		return
	}

	if router := w.app.getRouter(); router != nil {
		evalJS, err := router(ctx, raw)
		if err != nil {
			w.app.logger.Error("ipc_router_error", "window", w.id, "error", err.Error())
			if evalJS == "" {
				var req core.InvokeRequest
				if json.Unmarshal(raw, &req) == nil && req.ID != "" {
					if respBytes, mErr := json.Marshal(core.NewInvokeErrorResponse(req.ID, err)); mErr == nil {
						evalJS = resolveEvalJS(respBytes)
					}
				}
			}
		}
		if evalJS != "" {
			evalJS = ipc.MaybeOffloadResolveJS(evalJS, respStore)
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
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	evalJS, err := ipc.FormatResolveJSWithStore(resp, respStore)
	if err != nil {
		w.app.logger.Error("ipc_encode_error", "window", w.id, "cmd", req.Cmd, "error", err.Error())
		fallback, _ := json.Marshal(core.NewInvokeErrorResponse(req.ID, err))
		evalJS = resolveEvalJS(fallback)
	}

	if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
		w.app.logger.Error("ipc_eval_error", "window", w.id, "cmd", req.Cmd, "error", err.Error())
	}
}

func directErrorEntry(errMsg string) ipc.ResponseEntry {
	if errMsg == "" {
		errMsg = "ERR_UNKNOWN: IPC call failed"
	}
	return ipc.ResponseEntry{
		Data:        []byte(errMsg),
		ContentType: "text/plain; charset=utf-8",
		OK:          false,
	}
}

func (w *Window) handleDirectIPCEntry(ctx context.Context, rawURL string, reqHeaders map[string]string, reqBody []byte, from ipc.DirectIPCCaller) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if w.app != nil {
				w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		return directErrorEntry(parseErr.Error())
	}

	call := ipc.PageCall{Window: w.id, Origin: from.Origin, PageURL: from.PageURL}
	if authErr := w.authorizeIPC(call, parsed.Cmd); authErr != nil {
		if w.app != nil {
			w.app.Logger().Warn("ipc_permission_denied", "window", w.id, "origin", from.Origin, "cmd", parsed.Cmd, "error", authErr.Error())
		}
		return directErrorEntry(authErr.Error())
	}

	if ctx == nil {
		ctx = context.Background()
	}
	return w.app.dispatchDirectIPCEntry(w.app.ipcGuard().Context(ctx, call), w, parsed)
}

func (a *App) handleDirectIPCEntry(ctx context.Context, winLabel, rawURL string, reqHeaders map[string]string, reqBody []byte, from ipc.DirectIPCCaller) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if a != nil && a.logger != nil {
				a.logger.Error("ipc_panic", "window", winLabel, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		return directErrorEntry(parseErr.Error())
	}

	label := strings.TrimSpace(winLabel)
	if label == "" {
		label = parsed.WindowLabel
	}
	if label == "" {
		label = core.DefaultWindowLabel
	}
	call := ipc.PageCall{Window: label, Origin: from.Origin, PageURL: from.PageURL}
	guard := a.ipcGuard()
	if err := guard.Authorize(call, parsed.Cmd); err != nil {
		a.logger.Warn("ipc_permission_denied", "window", label, "origin", from.Origin, "cmd", parsed.Cmd, "error", err.Error())
		return directErrorEntry(fmt.Sprintf("%s: %v", ipc.ErrCodePermissionDenied, err))
	}

	if ctx == nil {
		ctx = context.Background()
	}
	return a.dispatchDirectIPCEntry(guard.Context(ctx, call), nil, parsed)
}

func (a *App) dispatchDirectIPCEntry(ctx context.Context, w *Window, parsed ipc.DirectIPCRequest) ipc.ResponseEntry {
	req := core.InvokeRequest{
		ID:   parsed.ID,
		Cmd:  parsed.Cmd,
		Args: parsed.Args,
	}

	if directIPC := a.getDirectIPC(); directIPC != nil {
		resp := directIPC(ctx, req)
		entry, encErr := ipc.EncodeDirectResponseEntry(resp)
		if encErr != nil {
			return directErrorEntry(encErr.Error())
		}
		return entry
	}

	if router := a.getRouter(); router != nil {
		var capture func() (ipc.ResponseEntry, bool)
		ctx, capture = ipc.WithDirectResponseCapture(ctx)
		if a.ipcResponses != nil {
			ctx = ipc.WithResponseStore(ctx, a.ipcResponses)
		}
		winLabel := ipc.WindowLabelFromContext(ctx)
		raw := ipc.BuildRawRequestEnvelope(req.ID, req.Cmd, req.Args, winLabel)
		evalJS, err := router(ctx, raw)
		if entry, captured := capture(); captured {
			return entry
		}
		if err != nil {
			a.logger.Error("ipc_router_error", "window", winLabel, "error", err.Error())
			return directErrorEntry(err.Error())
		}
		if evalJS != "" {
			if entry, ok := ipc.DecodeEvalJSResponse(evalJS, a.ipcResponses); ok {
				return entry
			}
			return directErrorEntry(ipc.ErrCodeInternal + ": unsupported router response on direct IPC")
		}
		return ipc.ResponseEntry{
			Data:        []byte("null"),
			ContentType: "application/json; charset=utf-8",
			OK:          true,
		}
	}

	var resp core.InvokeResponse
	if handler := a.lookupHandler(req.Cmd); handler != nil {
		data, err := invokeWithRecover(ctx, handler, req.Args)
		if err != nil {
			resp = core.NewInvokeErrorResponse(req.ID, err)
		} else {
			resp = core.NewInvokeResponse(req.ID, ipc.NormalizeNilSlices(data))
		}
	} else if w != nil {
		if handledResp, handled := a.handleBuiltinWindowCommand(w, req); handled {
			resp = handledResp
		} else {
			resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
		}
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	entry, encErr := ipc.EncodeDirectResponseEntry(resp)
	if encErr != nil {
		return directErrorEntry(encErr.Error())
	}
	return entry
}

func (w *Window) resolveIPC(resp core.InvokeResponse) {
	if resp.ID == "" {
		return
	}
	if resp.OK && resp.Data != nil {
		resp.Data = ipc.NormalizeNilSlices(resp.Data)
	}
	respBytes, err := json.Marshal(resp)
	if err != nil {
		w.app.logger.Error("ipc_encode_error", "window", w.id, "error", err.Error())
		return
	}
	evalJS := resolveEvalJS(respBytes)
	if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
		w.app.logger.Error("ipc_eval_error", "window", w.id, "error", err.Error())
	}
}

// tryHandleMainThreadWindowIPC fast-paths window drag/zoom commands synchronously
// on the main thread inside WKScriptMessageHandler while [NSApp currentEvent]
// is still the live mouse-down NSEvent.
func (w *Window) tryHandleMainThreadWindowIPC(raw []byte) bool {
	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return false
	}
	switch req.Cmd {
	case "plugin:window|start_dragging", "__gouri_internal_start_dragging",
		"plugin:window|toggle_maximize", "plugin:window|internal_toggle_maximize", "__gouri_internal_toggle_maximize":
	default:
		return false
	}
	resp, _ := w.app.handleBuiltinWindowCommand(w, req)
	w.resolveIPC(resp)
	return true
}

func invokeWithRecover(ctx context.Context, handler core.InvokeHandler, args json.RawMessage) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("handler panic: %v", r)
		}
	}()
	return handler(ctx, args)
}

func (w *Window) hasUIDelegate() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	has := w.uiDelegate != 0
	w.mu.Unlock()
	return has
}

func (w *Window) setLastNavURL(rawURL string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.lastNavURL = rawURL
	w.mu.Unlock()
}

func (w *Window) getLastNavURL() string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	u := w.lastNavURL
	w.mu.Unlock()
	return u
}

// WKWebView returns the native WKWebView* pointer as uintptr (0 if closed).
func (w *Window) WKWebView() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return uintptr(w.webView)
}

// AttachChildView attaches childNSView to the window's container NSView positioned
// below (core.NativeZOrderBelow) or above (core.NativeZOrderAbove) the WKWebView.
func (w *Window) AttachChildView(childNSView uintptr, zOrder core.NativeZOrder) error {
	if childNSView == 0 {
		return errors.New("darwin: child NSView handle must not be zero")
	}
	return w.onMainSync(func(_, wv pureobjc.ID) {
		w.mu.Lock()
		cv := w.contentView
		w.mu.Unlock()
		if cv == 0 || wv == 0 {
			return
		}
		// Ensure layer-backed compositing so CALayer sublayer order mirrors NSView
		// subview order when hosting native child surfaces below or above WKWebView.
		cv.Send(objc.Sel("setWantsLayer:"), true)
		child := pureobjc.ID(childNSView)
		pos := uintptr(1) // NSWindowAbove
		if zOrder == core.NativeZOrderBelow {
			pos = ^uintptr(0) // NSWindowBelow (-1)
		}
		cv.Send(objc.Sel("addSubview:positioned:relativeTo:"), child, pos, wv)
	})
}

// DetachChildView removes childNSView from its superview on the main thread.
func (w *Window) DetachChildView(childNSView uintptr) error {
	if childNSView == 0 {
		return errors.New("darwin: child NSView handle must not be zero")
	}
	return w.onMainSync(func(_, _ pureobjc.ID) {
		pureobjc.ID(childNSView).Send(objc.Sel("removeFromSuperview"))
	})
}

// Reload reloads the active document in the WKWebView.
func (w *Window) Reload() error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		wv.Send(objc.Sel("reload"))
	})
}

// SetZoom sets the WKWebView page zoom scale factor (macOS 11+ setPageZoom:).
func (w *Window) SetZoom(factor float64) error {
	if factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return fmt.Errorf("darwin: zoom factor must be positive and finite (got %v)", factor)
	}
	return w.onMainSync(func(_, wv pureobjc.ID) {
		sel := objc.Sel("setPageZoom:")
		if wv != 0 && objc.RespondsToSelector(wv, sel) {
			objc.SendVoidWithFloat64(wv, sel, factor)
		}
	})
}

// Eval evaluates JavaScript inside the window's WKWebView on the main thread.
func (w *Window) Eval(js string) error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		wv.Send(objc.Sel("evaluateJavaScript:completionHandler:"), objc.NSString(js), pureobjc.ID(0))
	})
}

// evalEvent sends an event to the page. A page of another site gets it only if
// a capability allows it to listen. The page is looked at when the script is
// passed on, on the main thread, because the window can have gone elsewhere since.
func (w *Window) evalEvent(js string) error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv != 0 && w.mayReceiveEvents() {
			wv.Send(objc.Sel("evaluateJavaScript:completionHandler:"), objc.NSString(js), pureobjc.ID(0))
		}
	})
}

// mayReceiveEvents says in the log once per page that it gets no events.
func (w *Window) mayReceiveEvents() bool {
	page := w.shown.Load()
	if w.app.ipcGuard().MayReceiveEvents(page) {
		return true
	}
	if page != nil && w.warnedPage.Swap(page) != page {
		w.app.Logger().Warn("events_not_sent", "window", w.id, "origin", page.Origin,
			"error", "the page is not the application's own; a capability with \"remote\" and core:event:allow-listen lets it receive events")
	}
	return false
}

// pageCommitted records the page a navigation has just put into the window. url
// is the address WKWebView reports. If the application asked for another page
// in the meantime, that is the address of the other page, and the committed one
// is unknown.
func (w *Window) pageCommitted(url string) {
	if w.loadRequested {
		url = ""
	}
	w.shown.Store(&ipc.PageCall{Window: w.id, Origin: ipc.OriginFromURL(url), PageURL: url, AppDocument: w.htmlDoc.Current()})
}

// LoadURL navigates the WKWebView to rawURL (supports http://, https://, gouri://, about:, file://).
func (w *Window) LoadURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("loadURL: empty URL")
	}
	if _, err := url.Parse(rawURL); err != nil {
		return fmt.Errorf("loadURL: parse %q: %w", rawURL, err)
	}
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		nsURL := objc.NSURL(rawURL)
		if nsURL == 0 {
			w.app.logger.Error("load_url_invalid", "window", w.id, "url", rawURL)
			return
		}
		req := pureobjc.ID(objc.Class("NSURLRequest")).Send(objc.Sel("requestWithURL:"), nsURL)
		w.loadRequested = true
		wv.Send(objc.Sel("loadRequest:"), req)
	})
}

// LoadHTML loads an inline HTML string into the WKWebView with an optional baseURL.
func (w *Window) LoadHTML(html, baseURL string) error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		var baseNS pureobjc.ID
		if baseURL != "" {
			baseNS = objc.NSURL(baseURL)
		}
		w.loadRequested = true
		nav := wv.Send(objc.Sel("loadHTMLString:baseURL:"), objc.NSString(html), baseNS)
		if baseURL == "" {
			w.trackHTMLNavigation(nav)
		}
	})
}

// trackHTMLNavigation remembers the navigation of an HTML string the
// application loads, until didCommitNavigation: reports it.
func (w *Window) trackHTMLNavigation(nav pureobjc.ID) {
	old := w.htmlNav
	w.htmlNav = nav
	if nav != 0 {
		nav.Send(objc.Sel("retain"))
		w.htmlDoc.Expect()
		w.htmlDoc.Started(uint64(nav), true)
	}
	if old != 0 {
		objc.Release(old)
	}
}

// scriptMessageCall describes the page that sent message. A blank document is
// the application's own only in the main frame and only if the application
// loaded it.
func (w *Window) scriptMessageCall(message pureobjc.ID) ipc.PageCall {
	origin, pageURL := extractScriptMessageCallerInfo(message)
	return ipc.PageCall{
		Window:      w.id,
		Origin:      origin,
		PageURL:     pageURL,
		AppDocument: w.htmlDoc.Current() && isMainFrameMessage(message),
	}
}
