package linux

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// appSchemeOrigin is the origin of pages served by the gouri:// handler.
const appSchemeOrigin = "gouri://localhost"

// mediaLoopbackSchemes are the schemes whose localhost URLs the loopback
// fronts: the app's own gouri:// and Tauri's asset:// (convertFileSrc). A
// loopback path is <token>/<scheme>/<path>, standing for
// <scheme>://localhost/<path>.
var mediaLoopbackSchemes = map[string]bool{"gouri": true, "asset": true}

// mediaLoopbackOrigin is the running loopback's origin (http://127.0.0.1:<port>),
// or empty. The WebKit web context and its scheme handlers are process-wide,
// so this is too; gouri://localhost responses add it to their CSP media-src.
var mediaLoopbackOrigin atomic.Pointer[string]

// cspAllowMediaOrigin adds origin to the media sources a Content-Security-Policy
// allows: appended to media-src, or, without media-src, a media-src copied
// from default-src plus origin. A policy without either directive allows any
// media already, and one whose media sources are 'none' is left alone.
func cspAllowMediaOrigin(csp, origin string) string {
	if strings.TrimSpace(csp) == "" || origin == "" {
		return csp
	}
	parts := strings.Split(csp, ";")
	defaultSources := ""
	hasDefault := false
	for i, part := range parts {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "media-src":
			if len(fields) == 2 && strings.EqualFold(fields[1], "'none'") {
				return csp
			}
			parts[i] = strings.TrimRight(part, " \t") + " " + origin
			return strings.Join(parts, ";")
		case "default-src":
			if !hasDefault {
				hasDefault = true
				defaultSources = strings.Join(fields[1:], " ")
			}
		}
	}
	if !hasDefault {
		return csp
	}
	if strings.EqualFold(strings.TrimSpace(defaultSources), "'none'") {
		defaultSources = ""
	}
	directive := strings.Join(strings.Fields("media-src "+defaultSources+" "+origin), " ")
	return strings.TrimRight(strings.TrimSpace(csp), ";") + "; " + directive
}

// mediaLoopback serves gouri:// and asset:// media to WebKitGTK over
// http://127.0.0.1.
//
// WebKitGTK plays <video>/<audio> through GStreamer, whose WebKit source only
// loads http(s) and blob URLs, so media under the custom scheme never plays.
// This server is the narrow exception. It listens on a random loopback port,
// requires a per-launch random token as the first path segment, refuses a
// Host other than the listener (DNS rebinding) and an Origin/Referer other
// than the app origin when either is sent, and accepts only GET/HEAD. It
// serves exactly what the scheme serves, under the same scope and ACL checks
// (for asset://, the app's assetProtocol scope): the built-in gouri://
// handler's local files are resolved with its own checks and streamed off
// the GTK thread; any other request runs through the scheme's registered
// SchemeHandler on the GTK main thread, as WebKit calls it, with the Range
// header. Only audio/video is passed on.
type mediaLoopback struct {
	// handler returns the SchemeHandler registered for scheme, or nil.
	handler func(scheme string) SchemeHandler
	// dispatch runs fn on the GTK main thread.
	dispatch func(fn func())
	logger   *slog.Logger
	// timeout bounds how long a request waits for the handler.
	timeout time.Duration

	mu       sync.Mutex
	started  bool
	startErr error
	server   *http.Server
	token    string
	base     string // http://127.0.0.1:<port>/<token>/
	host     string // 127.0.0.1:<port>
}

func newMediaLoopback(logger *slog.Logger, handler func(scheme string) SchemeHandler, dispatch func(func())) *mediaLoopback {
	return &mediaLoopback{logger: logger, handler: handler, dispatch: dispatch, timeout: 30 * time.Second}
}

// ensureStarted starts the server on first use and returns its base URL
// (with the token, ending in "/"). A start failure is sticky and returned on
// every call.
func (m *mediaLoopback) ensureStarted() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		return m.base, m.startErr
	}
	m.started = true
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		m.startErr = fmt.Errorf("media loopback: token: %w", err)
		return "", m.startErr
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		m.startErr = fmt.Errorf("media loopback: listen: %w", err)
		return "", m.startErr
	}
	m.token = hex.EncodeToString(raw[:])
	m.host = ln.Addr().String()
	m.base = "http://" + m.host + "/" + m.token + "/"
	origin := "http://" + m.host
	mediaLoopbackOrigin.Store(&origin)
	m.server = &http.Server{
		Handler:           m,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	srv, logger := m.server, m.logger
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && logger != nil {
			logger.Error("media_loopback_stopped", "error", err)
		}
	}()
	return m.base, nil
}

// Close stops the server if it was started.
func (m *mediaLoopback) Close() error {
	m.mu.Lock()
	srv := m.server
	m.server = nil
	m.mu.Unlock()
	if srv == nil {
		return nil
	}
	mediaLoopbackOrigin.Store(nil)
	return srv.Close()
}

// allowedRequester reports whether the Origin and Referer headers, when
// present, are the app origin. WebKitGTK's media loader (GStreamer) sends
// neither, so their absence is allowed and the per-launch token is what
// authorizes the request; a page elsewhere that learned the URL still
// identifies itself through these headers and is refused.
func allowedRequester(r *http.Request) bool {
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && origin != appSchemeOrigin {
		return false
	}
	if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
		u, err := url.Parse(referer)
		if err != nil || u.Scheme+"://"+u.Host != appSchemeOrigin {
			return false
		}
	}
	return true
}

func (m *mediaLoopback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	token, host := m.token, m.host
	m.mu.Unlock()

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Host != host {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.EscapedPath(), "/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	gotToken, rest, _ := strings.Cut(rest, "/")
	if token == "" || subtle.ConstantTimeCompare([]byte(gotToken), []byte(token)) != 1 {
		http.NotFound(w, r)
		return
	}
	if !allowedRequester(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	scheme, rest, _ := strings.Cut(rest, "/")
	if !mediaLoopbackSchemes[scheme] {
		http.NotFound(w, r)
		return
	}
	h := m.handler(scheme)
	if h == nil {
		http.NotFound(w, r)
		return
	}

	schemeURL := scheme + "://localhost/" + rest
	if r.URL.RawQuery != "" {
		schemeURL += "?" + r.URL.RawQuery
	}
	headers := make(map[string]string, len(r.Header))
	for k, vs := range r.Header {
		if len(vs) > 0 {
			headers[k] = strings.Join(vs, ", ")
		}
	}
	if ap, ok := h.(*assetProviderSchemeHandler); ok && scheme == "gouri" {
		m.serveBuiltin(w, r, ap, schemeURL, headers)
		return
	}
	m.serveOnMainThread(w, r, h, schemeURL, headers)
}

// serveOnMainThread runs h on the GTK main thread, where WebKit calls scheme
// handlers, so app code (registered scheme handlers, BinaryRegistry handlers,
// the app's AssetProvider) keeps the same threading through the loopback as
// on the scheme, and as on darwin and Windows. The response is the handler's
// own, filtered by writeLoopbackResponse.
func (m *mediaLoopback) serveOnMainThread(w http.ResponseWriter, r *http.Request, h SchemeHandler, schemeURL string, headers map[string]string) {
	task := newLoopbackSchemeTask(schemeURL, r.Method, headers)
	m.dispatch(func() { h.StartURLSchemeTask(task) })

	timer := time.NewTimer(m.timeout)
	defer timer.Stop()
	select {
	case <-task.done:
	case <-r.Context().Done():
		m.dispatch(func() { h.StopURLSchemeTask(task) })
		return
	case <-timer.C:
		m.dispatch(func() { h.StopURLSchemeTask(task) })
		http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
		return
	}
	if task.err != nil {
		http.Error(w, "bad gateway", http.StatusBadGateway)
		return
	}
	writeLoopbackResponse(w, r, task)
}

// serveBuiltin answers for the built-in gouri:// handler. Local files run no
// app code, so they are resolved with the handler's own resolveLocalFile
// (same roots, traversal and symlink checks) and streamed here with
// http.ServeContent (Range, HEAD, conditional requests) instead of being read
// into memory on the GTK thread. Anything else (binary routes, the app's
// AssetProvider) runs app code and goes through serveOnMainThread.
func (m *mediaLoopback) serveBuiltin(w http.ResponseWriter, r *http.Request, ap *assetProviderSchemeHandler, schemeURL string, headers map[string]string) {
	if len(ap.localRoots) > 0 {
		filePath, _, handled, err := ap.resolveLocalFile(schemeURL)
		if handled {
			if err != nil {
				writeLoopbackError(w, err)
				return
			}
			mimeType := detectSchemeMIME(filePath, "")
			if !isMediaMIME(mimeType) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			f, err := os.Open(filePath)
			if err != nil {
				writeLoopbackError(w, err)
				return
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil {
				writeLoopbackError(w, err)
				return
			}
			hdr := w.Header()
			hdr.Set("Content-Type", mimeType)
			hdr.Set("Cache-Control", "no-cache")
			hdr.Set("Access-Control-Allow-Origin", appSchemeOrigin)
			hdr.Set("Vary", "Origin")
			hdr.Set("X-Content-Type-Options", "nosniff")
			http.ServeContent(w, r, "", info.ModTime(), f)
			return
		}
	}
	m.serveOnMainThread(w, r, ap, schemeURL, headers)
}

func writeLoopbackError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, fs.ErrPermission):
		http.Error(w, "forbidden", http.StatusForbidden)
	case errors.Is(err, fs.ErrInvalid):
		http.Error(w, "bad request", http.StatusBadRequest)
	default:
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// writeLoopbackResponse passes a handler response on: audio/video successes
// with their headers and body, error statuses without a body, and refuses a
// successful response of any other type so the loopback never exposes
// non-media resources.
func writeLoopbackResponse(w http.ResponseWriter, r *http.Request, task *loopbackSchemeTask) {
	status := task.status
	if status == 0 {
		status = http.StatusOK
	}
	contentType := ""
	for k, v := range task.headers {
		if strings.EqualFold(k, "Content-Type") {
			contentType = v
		}
	}
	if status >= 400 {
		w.WriteHeader(status)
		return
	}
	if status < 200 || status >= 300 || !isMediaMIME(contentType) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	hdr := w.Header()
	for k, v := range task.headers {
		switch strings.ToLower(k) {
		case "content-length", "access-control-allow-origin", "set-cookie":
			continue
		}
		hdr.Set(k, v)
	}
	hdr.Set("Access-Control-Allow-Origin", appSchemeOrigin)
	hdr.Set("Vary", "Origin")
	hdr.Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		// A HEAD answer carries the length of the body a GET would return.
		for k, v := range task.headers {
			if strings.EqualFold(k, "Content-Length") {
				hdr.Set("Content-Length", v)
			}
		}
		w.WriteHeader(status)
		return
	}
	hdr.Set("Content-Length", strconv.Itoa(len(task.body)))
	w.WriteHeader(status)
	_, _ = w.Write(task.body)
}

func isMediaMIME(mimeType string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	return strings.HasPrefix(mt, "audio/") || strings.HasPrefix(mt, "video/")
}

// loopbackSchemeTask is the SchemeTask the loopback hands to the gouri://
// handler in place of a WebKit request.
type loopbackSchemeTask struct {
	url, method string
	reqHeaders  map[string]string

	once    sync.Once
	done    chan struct{}
	status  int
	headers map[string]string
	body    []byte
	err     error
}

func newLoopbackSchemeTask(rawURL, method string, headers map[string]string) *loopbackSchemeTask {
	return &loopbackSchemeTask{url: rawURL, method: method, reqHeaders: headers, done: make(chan struct{})}
}

func (t *loopbackSchemeTask) URL() string                { return t.url }
func (t *loopbackSchemeTask) Method() string             { return t.method }
func (t *loopbackSchemeTask) Headers() map[string]string { return t.reqHeaders }
func (t *loopbackSchemeTask) Body() []byte               { return nil }
func (t *loopbackSchemeTask) WindowLabel() string        { return "" }
func (t *loopbackSchemeTask) Raw() uintptr               { return 0 }

func (t *loopbackSchemeTask) Respond(statusCode int, headers map[string]string, body []byte) error {
	answered := false
	t.once.Do(func() {
		t.status, t.headers, t.body = statusCode, headers, body
		answered = true
		close(t.done)
	})
	if !answered {
		return errors.New("media loopback: request already answered")
	}
	return nil
}

func (t *loopbackSchemeTask) Fail(err error) {
	if err == nil {
		err = errors.New("scheme handler failed")
	}
	t.once.Do(func() {
		t.err = err
		close(t.done)
	})
}

// mediaBaseScript runs at document start on pages served from the app origin
// only, so a top frame that navigated to a remote site never sees the token.
// It hands the loopback base to convertFileSrc and points <video>, <audio>
// and <source> elements whose src resolves to gouri://localhost/ or
// asset://localhost/ at the loopback (<base><scheme>/<path>), whether the src
// is set by property, setAttribute or markup.
func mediaBaseScript(base string) (string, error) {
	baseJSON, err := marshalSafeJSON(base)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`(function() {
  if (location.protocol !== "gouri:" || location.host !== "localhost") { return; }
  var base = %s;
  var schemes = ["gouri", "asset"];
  Object.defineProperty(window, "__GOURI_MEDIA_BASE__", { value: base, writable: false, configurable: false, enumerable: false });
  function rewrite(value) {
    var abs;
    try { abs = new URL(String(value), document.baseURI).href; } catch (e) { return value; }
    for (var i = 0; i < schemes.length; i++) {
      var prefix = schemes[i] + "://localhost/";
      if (abs.indexOf(prefix) === 0) { return base + schemes[i] + "/" + abs.slice(prefix.length); }
    }
    return value;
  }
  function isMedia(el) {
    return el instanceof HTMLMediaElement || el instanceof HTMLSourceElement;
  }
  function hookSrc(proto) {
    var d = Object.getOwnPropertyDescriptor(proto, "src");
    if (!d || !d.set || !d.get) { return; }
    Object.defineProperty(proto, "src", {
      configurable: true,
      enumerable: d.enumerable,
      get: d.get,
      set: function(v) { d.set.call(this, rewrite(v)); }
    });
  }
  hookSrc(HTMLMediaElement.prototype);
  hookSrc(HTMLSourceElement.prototype);
  var setAttr = Element.prototype.setAttribute;
  Element.prototype.setAttribute = function(name, value) {
    if (isMedia(this) && String(name).toLowerCase() === "src") { value = rewrite(value); }
    return setAttr.call(this, name, value);
  };
  function fix(el) {
    if (!isMedia(el)) { return; }
    var raw = el.getAttribute("src");
    if (!raw) { return; }
    var next = rewrite(raw);
    if (next !== raw) { setAttr.call(el, "src", next); }
  }
  new MutationObserver(function(records) {
    records.forEach(function(rec) {
      if (rec.type === "attributes") { fix(rec.target); return; }
      rec.addedNodes.forEach(function(n) {
        if (n.nodeType !== 1) { return; }
        fix(n);
        if (n.querySelectorAll) { n.querySelectorAll("video,audio,source").forEach(fix); }
      });
    });
  }).observe(document, { subtree: true, childList: true, attributes: true, attributeFilter: ["src"] });
})();`, baseJSON), nil
}
