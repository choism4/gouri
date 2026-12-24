// Package medialoopback plays media of an application with WebKitGTK, whose <video> and <audio> cannot load an address
// of a custom scheme. Tauri has the same limit and no answer to it, so this is Gouri's own.
package medialoopback

import (
	"context"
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
	"time"

	"github.com/choism4/gouri/pkg/protocol"
)

// appSchemeOrigin is the origin of pages served by the gouri:// handler.
const appSchemeOrigin = "gouri://localhost"

// schemes are the schemes whose localhost URLs the loopback
// fronts: the app's own gouri:// and Tauri's asset:// (convertFileSrc). A
// loopback path is <token>/<scheme>/<path>, standing for
// <scheme>://localhost/<path>.
var schemes = map[string]bool{"gouri": true, "asset": true}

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

// Server serves gouri:// and asset:// media to WebKitGTK over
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
// handler on the GTK main thread, as WebKit calls it, with the Range
// header. Only audio/video is passed on.
type Server struct {
	options Options

	mu       sync.Mutex
	started  bool
	startErr error
	server   *http.Server
	token    string
	base     string // http://127.0.0.1:<port>/<token>/
	host     string // 127.0.0.1:<port>
}

// Handler is the handler of a scheme. It calls respond once, now or later.
type Handler = func(ctx context.Context, method, uri string, headers map[string]string, body []byte, respond func(int, map[string]string, []byte))

// Options is what a Server stands on.
type Options struct {
	Logger *slog.Logger // nil for none
	// Handler is the one of a scheme, or nil.
	Handler func(scheme string) Handler
	// Files finds the local file that a gouri:// address stands for, with the checks of the scheme, if it is one.
	// Such a file is streamed. It can be nil.
	Files func(uri string) (path string, handled bool, err error)
	// Dispatch runs fn where the handlers of the application run, on the main thread.
	Dispatch func(fn func())
	// Timeout bounds how long a request waits for the handler, 30 seconds if it is 0.
	Timeout time.Duration
}

// New makes a server that Start starts.
func New(o Options) *Server {
	if o.Timeout == 0 {
		o.Timeout = 30 * time.Second
	}
	return &Server{options: o}
}

// Start starts the server on first use and returns its base URL
// (with the token, ending in "/"). A start failure is sticky and returned on
// every call.
func (m *Server) Start() (string, error) {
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
	m.server = &http.Server{
		Handler:           m,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	srv, logger := m.server, m.options.Logger
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && logger != nil {
			logger.Error("media_loopback_stopped", "error", err)
		}
	}()
	return m.base, nil
}

// Close stops the server if it was started.
func (m *Server) Close() error {
	m.mu.Lock()
	srv := m.server
	m.server = nil
	m.mu.Unlock()
	if srv == nil {
		return nil
	}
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

func (m *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	if !schemes[scheme] {
		http.NotFound(w, r)
		return
	}
	h := m.options.Handler(scheme)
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
	if m.options.Files != nil && scheme == "gouri" {
		if path, handled, err := m.options.Files(schemeURL); handled {
			serveFile(w, r, path, err)
			return
		}
	}
	m.serveOnMainThread(w, r, h, schemeURL, headers)
}

// serveOnMainThread runs h on the GTK main thread, where WebKit calls scheme
// handlers, so app code (registered scheme handlers, BinaryRegistry handlers,
// the app's AssetProvider) keeps the same threading through the loopback as
// on the scheme, and as on darwin and Windows. The response is the handler's
// own, filtered by writeLoopbackResponse.
func (m *Server) serveOnMainThread(w http.ResponseWriter, r *http.Request, h Handler, schemeURL string, headers map[string]string) {
	// It ends when the reader goes away, or when the time is over.
	ctx, cancel := context.WithTimeout(r.Context(), m.options.Timeout)
	defer cancel()
	answers := make(chan *response, 1)
	answer := func(a *response) {
		select {
		case answers <- a:
		default: // there is one
		}
	}
	m.options.Dispatch(func() {
		defer func() {
			if recover() != nil {
				answer(nil)
			}
		}()
		if ctx.Err() != nil {
			return
		}
		h(context.Background(), r.Method, schemeURL, headers, nil, func(status int, headers map[string]string, body []byte) {
			answer(&response{status, headers, body})
		})
	})
	select {
	case a := <-answers:
		if a == nil {
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
		writeLoopbackResponse(w, r, a)
	case <-ctx.Done():
		if r.Context().Err() == nil {
			http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
		}
	}
}

type response struct {
	status  int
	headers map[string]string
	body    []byte
}

// serveFile streams a local file with http.ServeContent (Range, HEAD, conditional requests), instead of reading it into
// memory on the main thread. No code of the application runs for it.
func serveFile(w http.ResponseWriter, r *http.Request, path string, err error) {
	if err != nil {
		writeLoopbackError(w, err)
		return
	}
	mimeType := protocol.DetectMIME(path, nil)
	if !isMediaMIME(mimeType) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	f, err := os.Open(path)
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
func writeLoopbackResponse(w http.ResponseWriter, r *http.Request, task *response) {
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

// AllowMedia lets a page of the application load media from here: the Content-Security-Policy in headers, which belong
// to the answer for uri, gets the origin of the server in media-src.
func (m *Server) AllowMedia(uri string, headers map[string]string) {
	m.mu.Lock()
	host := m.host
	m.mu.Unlock()
	if host == "" || !strings.HasPrefix(uri, appSchemeOrigin+"/") && uri != appSchemeOrigin {
		return
	}
	for k, v := range headers {
		if strings.EqualFold(k, "Content-Security-Policy") {
			headers[k] = cspAllowMediaOrigin(v, "http://"+host)
		}
	}
}

// Script starts the server and gives the script for every page.
func (m *Server) Script() (string, error) {
	base, err := m.Start()
	if err != nil {
		return "", err
	}
	return mediaBaseScript(base), nil
}

// mediaBaseScript runs at document start on pages served from the app origin
// only, so a top frame that navigated to a remote site never sees the token.
// It hands the loopback base to convertFileSrc and points <video>, <audio>
// and <source> elements whose src resolves to gouri://localhost/ or
// asset://localhost/ at the loopback (<base><scheme>/<path>), whether the src
// is set by property, setAttribute or markup.
func mediaBaseScript(base string) string {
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
})();`, strconv.Quote(base)) // an address in ASCII
}
