//go:build windows

package windows

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/pkg/ipc"
)

// --- WebView2 WebResourceRequested -> Custom Scheme & Range Streaming ---

type webView2SchemeTask struct {
	win         *Window
	app         *App
	env         *ICoreWebView2Environment
	args        *ICoreWebView2WebResourceRequestedEventArgs
	deferral    *ICoreWebView2Deferral
	windowLabel string

	rawURL  string
	method  string
	headers map[string]string
	body    []byte

	mu   sync.Mutex
	done bool
}

func (t *webView2SchemeTask) windowContext(ctx context.Context) context.Context {
	if t.win == nil {
		return ctx
	}
	return ipc.WithSchemeWindow(t.win.app.ipcGuard().SchemeContext(ctx), t.win.shown.Load(), t.win.disableIPC)
}

func (t *webView2SchemeTask) URL() string         { return t.rawURL }
func (t *webView2SchemeTask) Method() string      { return t.method }
func (t *webView2SchemeTask) WindowLabel() string { return t.windowLabel }

func (t *webView2SchemeTask) Headers() map[string]string {
	if len(t.headers) == 0 {
		return nil
	}
	cp := make(map[string]string, len(t.headers))
	for k, v := range t.headers {
		cp[k] = v
	}
	return cp
}

func (t *webView2SchemeTask) Body() []byte {
	if len(t.body) == 0 {
		return nil
	}
	cp := make([]byte, len(t.body))
	copy(cp, t.body)
	return cp
}

func (t *webView2SchemeTask) Respond(statusCode int, headers map[string]string, body []byte) error {
	return t.respond(statusCode, headers, body, true)
}

func (t *webView2SchemeTask) respondOwned(statusCode int, headers map[string]string, body []byte) error {
	return t.respond(statusCode, headers, body, false)
}

func (t *webView2SchemeTask) respond(statusCode int, headers map[string]string, body []byte, copyBody bool) error {
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return errors.New("scheme task already finished")
	}
	t.done = true
	t.mu.Unlock()

	payload := body
	if copyBody && len(body) > 0 {
		payload = append([]byte(nil), body...)
	}
	headerStr := FormatWebView2Headers(headers)
	reason := ReasonPhraseForStatus(statusCode)

	complete := func() {
		defer func() {
			if t.deferral != nil {
				_ = t.deferral.Complete()
				t.deferral.Release()
			}
			if t.args != nil {
				t.args.Release()
			}
		}()

		var stream *IStream
		if len(payload) > 0 {
			stream = syswin32.SHCreateMemStream(payload)
		}
		if stream != nil {
			defer stream.Release()
		}

		resp, err := t.env.CreateWebResourceResponse(stream, statusCode, reason, headerStr)
		if err != nil {
			t.app.logger.Error("webview2_create_response_failed", "url", t.rawURL, "status", statusCode, "error", err.Error())
			return
		}
		defer resp.Release()
		if err := t.args.PutResponse(resp); err != nil {
			t.app.logger.Error("webview2_put_response_failed", "url", t.rawURL, "error", err.Error())
			return
		}
		if t.app.traceLifecycle() {
			t.app.logger.Info("webview2_resource_responded", "url", t.rawURL, "status", statusCode, "bytes", len(payload))
		}
	}

	return t.app.dispatchMainAsync(complete)
}

func (t *webView2SchemeTask) Fail(err error) {
	msg := "scheme task failed"
	if err != nil {
		msg = err.Error()
	}
	_ = t.Respond(500, map[string]string{
		"Content-Type": "text/plain; charset=utf-8",
	}, []byte(msg))
}

// serveDirectIPC answers a request for /__ipc__/<cmd>. The command runs on its
// own goroutine; exactly one of respond and fail is called.
func (w *Window) serveDirectIPC(method, rawURL string, headers map[string]string, body []byte, bodyErr error, respond func(int, map[string]string, []byte), fail func(error)) {
	if strings.EqualFold(method, http.MethodOptions) {
		respond(ipc.FormatDirectIPCOptions(ipc.RequestHeader(headers, "Origin")))
		return
	}
	if bodyErr != nil {
		respond(ipc.FormatDirectIPCError(method, ipc.RequestHeader(headers, "Origin"), ipc.ErrCodeInvalidArgs+": "+bodyErr.Error()))
		return
	}
	from, refusal := ipc.CheckDirectIPCCaller(method, rawURL, headers, body)
	if refusal != nil {
		w.app.logger.Warn("ipc_request_refused", "window", w.id, "origin", ipc.RequestHeader(headers, "Origin"), "url", rawURL, "error", refusal.Error())
		respond(refusal.Response(method))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	var inflightCall *ipc.DirectInflightCall
	if w.app.directInflight != nil {
		if cmdMeta, reqIDMeta := ipc.ExtractDirectIPCMeta(rawURL, headers); cmdMeta != "" && reqIDMeta != "" {
			inflightCall = w.app.directInflight.Begin(w.id, reqIDMeta, cmdMeta, from.Origin, cancel)
		}
	}
	go func() {
		defer cancel()
		entry := w.handleDirectIPCEntry(ctx, rawURL, headers, body, from)
		if inflightCall != nil && !w.app.directInflight.Complete(inflightCall, entry) {
			fail(context.Canceled)
			return
		}
		respond(ipc.FormatDirectIPCResponse(method, from.Origin, entry))
	}()
}

func requestHeaders(req *ICoreWebView2WebResourceRequest) map[string]string {
	hdrs := req.GetHeaders()
	if hdrs == nil {
		return nil
	}
	defer hdrs.Release()
	return hdrs.ToMap()
}

func (w *Window) onWebResourceRequested(env *ICoreWebView2Environment, args *ICoreWebView2WebResourceRequestedEventArgs) {
	if env == nil || args == nil {
		return
	}
	req, err := args.GetRequest()
	if err != nil || req == nil {
		return
	}
	defer req.Release()

	rawURL := req.GetUri()
	if w.app != nil && w.app.ipcResponses != nil && ipc.IsIPCResponseURL(rawURL) {
		method := req.GetMethod()
		status, hdrs, respBody, handled := w.app.ipcResponses.ServeHTTPResponse(method, rawURL, requestHeaders(req))
		if handled {
			deferral, defErr := args.GetDeferral()
			if defErr != nil {
				w.app.logger.Error("webview2_get_deferral_failed", "url", rawURL, "error", defErr.Error())
				return
			}
			args.AddRef()
			task := &webView2SchemeTask{
				win:         w,
				app:         w.app,
				env:         env,
				args:        args,
				deferral:    deferral,
				windowLabel: w.id,
				rawURL:      rawURL,
				method:      method,
			}
			_ = task.respondOwned(status, hdrs, respBody)
			return
		}
	}
	if w.app != nil && ipc.IsDirectIPCURL(rawURL) {
		method := req.GetMethod()
		headers := requestHeaders(req)
		var body []byte
		var bodyErr error
		if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodHead) && !strings.EqualFold(method, http.MethodOptions) {
			if content := req.GetContent(); content != nil {
				body, bodyErr = content.ReadAll(DefaultMaxRequestBodyBytes)
				content.Release()
			}
		}

		deferral, defErr := args.GetDeferral()
		if defErr != nil {
			w.app.logger.Error("webview2_get_deferral_failed", "url", rawURL, "error", defErr.Error())
			return
		}
		args.AddRef()
		task := &webView2SchemeTask{
			win:         w,
			app:         w.app,
			env:         env,
			args:        args,
			deferral:    deferral,
			windowLabel: w.id,
			rawURL:      rawURL,
			method:      method,
			headers:     headers,
			body:        body,
		}
		respond := func(status int, headers map[string]string, body []byte) { _ = task.respondOwned(status, headers, body) }
		w.serveDirectIPC(method, rawURL, headers, body, bodyErr, respond, task.Fail)
		return
	}
	scheme, ok := ResolveCustomScheme(rawURL, func(s string) bool {
		return w.app.lookupSchemeHandler(s) != nil
	})
	if !ok {
		return
	}

	handler := w.app.lookupSchemeHandler(scheme)
	if handler == nil {
		return
	}

	method := req.GetMethod()
	if w.app.traceLifecycle() {
		w.app.logger.Info("webview2_resource_requested", "window", w.id, "method", method, "url", rawURL)
	}
	headers := requestHeaders(req)
	var body []byte
	var bodyErr error
	if content := req.GetContent(); content != nil {
		body, bodyErr = content.ReadAll(DefaultMaxRequestBodyBytes)
		content.Release()
	}

	deferral, defErr := args.GetDeferral()
	if defErr != nil {
		w.app.logger.Error("webview2_get_deferral_failed", "url", rawURL, "error", defErr.Error())
		return
	}
	args.AddRef()

	task := &webView2SchemeTask{
		win:         w,
		app:         w.app,
		env:         env,
		args:        args,
		deferral:    deferral,
		windowLabel: w.id,
		rawURL:      rawURL,
		method:      method,
		headers:     headers,
		body:        body,
	}
	if bodyErr != nil {
		// Never hand the handler a truncated body: answer the request ourselves.
		status := 400
		if errors.Is(bodyErr, ErrStreamTooLarge) {
			status = 413
		}
		w.app.logger.Error("webview2_request_body_failed", "window", w.id, "url", rawURL, "status", status, "error", bodyErr.Error())
		_ = task.Respond(status, map[string]string{
			"Content-Type": "text/plain; charset=utf-8",
		}, []byte(bodyErr.Error()))
		return
	}
	handler.StartURLSchemeTask(task)
}
