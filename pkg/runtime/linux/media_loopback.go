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
	"strings"
	"sync"
	"time"
)

// appSchemeOrigin is the origin of pages served by the default gouri:// handler.
const appSchemeOrigin = "gouri://localhost"

// mediaLoopback serves convertFileSrc media over http://127.0.0.1.
//
// WebKitGTK plays <video>/<audio> through GStreamer, whose WebKit source only
// loads http(s) and blob URLs, so media under the custom scheme never plays.
// This server is the narrow exception: it listens on a random loopback port,
// starts only when a window could use it, requires a per-launch random token
// in every path, rejects requests whose Origin/Referer (when sent) is not the
// app origin or whose Host is not the listener, and serves only audio/video files that
// the gouri:// handler itself would serve from its local file roots (same
// scope and symlink checks), with Range support.
type mediaLoopback struct {
	// handler returns the current default gouri:// handler, or nil.
	handler func() *assetProviderSchemeHandler
	logger  *slog.Logger

	mu       sync.Mutex
	started  bool
	startErr error
	listener net.Listener
	server   *http.Server
	token    string
	base     string // http://127.0.0.1:<port>/<token>/
	host     string // 127.0.0.1:<port>
}

func newMediaLoopback(logger *slog.Logger, handler func() *assetProviderSchemeHandler) *mediaLoopback {
	return &mediaLoopback{logger: logger, handler: handler}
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
	m.listener = ln
	m.token = hex.EncodeToString(raw[:])
	m.host = ln.Addr().String()
	m.base = "http://" + m.host + "/" + m.token + "/"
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
	// The Host check rejects DNS-rebinding pages that reach the port under
	// another name.
	if r.Host != host {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	escaped := r.URL.EscapedPath()
	rest, ok := strings.CutPrefix(escaped, "/")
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
	h := m.handler()
	if h == nil || len(h.localRoots) == 0 {
		http.NotFound(w, r)
		return
	}
	filePath, _, handled, err := h.resolveLocalFile(appSchemeOrigin + "/" + rest)
	if !handled {
		http.NotFound(w, r)
		return
	}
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
	hdr.Set("X-Content-Type-Options", "nosniff")
	hdr.Set("Access-Control-Allow-Origin", appSchemeOrigin)
	hdr.Set("Vary", "Origin")
	// ServeContent handles Range (206/416), HEAD and conditional requests and
	// streams from the file instead of reading it into memory.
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

func isMediaMIME(mimeType string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	return strings.HasPrefix(mt, "audio/") || strings.HasPrefix(mt, "video/")
}

// mediaBaseScript exposes the loopback base to the bridge's convertFileSrc,
// only on pages served from the app origin, so a top frame that navigated to
// a remote site never sees the token.
func mediaBaseScript(base string) (string, error) {
	baseJSON, err := marshalSafeJSON(base)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`(function() {
  if (location.protocol !== "gouri:" || location.host !== "localhost") { return; }
  Object.defineProperty(window, "__GOURI_MEDIA_BASE__", { value: %s, writable: false, configurable: false, enumerable: false });
})();`, baseJSON), nil
}
