//go:build windows

package windows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"

	syswv2 "github.com/choism4/gouri/internal/port/sys/webview2"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// --- WebView2 WebMessageReceived -> Gouri IPC Bridge ---

func (w *Window) onWebMessageReceived(args *ICoreWebView2WebMessageReceivedEventArgs) {
	if args == nil {
		return
	}
	var raw []byte
	var ok bool
	if str, gotStr := args.TryGetWebMessageAsString(); gotStr {
		raw, ok = NormalizeWebMessagePayload(str, false)
	}
	if !ok {
		if jsonStr, gotJSON := args.GetWebMessageAsJson(); gotJSON {
			raw, ok = NormalizeWebMessagePayload(jsonStr, true)
		}
	}
	if !ok || len(raw) == 0 {
		if w.app.traceLifecycle() {
			w.app.logger.Warn("webview2_message_ignored", "window", w.id)
		}
		return
	}

	if w.app.traceLifecycle() {
		var envelope struct {
			Cmd string `json:"cmd"`
			ID  string `json:"id"`
		}
		_ = json.Unmarshal(raw, &envelope)
		w.app.logger.Info("webview2_message_received", "window", w.id, "cmd", envelope.Cmd, "id", envelope.ID, "bytes", len(raw))
	}

	pageURL := args.GetSource()
	if pageURL == "" {
		w.withWebView(func(wv *ICoreWebView2) { pageURL = wv.GetSource() })
	}
	origin := ipc.OriginFromURL(pageURL)

	if w.tryHandleMainThreadWindowIPC(raw, origin, pageURL) {
		return
	}
	go w.handleNativeIPCMessage(raw, origin, pageURL)
}

func (w *Window) onNavigationStarting(args *ICoreWebView2NavigationStartingEventArgs) {
	if args == nil || w.app == nil {
		return
	}
	navURL := args.GetUri()
	if onNav := w.app.getOnNavigation(); onNav != nil {
		req := core.NavigationRequest{
			WindowLabel:    w.id,
			URL:            navURL,
			IsMainFrame:    true,
			IsNewWindow:    false,
			NavigationType: core.NavigationOther,
		}
		allow := callBoolCallbackSafe(w.app.Logger(), "on_navigation_panic", true, func() bool {
			return onNav(req)
		})
		if !allow {
			args.PutCancel(true)
			return
		}
	}
	w.mu.Lock()
	w.lastNavURL = navURL
	w.mu.Unlock()
	if onLoad := w.app.getOnPageLoad(); onLoad != nil {
		callVoidCallbackSafe(w.app.Logger(), "on_page_load_panic", func() {
			onLoad(core.PageLoadEvent{
				WindowLabel: w.id,
				URL:         navURL,
				Event:       core.PageLoadStarted,
			})
		})
	}
}

func (w *Window) onNewWindowRequested(args *ICoreWebView2NewWindowRequestedEventArgs) {
	if args == nil || w.app == nil {
		return
	}
	targetURL := args.GetUri()
	if onNav := w.app.getOnNavigation(); onNav != nil {
		req := core.NavigationRequest{
			WindowLabel:    w.id,
			URL:            targetURL,
			IsMainFrame:    true,
			IsNewWindow:    true,
			NavigationType: core.NavigationLinkClicked,
		}
		allow := callBoolCallbackSafe(w.app.Logger(), "on_navigation_panic", true, func() bool {
			return onNav(req)
		})
		if !allow {
			args.PutHandled(true)
		}
	}
}

func (w *Window) onDownloadStarting(args *ICoreWebView2DownloadStartingEventArgs) {
	if args == nil || w.app == nil {
		return
	}
	onDL := w.app.getOnDownload()
	if onDL == nil {
		return
	}
	op, err := args.GetDownloadOperation()
	if err != nil || op == nil {
		return
	}
	defer op.Release()

	dlURL := op.GetUri()
	defaultPath := args.GetResultFilePath()
	suggested := ""
	if defaultPath != "" {
		suggested = filepath.Base(defaultPath)
	}

	decision := callDownloadCallbackSafe(w.app.Logger(), "on_download_panic", func() core.DownloadDecision {
		return onDL(core.DownloadEvent{
			Kind:              core.DownloadRequested,
			WindowLabel:       w.id,
			URL:               dlURL,
			SuggestedFilename: suggested,
			DestinationPath:   defaultPath,
		})
	})

	if decision.Cancel {
		args.PutCancel(true)
		return
	}
	finalDest := defaultPath
	if dest := strings.TrimSpace(decision.DestinationPath); dest != "" {
		if pErr := args.PutResultFilePath(dest); pErr == nil {
			finalDest = dest
			args.PutHandled(true)
		} else {
			w.app.logger.Error("webview2_put_download_path_failed", "window", w.id, "path", dest, "error", pErr.Error())
		}
	}

	// Keep op alive until download reaches a terminal state (COMPLETED or INTERRUPTED).
	op.AddRef()
	var (
		tok      EventRegistrationToken
		stateH   uintptr
		doneOnce atomic.Bool
	)
	stateH = syswv2.NewCOMHandler(IIDCoreWebView2StateChangedEventHandler, func(_, _ uintptr) uintptr {
		state := op.GetState()
		if state == COREWEBVIEW2_DOWNLOAD_STATE_IN_PROGRESS {
			return HRESULT_S_OK
		}
		if !doneOnce.CompareAndSwap(false, true) {
			return HRESULT_S_OK
		}
		if tok.Value != 0 {
			op.RemoveStateChanged(tok)
		}
		destPath := op.GetResultFilePath()
		if destPath == "" {
			destPath = finalDest
		}
		reason := op.GetInterruptReason()
		op.Release()
		if stateH != 0 {
			syswin32.ComRelease(syswin32.PtrFromUintptr(stateH))
		}
		ev := core.DownloadEvent{
			Kind:              core.DownloadFinished,
			WindowLabel:       w.id,
			URL:               dlURL,
			SuggestedFilename: suggested,
			DestinationPath:   destPath,
			Success:           state == COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED,
		}
		if !ev.Success {
			ev.Error = fmt.Sprintf("download interrupted (reason=%d)", reason)
		}
		if cb := w.app.getOnDownload(); cb != nil {
			callVoidCallbackSafe(w.app.Logger(), "on_download_panic", func() {
				cb(ev)
			})
		}
		return HRESULT_S_OK
	})
	var sErr error
	tok, sErr = op.AddStateChanged(stateH)
	if sErr != nil {
		op.Release()
		if stateH != 0 {
			syswin32.ComRelease(syswin32.PtrFromUintptr(stateH))
		}
	}
}

func callVoidCallbackSafe(logger interface{ Error(string, ...any) }, event string, fn func()) {
	if fn == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil && logger != nil {
			logger.Error(event, "panic", fmt.Sprintf("%v", r))
		}
	}()
	fn()
}

func callDownloadCallbackSafe(logger interface{ Error(string, ...any) }, event string, fn func() core.DownloadDecision) (res core.DownloadDecision) {
	res = core.DownloadDecision{}
	if fn == nil {
		return res
	}
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Error(event, "panic", fmt.Sprintf("%v", r))
			}
			res = core.DownloadDecision{Cancel: true}
		}
	}()
	return fn()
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

func (w *Window) tryHandleMainThreadWindowIPC(raw []byte, origin, pageURL string) bool {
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
	if _, authErr := w.authorizeNativeIPC(raw, origin, pageURL); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", req.Cmd, "error", authErr.Error())
		w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		return true
	}
	resp, _ := w.app.handleBuiltinWindowCommand(w, req)
	w.resolveIPC(resp)
	return true
}

func (w *Window) handleIPCMessage(raw []byte) {
	ctx := ipc.WithWindowLabel(context.Background(), ExtractIPCWindowLabel(raw, w.id))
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
	ctx = ipc.WithCallerWebview(ctx, w.callerWebview())
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	var respStore *ipc.ResponseStore
	if w.app != nil && w.app.ipcResponses != nil &&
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
		w.resolveIPCWithStore(resp, respStore)
		return
	}

	if router := w.app.getRouter(); router != nil {
		evalJS, err := router(ctx, raw)
		if err != nil {
			w.app.logger.Error("ipc_router_error", "window", w.id, "error", err.Error())
			if evalJS == "" {
				var req core.InvokeRequest
				if json.Unmarshal(raw, &req) == nil && req.ID != "" {
					if js, fErr := BuildResolveJS(core.NewInvokeErrorResponse(req.ID, err)); fErr == nil {
						evalJS = js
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
			resp = core.NewInvokeResponse(req.ID, SanitizeJSONValue(data))
		}
	} else if handledResp, handled := w.app.handleBuiltinWindowCommand(w, req); handled {
		resp = handledResp
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	w.resolveIPCWithStore(resp, respStore)
}

func encodeWindowsDirectEntry(resp core.InvokeResponse) (ipc.ResponseEntry, error) {
	entry, err := ipc.EncodeDirectResponseEntry(resp)
	if err == nil {
		return entry, nil
	}
	var unsupported *json.UnsupportedValueError
	if resp.OK && resp.Data != nil && errors.As(err, &unsupported) {
		norm := SanitizeJSONValue(resp.Data)
		resp.Data = replaceNonFiniteToJSONTree(reflect.ValueOf(norm), make(map[uintptr]bool))
		return ipc.EncodeDirectResponseEntry(resp)
	}
	return ipc.ResponseEntry{}, err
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

func (a *App) dispatchDirectIPCEntry(ctx context.Context, w *Window, parsed ipc.DirectIPCRequest) ipc.ResponseEntry {
	caller := w
	if caller == nil {
		caller, _ = a.WindowByLabel(ipc.NativeWindowLabelFromContext(ctx))
	}
	if caller != nil {
		ctx = ipc.WithCallerWebview(ctx, caller.callerWebview())
	}
	req := core.InvokeRequest{
		ID:   parsed.ID,
		Cmd:  parsed.Cmd,
		Args: parsed.Args,
	}

	if directIPC := a.getDirectIPC(); directIPC != nil {
		resp := directIPC(ctx, req)
		entry, encErr := encodeWindowsDirectEntry(resp)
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
			resp = core.NewInvokeResponse(req.ID, SanitizeJSONValue(data))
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

	entry, encErr := encodeWindowsDirectEntry(resp)
	if encErr != nil {
		return directErrorEntry(encErr.Error())
	}
	return entry
}

func (w *Window) resolveIPC(resp core.InvokeResponse) {
	w.resolveIPCWithStore(resp, nil)
}

func (w *Window) resolveIPCWithStore(resp core.InvokeResponse, store *ipc.ResponseStore) {
	if resp.ID == "" {
		return
	}
	evalJS, err := BuildResolveJSWithStore(resp, store)
	if err != nil {
		w.app.logger.Error("ipc_encode_error", "window", w.id, "error", err.Error())
		if fallbackJS, fErr := BuildResolveJS(core.NewInvokeErrorResponse(resp.ID, err)); fErr == nil {
			evalJS = fallbackJS
		} else {
			return
		}
	}
	if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
		w.app.logger.Error("ipc_eval_error", "window", w.id, "error", err.Error())
	}
}

func invokeWithRecover(ctx context.Context, handler core.InvokeHandler, args json.RawMessage) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("handler panic: %v", r)
		}
	}()
	return handler(ctx, args)
}

