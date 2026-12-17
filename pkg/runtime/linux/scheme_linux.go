//go:build linux

package linux

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

const maxSchemeRequestBodyBytes = 16 << 20 // 16 MiB

var (
	schemeTrampolineOnce sync.Once
	schemeTrampoline     uintptr

	soupHeaderTrampolineOnce sync.Once
	soupHeaderTrampoline     uintptr

	soupHeaderCollectMu     sync.Mutex
	soupHeaderCollectNextID atomic.Uintptr
	soupHeaderCollectors    = make(map[uintptr]map[string]string)

	schemeRegistryMu     sync.RWMutex
	schemeNextID         atomic.Uintptr
	schemeNameToID       = make(map[string]uintptr)
	schemeHandlersByID   = make(map[uintptr]SchemeHandler)
	schemeContextApplied = make(map[string]bool)
)

func ensureSchemeTrampoline() uintptr {
	schemeTrampolineOnce.Do(func() {
		schemeTrampoline = purego.NewCallback(func(request uintptr, userData uintptr) {
			if request == 0 {
				return
			}
			schemeRegistryMu.RLock()
			handler := schemeHandlersByID[userData]
			schemeRegistryMu.RUnlock()
			if handler == nil {
				return
			}
			task := newLinuxSchemeTask(request)
			handler.StartURLSchemeTask(task)
		})
	})
	return schemeTrampoline
}

func ensureSoupHeaderTrampoline() uintptr {
	soupHeaderTrampolineOnce.Do(func() {
		soupHeaderTrampoline = purego.NewCallback(func(name *byte, value *byte, userData uintptr) {
			k := cStringToGo(name)
			if k == "" {
				return
			}
			v := cStringToGo(value)
			soupHeaderCollectMu.Lock()
			if m := soupHeaderCollectors[userData]; m != nil {
				m[k] = v
			}
			soupHeaderCollectMu.Unlock()
		})
	})
	return soupHeaderTrampoline
}

// registerSchemeOnWebContext registers or updates handler for scheme on the
// default WebKitWebContext. Each unique scheme name is registered with WebKitGTK
// at most once per process; subsequent calls update the Go dispatch table safely.
func registerSchemeOnWebContext(l *nativeLibs, scheme string, handler SchemeHandler) {
	if l == nil || scheme == "" || handler == nil {
		return
	}

	schemeRegistryMu.Lock()
	id, exists := schemeNameToID[scheme]
	if !exists {
		id = schemeNextID.Add(1)
		if id == 0 {
			id = schemeNextID.Add(1)
		}
		schemeNameToID[scheme] = id
	}
	schemeHandlersByID[id] = handler
	alreadyRegistered := schemeContextApplied[scheme]
	schemeContextApplied[scheme] = true
	schemeRegistryMu.Unlock()

	if alreadyRegistered {
		return
	}

	ctx := l.webkitWebContextGetDefault()
	if ctx == 0 {
		return
	}
	l.webkitWebContextRegisterURIScheme(ctx, scheme, ensureSchemeTrampoline(), id, 0)

	if l.webkitWebContextGetSecurityManager != nil {
		secMgr := l.webkitWebContextGetSecurityManager(ctx)
		if secMgr != 0 {
			if l.webkitSecurityManagerRegisterURISchemeAsSecure != nil {
				l.webkitSecurityManagerRegisterURISchemeAsSecure(secMgr, scheme)
			}
			if l.webkitSecurityManagerRegisterURISchemeAsCORSEnabled != nil {
				l.webkitSecurityManagerRegisterURISchemeAsCORSEnabled(secMgr, scheme)
			}
		}
	}
}

type linuxSchemeTask struct {
	libs        *nativeLibs
	rawReq      uintptr
	rawURL      string
	method      string
	headers     map[string]string
	body        []byte
	windowLabel string

	mu   sync.Mutex
	done bool
}

func newLinuxSchemeTask(rawReq uintptr) *linuxSchemeTask {
	l := libsInst
	l.gObjectRef(rawReq)

	rawURL := l.webkitURISchemeRequestGetURI(rawReq)
	method := http.MethodGet
	if l.webkitURISchemeRequestGetHTTPMethod != nil {
		if m := strings.TrimSpace(l.webkitURISchemeRequestGetHTTPMethod(rawReq)); m != "" {
			method = m
		}
	}

	var windowLabel string
	if l.webkitURISchemeRequestGetWebView != nil {
		if wv := l.webkitURISchemeRequestGetWebView(rawReq); wv != 0 {
			windowRegistryMu.RLock()
			if win := windowByWebView[wv]; win != nil {
				windowLabel = win.id
			}
			windowRegistryMu.RUnlock()
		}
	}

	var headers map[string]string
	if l.webkitURISchemeRequestGetHTTPHeaders != nil && l.soupMessageHeadersForeach != nil {
		if soupHdrs := l.webkitURISchemeRequestGetHTTPHeaders(rawReq); soupHdrs != 0 {
			headers = extractSoupHeaders(l, soupHdrs)
		}
	}

	var body []byte
	if l.webkitURISchemeRequestGetHTTPBody != nil && l.gInputStreamRead != nil {
		// The stream is transfer full: the caller owns it and must unref it.
		if stream := l.webkitURISchemeRequestGetHTTPBody(rawReq); stream != 0 {
			body = readGInputStream(l, stream, maxSchemeRequestBodyBytes)
			l.gObjectUnref(stream)
		}
	}

	return &linuxSchemeTask{
		libs:        l,
		rawReq:      rawReq,
		rawURL:      rawURL,
		method:      method,
		headers:     headers,
		body:        body,
		windowLabel: windowLabel,
	}
}

func extractSoupHeaders(l *nativeLibs, soupHdrs uintptr) map[string]string {
	id := soupHeaderCollectNextID.Add(1)
	if id == 0 {
		id = soupHeaderCollectNextID.Add(1)
	}
	collected := make(map[string]string)
	soupHeaderCollectMu.Lock()
	soupHeaderCollectors[id] = collected
	soupHeaderCollectMu.Unlock()

	l.soupMessageHeadersForeach(soupHdrs, ensureSoupHeaderTrampoline(), id)

	soupHeaderCollectMu.Lock()
	delete(soupHeaderCollectors, id)
	soupHeaderCollectMu.Unlock()

	if len(collected) == 0 {
		return nil
	}
	return collected
}

func readGInputStream(l *nativeLibs, stream uintptr, maxBytes int) []byte {
	const chunkSize = 32 * 1024
	buf := make([]byte, chunkSize)
	var out []byte
	for len(out) < maxBytes {
		toRead := chunkSize
		if rem := maxBytes - len(out); rem < toRead {
			toRead = rem
		}
		n := l.gInputStreamRead(stream, unsafe.Pointer(&buf[0]), uintptr(toRead), 0, 0)
		if n <= 0 {
			break
		}
		out = append(out, buf[:n]...)
	}
	return out
}

func (t *linuxSchemeTask) URL() string         { return t.rawURL }
func (t *linuxSchemeTask) Method() string      { return t.method }
func (t *linuxSchemeTask) WindowLabel() string { return t.windowLabel }
func (t *linuxSchemeTask) Raw() uintptr        { return t.rawReq }

func (t *linuxSchemeTask) Headers() map[string]string {
	if len(t.headers) == 0 {
		return nil
	}
	cp := make(map[string]string, len(t.headers))
	for k, v := range t.headers {
		cp[k] = v
	}
	return cp
}

func (t *linuxSchemeTask) Body() []byte {
	if len(t.body) == 0 {
		return nil
	}
	cp := make([]byte, len(t.body))
	copy(cp, t.body)
	return cp
}

func (t *linuxSchemeTask) Respond(statusCode int, headers map[string]string, body []byte) error {
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return errors.New("linux: scheme task already finished")
	}
	t.done = true
	t.mu.Unlock()

	bodyCopy := append([]byte(nil), body...)
	headersCopy := make(map[string]string, len(headers))
	for k, v := range headers {
		headersCopy[k] = v
	}
	allowLoopbackMedia(t.rawURL, headersCopy)

	run := func() {
		defer t.libs.gObjectUnref(t.rawReq)
		t.finishOnMain(statusCode, headersCopy, bodyCopy)
	}

	if IsMainThread() || !gtkLoopRunning.Load() {
		run()
	} else {
		DispatchMainAsync(run)
	}
	return nil
}

func (t *linuxSchemeTask) finishOnMain(statusCode int, headers map[string]string, body []byte) {
	l := t.libs

	var stream uintptr
	streamLen := int64(len(body))
	if len(body) > 0 {
		cBuf := l.gMalloc(uintptr(len(body)))
		if cBuf == nil {
			t.failOnMain("out of memory allocating scheme response buffer")
			return
		}
		copy(unsafe.Slice((*byte)(cBuf), len(body)), body)
		stream = l.gMemoryInputStreamNewFromData(cBuf, streamLen, l.gFreeSym)
	} else {
		stream = l.gMemoryInputStreamNew()
	}
	if stream == 0 {
		t.failOnMain("failed to create GMemoryInputStream")
		return
	}
	defer l.gObjectUnref(stream)

	contentType := "application/octet-stream"
	for k, v := range headers {
		if strings.EqualFold(k, "Content-Type") && strings.TrimSpace(v) != "" {
			contentType = v
			break
		}
	}

	if l.webkitURISchemeResponseNew != nil && l.webkitURISchemeRequestFinishWithResponse != nil {
		resp := l.webkitURISchemeResponseNew(stream, streamLen)
		if resp != 0 {
			defer l.gObjectUnref(resp)
			if l.webkitURISchemeResponseSetStatus != nil && statusCode > 0 {
				l.webkitURISchemeResponseSetStatus(resp, uint32(statusCode), statusReasonPhrase(statusCode))
			}
			if l.webkitURISchemeResponseSetContentType != nil {
				l.webkitURISchemeResponseSetContentType(resp, contentType)
			}
			if l.webkitURISchemeResponseSetHTTPHeaders != nil && l.soupMessageHeadersNew != nil && l.soupMessageHeadersAppend != nil {
				soupHdrs := l.soupMessageHeadersNew(soupMessageHeadersResponse)
				if soupHdrs != 0 {
					for k, v := range headers {
						if l.soupMessageHeadersReplace != nil {
							l.soupMessageHeadersReplace(soupHdrs, k, v)
						} else {
							l.soupMessageHeadersAppend(soupHdrs, k, v)
						}
					}
					// webkit_uri_scheme_response_set_http_headers takes ownership of soupHdrs (transfer full).
					l.webkitURISchemeResponseSetHTTPHeaders(resp, soupHdrs)
				}
			}
			l.webkitURISchemeRequestFinishWithResponse(t.rawReq, resp)
			return
		}
	}

	// Fallback for WebKit2GTK 4.0 (< 2.36) without WebKitURISchemeResponse.
	l.webkitURISchemeRequestFinish(t.rawReq, stream, streamLen, contentType)
}

func (t *linuxSchemeTask) Fail(err error) {
	t.mu.Lock()
	if t.done {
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
		defer t.libs.gObjectUnref(t.rawReq)
		t.failOnMain(msg)
	}
	if IsMainThread() || !gtkLoopRunning.Load() {
		run()
	} else {
		DispatchMainAsync(run)
	}
}

func (t *linuxSchemeTask) failOnMain(msg string) {
	domain := t.libs.gQuarkFromString("io.github.choism4.gouri.scheme")
	gErr := t.libs.gErrorNewLiteral(domain, 1, msg)
	t.libs.webkitURISchemeRequestFinishError(t.rawReq, gErr)
	if gErr != 0 {
		t.libs.gErrorFree(gErr)
	}
}

// allowLoopbackMedia lets pages on the app origin load media from the
// loopback server: their Content-Security-Policy header gets its origin in
// media-src. Only gouri://localhost responses are touched, the pages that
// receive the loopback base.
func allowLoopbackMedia(rawURL string, headers map[string]string) {
	origin := mediaLoopbackOrigin.Load()
	if origin == nil || !strings.HasPrefix(rawURL, appSchemeOrigin+"/") && rawURL != appSchemeOrigin {
		return
	}
	for k, v := range headers {
		if strings.EqualFold(k, "Content-Security-Policy") {
			headers[k] = cspAllowMediaOrigin(v, *origin)
		}
	}
}
