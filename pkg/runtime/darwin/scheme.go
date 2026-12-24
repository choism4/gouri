//go:build darwin

package darwin

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

var (
	schemeClassOnce sync.Once
	schemeClass     pureobjc.Class
	schemeClassErr  error

	schemeHandlerMu       sync.RWMutex
	schemeHandlerRegistry = make(map[pureobjc.ID]SchemeHandler)

	schemeTaskMu     sync.Mutex
	schemeActiveTask = make(map[pureobjc.ID]*darwinSchemeTask)
)

type darwinSchemeTask struct {
	rawTask     pureobjc.ID
	rawURL      string
	method      string
	headers     map[string]string
	body        []byte
	windowLabel string
	win         *Window

	mu      sync.Mutex
	stopped bool
	done    bool
}

func (t *darwinSchemeTask) windowContext(ctx context.Context) context.Context {
	if t.win == nil {
		return ctx
	}
	return ipc.WithSchemeWindow(t.win.app.ipcGuard().SchemeContext(ctx), t.win.shown.Load(), t.win.disableIPC)
}

func (t *darwinSchemeTask) URL() string         { return t.rawURL }
func (t *darwinSchemeTask) Method() string      { return t.method }
func (t *darwinSchemeTask) WindowLabel() string { return t.windowLabel }

func (t *darwinSchemeTask) Headers() map[string]string {
	if len(t.headers) == 0 {
		return nil
	}
	cp := make(map[string]string, len(t.headers))
	for k, v := range t.headers {
		cp[k] = v
	}
	return cp
}

func (t *darwinSchemeTask) Body() []byte {
	if len(t.body) == 0 {
		return nil
	}
	cp := make([]byte, len(t.body))
	copy(cp, t.body)
	return cp
}

func (t *darwinSchemeTask) Raw() pureobjc.ID { return t.rawTask }

func (t *darwinSchemeTask) Respond(statusCode int, headers map[string]string, body []byte) error {
	return t.respond(statusCode, headers, body, !objc.IsMainThread())
}

func (t *darwinSchemeTask) respondOwned(statusCode int, headers map[string]string, body []byte) error {
	return t.respond(statusCode, headers, body, false)
}

func (t *darwinSchemeTask) respond(statusCode int, headers map[string]string, body []byte, copyBody bool) error {
	t.mu.Lock()
	if t.stopped || t.done {
		t.mu.Unlock()
		return errors.New("scheme task already stopped or finished")
	}
	t.done = true
	t.mu.Unlock()

	payload := body
	if copyBody && len(body) > 0 {
		payload = append([]byte(nil), body...)
	}
	headersCopy := make(map[string]string, len(headers))
	for k, v := range headers {
		headersCopy[k] = v
	}

	run := func() {
		defer t.releaseFromRegistry()

		t.mu.Lock()
		stopped := t.stopped
		t.mu.Unlock()
		if stopped {
			return
		}

		nsURL := objc.NSURL(t.rawURL)
		resp := objc.NSHTTPURLResponse(nsURL, statusCode, headersCopy)
		t.rawTask.Send(objc.Sel("didReceiveResponse:"), resp)
		if len(payload) > 0 {
			t.rawTask.Send(objc.Sel("didReceiveData:"), objc.NSData(payload))
		}
		t.rawTask.Send(objc.Sel("didFinish"))
	}

	if objc.IsMainThread() {
		objc.AutoreleasePool(run)
	} else {
		objc.DispatchMainAsync(run)
	}
	return nil
}

func (t *darwinSchemeTask) Fail(err error) {
	t.mu.Lock()
	if t.stopped || t.done {
		t.mu.Unlock()
		return
	}
	t.done = true
	t.mu.Unlock()

	msg := "scheme task failed"
	if err != nil {
		msg = err.Error()
	}

	run := func() {
		defer t.releaseFromRegistry()

		t.mu.Lock()
		stopped := t.stopped
		t.mu.Unlock()
		if stopped {
			return
		}

		nsErr := objc.NSError("io.github.choism4.gouri.scheme", -1, msg)
		t.rawTask.Send(objc.Sel("didFailWithError:"), nsErr)
	}

	if objc.IsMainThread() {
		objc.AutoreleasePool(run)
	} else {
		objc.DispatchMainAsync(run)
	}
}

func (t *darwinSchemeTask) markStopped() {
	t.mu.Lock()
	alreadyStopped := t.stopped
	t.stopped = true
	t.mu.Unlock()

	if !alreadyStopped {
		t.releaseFromRegistry()
	}
}

// releaseFromRegistry unregisters t and drops the retain taken in newDarwinSchemeTask.
// It only removes the entry if it still belongs to t: once a task is stopped and
// released, WebKit may allocate a new task at the same address, and a late
// response for the stale task must not unregister or over-release the new one
// (the same hazard wry guards with per-task UUIDs).
func (t *darwinSchemeTask) releaseFromRegistry() {
	schemeTaskMu.Lock()
	cur, ok := schemeActiveTask[t.rawTask]
	owned := ok && cur == t
	if owned {
		delete(schemeActiveTask, t.rawTask)
	}
	schemeTaskMu.Unlock()

	if owned {
		objc.Release(t.rawTask)
	}
}

func registerSchemeTask(t *darwinSchemeTask) {
	schemeTaskMu.Lock()
	schemeActiveTask[t.rawTask] = t
	schemeTaskMu.Unlock()
}

func lookupSchemeTask(rawTask pureobjc.ID) *darwinSchemeTask {
	schemeTaskMu.Lock()
	defer schemeTaskMu.Unlock()
	return schemeActiveTask[rawTask]
}

func ensureSchemeHandlerClass() (pureobjc.Class, error) {
	schemeClassOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			schemeClassErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("WKURLSchemeHandler"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriURLSchemeHandler",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("webView:startURLSchemeTask:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, webView pureobjc.ID, urlSchemeTask pureobjc.ID) {
						objc.AutoreleasePool(func() {
							schemeHandlerMu.RLock()
							handler := schemeHandlerRegistry[self]
							schemeHandlerMu.RUnlock()
							if handler == nil || urlSchemeTask == 0 {
								return
							}

							var win *Window
							var winLabel string
							if w := lookupDragWindow(webView); w != nil {
								win = w
								winLabel = w.id
							}

							task := newDarwinSchemeTask(urlSchemeTask, winLabel)
							task.win = win
							registerSchemeTask(task)

							handler.StartURLSchemeTask(task)
						})
					},
				},
				{
					Cmd: objc.Sel("webView:stopURLSchemeTask:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _webView pureobjc.ID, urlSchemeTask pureobjc.ID) {
						objc.AutoreleasePool(func() {
							schemeHandlerMu.RLock()
							handler := schemeHandlerRegistry[self]
							schemeHandlerMu.RUnlock()

							task := lookupSchemeTask(urlSchemeTask)

							if task != nil {
								if handler != nil {
									handler.StopURLSchemeTask(task)
								}
								task.markStopped()
							}
						})
					},
				},
			},
		)
		if err != nil {
			schemeClassErr = fmt.Errorf("register GouriURLSchemeHandler: %w", err)
			return
		}
		schemeClass = cls
	})
	return schemeClass, schemeClassErr
}

func newObjCSchemeHandler(handler SchemeHandler) (pureobjc.ID, error) {
	cls, err := ensureSchemeHandlerClass()
	if err != nil {
		return 0, err
	}
	inst := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	if inst == 0 {
		return 0, errors.New("alloc GouriURLSchemeHandler returned nil")
	}
	schemeHandlerMu.Lock()
	schemeHandlerRegistry[inst] = handler
	schemeHandlerMu.Unlock()
	return inst, nil
}

func releaseObjCSchemeHandler(inst pureobjc.ID) {
	if inst == 0 {
		return
	}
	schemeHandlerMu.Lock()
	delete(schemeHandlerRegistry, inst)
	schemeHandlerMu.Unlock()
	objc.Release(inst)
}

func newDarwinSchemeTask(rawTask pureobjc.ID, windowLabel string) *darwinSchemeTask {
	objc.Retain(rawTask)

	req := rawTask.Send(objc.Sel("request"))
	var rawURL, method string
	var headers map[string]string
	var body []byte

	if req != 0 {
		if nsURL := req.Send(objc.Sel("URL")); nsURL != 0 {
			rawURL = objc.GoString(nsURL.Send(objc.Sel("absoluteString")))
		}
		if nsMethod := req.Send(objc.Sel("HTTPMethod")); nsMethod != 0 {
			method = objc.GoString(nsMethod)
		}
		if nsHeaders := req.Send(objc.Sel("allHTTPHeaderFields")); nsHeaders != 0 {
			headers = goStringMapFromNSDictionary(nsHeaders)
		}
		if nsBody := req.Send(objc.Sel("HTTPBody")); nsBody != 0 {
			body = objc.GoBytes(nsBody)
		}
	}

	return &darwinSchemeTask{
		rawTask:     rawTask,
		rawURL:      rawURL,
		method:      method,
		headers:     headers,
		body:        body,
		windowLabel: windowLabel,
	}
}

func goStringMapFromNSDictionary(dict pureobjc.ID) map[string]string {
	if dict == 0 {
		return nil
	}
	keys := dict.Send(objc.Sel("allKeys"))
	count := objc.SendUintptr(keys, objc.Sel("count"))
	if count == 0 {
		return nil
	}
	out := make(map[string]string, int(count))
	objAtSel := objc.Sel("objectAtIndex:")
	objForKeySel := objc.Sel("objectForKey:")
	for i := uintptr(0); i < count; i++ {
		kID := keys.Send(objAtSel, i)
		vID := dict.Send(objForKeySel, kID)
		out[objc.GoString(kID)] = objc.GoString(vID)
	}
	return out
}

type directSchemeTaskHandle struct {
	cancel context.CancelFunc
	call   *ipc.DirectInflightCall
}

type ipcResponseSchemeHandler struct {
	app     *App
	store   *ipc.ResponseStore
	next    SchemeHandler
	mu      sync.Mutex
	cancels map[pureobjc.ID]directSchemeTaskHandle
}

func (h *ipcResponseSchemeHandler) StartURLSchemeTask(task SchemeTask) {
	if task == nil {
		return
	}
	method := task.Method()
	rawURL := task.URL()

	if h.store != nil {
		if status, headers, body, handled := h.store.ServeHTTPResponse(method, rawURL, task.Headers()); handled {
			if dt, ok := task.(*darwinSchemeTask); ok {
				_ = dt.respondOwned(status, headers, body)
			} else {
				_ = task.Respond(status, headers, body)
			}
			return
		}
	}

	if h.app != nil && ipc.IsDirectIPCURL(rawURL) {
		if strings.EqualFold(method, http.MethodOptions) {
			status, headers, body := ipc.FormatDirectIPCOptions(ipc.RequestHeader(task.Headers(), "Origin"))
			_ = task.Respond(status, headers, body)
			return
		}

		headers := task.Headers()
		body := task.Body()
		var win *Window
		var dt *darwinSchemeTask
		if concrete, ok := task.(*darwinSchemeTask); ok {
			dt = concrete
			win = concrete.win
		}
		winLabel := task.WindowLabel()
		if win == nil && winLabel != "" {
			if w, found := h.app.WindowByLabel(winLabel); found {
				win = w
			}
		}

		from, refusal := ipc.CheckDirectIPCCaller(method, rawURL, headers, body)
		if refusal != nil {
			h.app.Logger().Warn("ipc_request_refused", "window", winLabel, "origin", ipc.RequestHeader(headers, "Origin"), "url", rawURL, "error", refusal.Error())
			status, respHeaders, respBody := refusal.Response(method)
			_ = task.Respond(status, respHeaders, respBody)
			return
		}

		ctx, cancel := context.WithCancel(context.Background())
		var inflightCall *ipc.DirectInflightCall
		if h.app.directInflight != nil && win != nil {
			if cmdMeta, reqIDMeta := ipc.ExtractDirectIPCMeta(rawURL, headers); cmdMeta != "" && reqIDMeta != "" {
				inflightCall = h.app.directInflight.Begin(win.id, reqIDMeta, cmdMeta, from.Origin, cancel)
			}
		}
		rawID := task.Raw()
		if rawID != 0 {
			h.mu.Lock()
			if h.cancels == nil {
				h.cancels = make(map[pureobjc.ID]directSchemeTaskHandle)
			}
			h.cancels[rawID] = directSchemeTaskHandle{
				cancel: cancel,
				call:   inflightCall,
			}
			h.mu.Unlock()
		}

		go func() {
			defer func() {
				cancel()
				if rawID != 0 {
					h.mu.Lock()
					delete(h.cancels, rawID)
					h.mu.Unlock()
				}
			}()

			var entry ipc.ResponseEntry
			if win != nil {
				entry = win.handleDirectIPCEntry(ctx, rawURL, headers, body, from)
			} else {
				entry = h.app.handleDirectIPCEntry(ctx, winLabel, rawURL, headers, body, from)
			}
			if inflightCall != nil {
				if !h.app.directInflight.Complete(inflightCall, entry) {
					task.Fail(context.Canceled)
					return
				}
			}
			if ctx.Err() != nil {
				return
			}
			status, respHeaders, respBody := ipc.FormatDirectIPCResponse(method, from.Origin, entry)
			if dt != nil {
				_ = dt.respondOwned(status, respHeaders, respBody)
			} else {
				_ = task.Respond(status, respHeaders, respBody)
			}
		}()
		return
	}

	if h.next != nil {
		h.next.StartURLSchemeTask(task)
		return
	}
	_ = task.Respond(404, map[string]string{
		"Content-Type":   "text/plain; charset=utf-8",
		"Content-Length": "9",
		"Cache-Control":  "no-store",
	}, []byte("not found"))
}

func (h *ipcResponseSchemeHandler) StopURLSchemeTask(task SchemeTask) {
	if task != nil {
		if rawID := task.Raw(); rawID != 0 {
			h.mu.Lock()
			handle, ok := h.cancels[rawID]
			delete(h.cancels, rawID)
			h.mu.Unlock()
			if ok {
				if handle.call != nil && h.app != nil && h.app.directInflight != nil {
					h.app.directInflight.Abort(handle.call)
				} else if handle.cancel != nil {
					handle.cancel()
				}
			}
		}
	}
	if h.next != nil {
		h.next.StopURLSchemeTask(task)
	}
}

// SchemeTaskContext returns the context for the handler of a custom protocol
// request: the window that sent it with the page it shows, the installed IPC
// policy and the application's own origins.
func SchemeTaskContext(task SchemeTask) context.Context {
	ctx := context.Background()
	if task == nil {
		return ctx
	}
	if label := task.WindowLabel(); label != "" {
		ctx = ipc.WithWindowLabel(ctx, label)
	}
	if t, ok := task.(interface {
		windowContext(context.Context) context.Context
	}); ok {
		ctx = t.windowContext(ctx)
	}
	return ctx
}

type assetProviderSchemeHandler struct {
	provider core.AssetProvider
	csp      string
}

var schemeMIMETable = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".cjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".map":   "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".wasm":  "application/wasm",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".avif":  "image/avif",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".ico":   "image/x-icon",
	".txt":   "text/plain; charset=utf-8",
	".xml":   "application/xml; charset=utf-8",
	".pdf":   "application/pdf",
	".mp4":   "video/mp4",
	".m4v":   "video/mp4",
	".mov":   "video/quicktime",
	".webm":  "video/webm",
	".mp3":   "audio/mpeg",
	".m4a":   "audio/mp4",
	".aac":   "audio/aac",
	".ogg":   "audio/ogg",
	".flac":  "audio/flac",
	".wav":   "audio/wav",
}

func detectSchemeMIME(assetPath, providerMIME string) string {
	if providerMIME != "" {
		return providerMIME
	}
	ext := strings.ToLower(path.Ext(assetPath))
	if ext != "" {
		if mt, ok := schemeMIMETable[ext]; ok {
			return mt
		}
		if mt := mime.TypeByExtension(ext); mt != "" {
			return mt
		}
	}
	return "application/octet-stream"
}

func findSchemeRangeHeader(headers map[string]string) (string, bool) {
	for k, v := range headers {
		if strings.EqualFold(k, "Range") {
			trimmed := strings.TrimSpace(v)
			if trimmed != "" {
				return trimmed, true
			}
		}
	}
	return "", false
}

func parseSchemeByteRange(header string, total int64) (int64, int64, bool) {
	if total <= 0 {
		return 0, 0, false
	}
	trimmed := strings.TrimSpace(header)
	eqIdx := strings.IndexByte(trimmed, '=')
	if eqIdx <= 0 || !strings.EqualFold(strings.TrimSpace(trimmed[:eqIdx]), "bytes") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(trimmed[eqIdx+1:])
	if spec == "" || strings.ContainsRune(spec, ',') {
		return 0, 0, false
	}
	dashIdx := strings.IndexByte(spec, '-')
	if dashIdx < 0 {
		return 0, 0, false
	}
	startStr := strings.TrimSpace(spec[:dashIdx])
	endStr := strings.TrimSpace(spec[dashIdx+1:])
	if startStr == "" && endStr == "" {
		return 0, 0, false
	}
	if startStr == "" {
		suffixLen, valid := parseSchemeNonNegDigits(endStr)
		if !valid || suffixLen <= 0 {
			return 0, 0, false
		}
		if suffixLen >= total {
			return 0, total - 1, true
		}
		return total - suffixLen, total - 1, true
	}
	startVal, valid := parseSchemeNonNegDigits(startStr)
	if !valid || startVal >= total {
		return 0, 0, false
	}
	if endStr == "" {
		return startVal, total - 1, true
	}
	endVal, valid := parseSchemeNonNegDigits(endStr)
	if !valid || endVal < startVal {
		return 0, 0, false
	}
	if endVal >= total {
		endVal = total - 1
	}
	return startVal, endVal, true
}

func parseSchemeNonNegDigits(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// readableTask answers so that only the application's own pages can read it.
type readableTask struct {
	SchemeTask
	ctx context.Context
}

func (t readableTask) Respond(statusCode int, headers map[string]string, body []byte) error {
	return t.SchemeTask.Respond(statusCode, ipc.AllowAppReader(t.ctx, t.Headers(), headers), body)
}

func (h *assetProviderSchemeHandler) StartURLSchemeTask(task SchemeTask) {
	task = readableTask{SchemeTask: task, ctx: SchemeTaskContext(task)}
	isHead := strings.EqualFold(task.Method(), "HEAD")
	u, err := url.Parse(task.URL())
	if err != nil {
		var body []byte
		if !isHead {
			body = []byte("bad request")
		}
		_ = task.Respond(400, map[string]string{
			"Content-Type":   "text/plain; charset=utf-8",
			"Content-Length": "11",
		}, body)
		return
	}
	assetPath := strings.TrimPrefix(u.Path, "/")
	if assetPath == "" {
		assetPath = "index.html"
	}
	data, mimeType, err := h.provider.ServeAsset(assetPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			var body []byte
			if !isHead {
				body = []byte("not found")
			}
			_ = task.Respond(404, map[string]string{
				"Content-Type":   "text/plain; charset=utf-8",
				"Content-Length": "9",
			}, body)
			return
		}
		errBody := []byte(err.Error())
		var body []byte
		if !isHead {
			body = errBody
		}
		_ = task.Respond(500, map[string]string{
			"Content-Type":   "text/plain; charset=utf-8",
			"Content-Length": strconv.Itoa(len(errBody)),
		}, body)
		return
	}
	mimeType = detectSchemeMIME(assetPath, mimeType)
	total := int64(len(data))

	if rangeHeader, hasRange := findSchemeRangeHeader(task.Headers()); hasRange {
		start, end, ok := parseSchemeByteRange(rangeHeader, total)
		if !ok {
			_ = task.Respond(416, map[string]string{
				"Content-Type":   "text/plain; charset=utf-8",
				"Accept-Ranges":  "bytes",
				"Content-Range":  fmt.Sprintf("bytes */%d", total),
				"Content-Length": "0",
				"Cache-Control":  "no-store",
			}, nil)
			return
		}
		chunkLen := end - start + 1
		var chunk []byte
		if !isHead {
			chunk = data[start : end+1]
		}
		_ = task.Respond(206, map[string]string{
			"Content-Type":   mimeType,
			"Accept-Ranges":  "bytes",
			"Content-Range":  fmt.Sprintf("bytes %d-%d/%d", start, end, total),
			"Content-Length": strconv.FormatInt(chunkLen, 10),
			"Cache-Control":  "no-cache",
		}, chunk)
		return
	}

	var respBody []byte
	if !isHead {
		respBody = data
	}
	headers := map[string]string{
		"Content-Type":   mimeType,
		"Content-Length": strconv.FormatInt(total, 10),
		"Accept-Ranges":  "bytes",
		"Cache-Control":  "no-cache",
	}
	if h.csp != "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(mimeType)), "text/html") {
		headers["Content-Security-Policy"] = h.csp
	}
	_ = task.Respond(200, headers, respBody)
}

func (h *assetProviderSchemeHandler) StopURLSchemeTask(SchemeTask) {}

type fsAssetProvider struct {
	fsys fs.FS
}

func (p *fsAssetProvider) ServeAsset(assetPath string) ([]byte, string, error) {
	clean := path.Clean("/" + assetPath)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" {
		clean = "index.html"
	}
	data, err := fs.ReadFile(p.fsys, clean)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && path.Ext(clean) == "" {
			if fallback, ferr := fs.ReadFile(p.fsys, "index.html"); ferr == nil {
				return fallback, "text/html; charset=utf-8", nil
			}
		}
		return nil, "", err
	}
	return data, mime.TypeByExtension(path.Ext(clean)), nil
}

func (p *fsAssetProvider) FS() fs.FS {
	return p.fsys
}
