//go:build darwin && !ios

package darwin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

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
							origin, pageURL := extractScriptMessageCallerInfo(message)
							if req, authErr := win.authorizeNativeIPC(raw, origin, pageURL); authErr != nil {
								if win.app != nil {
									win.app.Logger().Warn("ipc_permission_denied", "window", win.id, "origin", origin, "cmd", req.Cmd, "error", authErr.Error())
								}
								if req.ID != "" {
									win.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
								}
								return
							}
							if win.tryHandleMainThreadWindowIPC(raw) {
								return
							}
							go win.handleNativeIPCMessage(raw, origin, pageURL)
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

func (w *Window) authorizeNativeIPC(raw []byte, origin, pageURL string) (core.InvokeRequest, error) {
	var req core.InvokeRequest
	_ = json.Unmarshal(raw, &req)

	if w.disableIPC {
		return req, fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	var pol *ipc.IPCPolicy
	if w.app != nil {
		pol = w.app.getIPCPolicy()
	}
	// AuthorizeNative rejects remote (non-app) origins unless a capability
	// trusts them explicitly, then applies the capability policy.
	if err := pol.AuthorizeNative(w.id, origin, pageURL, req.Cmd); err != nil {
		return req, fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return req, nil
}

func (w *Window) handleIPCMessage(raw []byte) {
	ctx := ipc.WithWindowLabel(context.Background(), w.extractIPCWindowLabel(raw))
	if w.disableIPC || (w.app != nil && w.app.getIPCPolicy().IsActive()) {
		if req, authErr := w.authorizeNativeIPC(raw, "", ""); authErr != nil {
			if req.ID != "" {
				w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
			}
			return
		}
		ctx = ipc.WithNativeWindowLabel(ctx, w.id)
	}
	w.dispatchIPCMessage(ctx, raw)
}

func (w *Window) handleNativeIPCMessage(raw []byte, origin, pageURL string) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	if req, authErr := w.authorizeNativeIPC(raw, origin, pageURL); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", req.Cmd, "error", authErr.Error())
		if req.ID != "" {
			w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		}
		return
	}

	ctx := ipc.WithNativeWindowLabel(context.Background(), w.id)
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	w.dispatchIPCMessage(ctx, raw)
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
			if inflight, claimed := w.app.directInflight.Claim(w.id, meta.ID, meta.Cmd); claimed {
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

func (w *Window) authorizeDirectIPC(cmd, origin, pageURL string) error {
	if w.disableIPC {
		return fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	var pol *ipc.IPCPolicy
	if w.app != nil {
		pol = w.app.getIPCPolicy()
	}
	if err := pol.AuthorizeNative(w.id, origin, pageURL, cmd); err != nil {
		return fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return nil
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

func (w *Window) handleDirectIPCEntry(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte, origin, pageURL string) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if w.app != nil {
				w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodPost) && !strings.EqualFold(method, http.MethodHead) {
		return directErrorEntry(fmt.Sprintf("%s: method %s not allowed", ipc.ErrCodeInvalidArgs, method))
	}

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(method, rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		return directErrorEntry(parseErr.Error())
	}

	if authErr := w.authorizeDirectIPC(parsed.Cmd, origin, pageURL); authErr != nil {
		if w.app != nil {
			w.app.Logger().Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", parsed.Cmd, "error", authErr.Error())
		}
		return directErrorEntry(authErr.Error())
	}

	if ctx == nil {
		ctx = context.Background()
	}
	ctx = ipc.WithNativeWindowLabel(ctx, w.id)
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	return w.app.dispatchDirectIPCEntry(ctx, w, parsed)
}

func (a *App) handleDirectIPCEntry(ctx context.Context, winLabel, method, rawURL string, reqHeaders map[string]string, reqBody []byte, origin, pageURL string) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if a != nil && a.logger != nil {
				a.logger.Error("ipc_panic", "window", winLabel, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodPost) && !strings.EqualFold(method, http.MethodHead) {
		return directErrorEntry(fmt.Sprintf("%s: method %s not allowed", ipc.ErrCodeInvalidArgs, method))
	}

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(method, rawURL, reqHeaders, reqBody)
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
	if pol := a.getIPCPolicy(); pol != nil {
		if err := pol.AuthorizeNative(label, origin, pageURL, parsed.Cmd); err != nil {
			return directErrorEntry(fmt.Sprintf("%s: %v", ipc.ErrCodePermissionDenied, err))
		}
	} else {
		var nilPol *ipc.IPCPolicy
		if err := nilPol.AuthorizeNative(label, origin, pageURL, parsed.Cmd); err != nil {
			return directErrorEntry(fmt.Sprintf("%s: %v", ipc.ErrCodePermissionDenied, err))
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if winLabel != "" {
		ctx = ipc.WithNativeWindowLabel(ctx, winLabel)
	} else {
		ctx = ipc.WithWindowLabel(ctx, label)
	}
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	return a.dispatchDirectIPCEntry(ctx, nil, parsed)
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
		wv.Send(objc.Sel("loadHTMLString:baseURL:"), objc.NSString(html), baseNS)
	})
}

// setWebObject stores an object of the web view side, which closeWebViewOnMain releases.
func (w *Window) setWebObject(field *pureobjc.ID, id pureobjc.ID) {
	w.mu.Lock()
	*field = id
	w.mu.Unlock()
}

// createWebViewOnMain puts a web view into the finished native window. Whatever it has made
// when it fails is released by closeWebViewOnMain. AppKit can call the application from in
// here, so the window may be closed when it returns.
func (w *Window) createWebViewOnMain(opts core.WindowOptions) error {
	a := w.app
	nsWin := pureobjc.ID(w.NSWindow())
	navDelCls, err := ensureNavDelegateClass()
	if err != nil {
		return err
	}
	uiDelCls, err := ensureUIDelegateClass()
	if err != nil {
		return err
	}
	wvCls, err := ensureDragWebViewClass()
	if err != nil {
		return err
	}

	policy := a.getIPCPolicy()
	ipcDisabled := w.disableIPC

	var mhCls pureobjc.Class
	if !ipcDisabled {
		mhCls, err = ensureMsgHandlerClass()
		if err != nil {
			return err
		}
	}

	cfg := pureobjc.ID(objc.Class("WKWebViewConfiguration")).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	if cfg == 0 {
		return errors.New("create WKWebViewConfiguration failed")
	}
	defer objc.Release(cfg)
	setMediaSel := objc.Sel("setMediaTypesRequiringUserActionForPlayback:")
	if objc.RespondsToSelector(cfg, setMediaSel) {
		// WKAudiovisualMediaTypeNone (0) allows <video>/<audio> playback without user gesture restrictions.
		cfg.Send(setMediaSel, uintptr(0))
	}

	// Attach registered WKURLSchemeHandlers BEFORE WKWebView instantiation.
	a.mu.Lock()
	goSchemes := make(map[string]SchemeHandler, len(a.schemeHandlers))
	for k, v := range a.schemeHandlers {
		goSchemes[k] = v
	}
	objcSchemes := make(map[string]pureobjc.ID, len(a.objcSchemeHandlers))
	for k, v := range a.objcSchemeHandlers {
		objcSchemes[k] = v
	}
	initScripts := ipc.PrependGlobalTauri(a.cfg.App.WithGlobalTauri, a.initScripts)
	defaultUA := a.userAgent
	macPrivateAPI := a.cfg.App.MacOSPrivateApi
	highRefreshRate := a.highRefreshRate
	devtools := a.devMode || isTruthy(os.Getenv("GOURI_DEV")) || strings.TrimSpace(os.Getenv("GOURI_DEV_URL")) != ""
	a.mu.Unlock()

	hasIPCResponseScheme := false
	if _, overridden := objcSchemes["gouri"]; !overridden && a.ipcResponses != nil {
		goSchemes["gouri"] = &ipcResponseSchemeHandler{
			app:   a,
			store: a.ipcResponses,
			next:  goSchemes["gouri"],
		}
		hasIPCResponseScheme = true
	}

	setSchemeSel := objc.Sel("setURLSchemeHandler:forURLScheme:")
	for scheme, handler := range goSchemes {
		if _, overridden := objcSchemes[scheme]; overridden {
			continue
		}
		hID, err := newObjCSchemeHandler(handler)
		if err != nil {
			return fmt.Errorf("scheme handler %q: %w", scheme, err)
		}
		a.mu.Lock()
		a.ownedSchemeIDs = append(a.ownedSchemeIDs, hID)
		a.mu.Unlock()
		cfg.Send(setSchemeSel, hID, objc.NSString(scheme))
	}
	for scheme, hID := range objcSchemes {
		cfg.Send(setSchemeSel, hID, objc.NSString(scheme))
	}

	ucc := cfg.Send(objc.Sel("userContentController"))
	if ucc == 0 {
		return errors.New("WKWebViewConfiguration userContentController is nil")
	}

	var mh pureobjc.ID
	if !ipcDisabled {
		mh = pureobjc.ID(mhCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if mh == 0 {
			return errors.New("alloc GouriScriptMessageHandler failed")
		}
		w.setWebObject(&w.msgHandler, mh)
		ucc.Send(objc.Sel("addScriptMessageHandler:name:"), mh, objc.NSString(gouriMessageHandlerName))
	}

	// User init scripts are installed even without IPC; only the bridge depends on it.
	docStart := ipc.DocumentStartScripts(policy, opts.Label, ipcDisabled, buildWindowInitScripts(opts.Label, initScripts), initScripts)
	for _, source := range docStart {
		script := pureobjc.ID(objc.Class("WKUserScript")).Send(objc.Sel("alloc")).Send(
			objc.Sel("initWithSource:injectionTime:forMainFrameOnly:"),
			objc.NSString(source),
			wkUserScriptInjectionTimeAtDocumentStart,
			true,
		)
		if script != 0 {
			ucc.Send(objc.Sel("addUserScript:"), script)
			objc.Release(script)
		}
	}

	w.hasIPCResponseScheme = hasIPCResponseScheme

	rect := objc.NSMakeRect(0, 0, float64(opts.Width), float64(opts.Height))
	containerView := pureobjc.ID(objc.Class("NSView")).Send(objc.Sel("alloc")).Send(
		objc.Sel("initWithFrame:"),
		rect,
	)
	if containerView == 0 {
		return errors.New("create container NSView failed")
	}
	w.setWebObject(&w.contentView, containerView)
	containerView.Send(objc.Sel("setAutoresizingMask:"), nsViewWidthSizable|nsViewHeightSizable)

	webView := pureobjc.ID(wvCls).Send(objc.Sel("alloc")).Send(
		objc.Sel("initWithFrame:configuration:"),
		rect,
		cfg,
	)
	if webView == 0 {
		return errors.New("create WKWebView failed")
	}
	w.setWebObject(&w.webView, webView)
	webView.Send(objc.Sel("setAutoresizingMask:"), nsViewWidthSizable|nsViewHeightSizable)

	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = strings.TrimSpace(defaultUA)
	}
	if ua != "" {
		uaSel := objc.Sel("setCustomUserAgent:")
		if objc.RespondsToSelector(webView, uaSel) {
			webView.Send(uaSel, objc.NSString(ua))
		}
	}

	if devtools {
		enableWebInspectorOnMain(webView)
	}
	bgPolicy := strings.ToLower(strings.TrimSpace(opts.BackgroundThrottling))
	if bgPolicy == "disabled" && macPrivateAPI {
		disableWebKitBackgroundThrottlingOnMain(webView)
	}
	if highRefreshRate {
		disableWebKit60FPSCapOnMain(webView)
	}
	if bgPolicy == "disabled" {
		w.setWebObject(&w.bgActivityToken, beginNonThrottledActivityOnMain("Window backgroundThrottling=disabled"))
	}

	// Retain the actual WKUserContentController owned by the instantiated WKWebView.
	w.setWebObject(&w.ucc, objc.Retain(webView.Send(objc.Sel("configuration")).Send(objc.Sel("userContentController"))))

	navDel := pureobjc.ID(navDelCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	w.setWebObject(&w.navDelegate, navDel)
	uiDel := pureobjc.ID(uiDelCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	w.setWebObject(&w.uiDelegate, uiDel)

	if mh != 0 {
		msgHandlerMu.Lock()
		msgHandlerWindows[mh] = w
		msgHandlerMu.Unlock()
	}

	registerDragView(webView, w)

	if navDel != 0 {
		navDelegateMu.Lock()
		navDelegateWindows[navDel] = w
		navDelegateMu.Unlock()
		webView.Send(objc.Sel("setNavigationDelegate:"), navDel)
	}
	if uiDel != 0 {
		uiDelegateMu.Lock()
		uiDelegateWindows[uiDel] = w
		uiDelegateMu.Unlock()
		webView.Send(objc.Sel("setUIDelegate:"), uiDel)
	}

	if opts.Transparent {
		if nsNumberCls := objc.Class("NSNumber"); nsNumberCls != 0 {
			noNum := pureobjc.ID(nsNumberCls).Send(objc.Sel("numberWithBool:"), false)
			if noNum != 0 {
				webView.Send(objc.Sel("setValue:forKey:"), noNum, objc.NSString("drawsBackground"))
			}
		}
	}

	containerView.Send(objc.Sel("addSubview:"), webView)
	nsWin.Send(objc.Sel("setContentView:"), containerView)
	if opts.IsVisible() && !w.isClosed() {
		// The page gets the keyboard without a click first (wry, tauri-apps/wry#739).
		nsWin.Send(objc.Sel("makeFirstResponder:"), webView)
	}
	return nil
}

// closeWebViewOnMain ends what createWebViewOnMain has made, also if it was not finished.
func (w *Window) closeWebViewOnMain() {
	w.mu.Lock()
	cv, wv, ucc, mh := w.contentView, w.webView, w.ucc, w.msgHandler
	navDel, uiDel, bgAct := w.navDelegate, w.uiDelegate, w.bgActivityToken
	w.contentView, w.webView, w.ucc, w.msgHandler = 0, 0, 0, 0
	w.navDelegate, w.uiDelegate, w.bgActivityToken = 0, 0, 0
	w.mu.Unlock()

	if bgAct != 0 {
		if procInfoCls := objc.Class("NSProcessInfo"); procInfoCls != 0 {
			procInfo := pureobjc.ID(procInfoCls).Send(objc.Sel("processInfo"))
			if procInfo != 0 && objc.RespondsToSelector(procInfo, objc.Sel("endActivity:")) {
				procInfo.Send(objc.Sel("endActivity:"), bgAct)
			}
		}
		objc.Release(bgAct)
	}
	if ucc != 0 {
		ucc.Send(objc.Sel("removeScriptMessageHandlerForName:"), objc.NSString(gouriMessageHandlerName))
	}
	if mh != 0 {
		msgHandlerMu.Lock()
		delete(msgHandlerWindows, mh)
		msgHandlerMu.Unlock()
	}
	if navDel != 0 {
		navDelegateMu.Lock()
		delete(navDelegateWindows, navDel)
		navDelegateMu.Unlock()
	}
	if uiDel != 0 {
		uiDelegateMu.Lock()
		delete(uiDelegateWindows, uiDel)
		uiDelegateMu.Unlock()
	}
	if wv != 0 {
		wv.Send(objc.Sel("setNavigationDelegate:"), pureobjc.ID(0))
		wv.Send(objc.Sel("setUIDelegate:"), pureobjc.ID(0))
		unregisterDragView(wv)
		wv.Send(objc.Sel("removeFromSuperview"))
	}
	// A hook can close the window from inside a native call that a caller further up
	// this stack is making with these objects, so release them when it has returned.
	objc.DispatchMainAsync(func() {
		for _, id := range []pureobjc.ID{ucc, mh, navDel, uiDel, wv, cv} {
			objc.Release(id)
		}
	})
}

const nsActivityUserInitiatedAllowingIdleSystemSleep = uintptr(0x00FFFFFF)

func beginNonThrottledActivityOnMain(reason string) pureobjc.ID {
	procInfoCls := objc.Class("NSProcessInfo")
	if procInfoCls == 0 {
		return 0
	}
	procInfo := pureobjc.ID(procInfoCls).Send(objc.Sel("processInfo"))
	sel := objc.Sel("beginActivityWithOptions:reason:")
	if procInfo == 0 || !objc.RespondsToSelector(procInfo, sel) {
		return 0
	}
	token := procInfo.Send(sel, nsActivityUserInitiatedAllowingIdleSystemSleep, objc.NSString(reason))
	if token == 0 {
		return 0
	}
	return objc.Retain(token)
}
