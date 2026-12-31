package desktopadapter

import (
	"bytes"
	"container/list"
	"context"
	stdhttp "net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// Only this queue owns its ResponseStore. The store does all byte accounting,
// expiry and eviction. Metadata follows the same FIFO order and is removed
// on consumption or whenever the store drops its oldest entries.
type responseQueue struct {
	ttl            time.Duration
	useTauriOrigin bool
	goos           string
	mu             sync.Mutex
	store          *ipc.ResponseStore
	fifo           list.List
	index          map[string]*list.Element
}
type receipt struct {
	stop  func()
	token string
	doc   document
}

func newResponseQueue(cfg ipc.ResponseStoreConfig) *responseQueue {
	ttl := cfg.TTL
	if ttl <= 0 {
		ttl = ipc.DefaultResponseStoreTTL
	}
	// A supplied clock is advanced explicitly by the caller.
	if cfg.Now != nil {
		ttl = 0
	}
	return &responseQueue{ttl: ttl, store: ipc.NewResponseStore(cfg), index: make(map[string]*list.Element)}
}
func (q *responseQueue) remove(el *list.Element) {
	el.Value.(receipt).stop()
	delete(q.index, el.Value.(receipt).token)
	q.fifo.Remove(el)
}
func (q *responseQueue) prune() {
	for q.fifo.Len() > q.store.Len() {
		q.remove(q.fifo.Front())
	}
}
func (q *responseQueue) discard(el *list.Element) {
	q.mu.Lock()
	defer q.mu.Unlock()
	token := el.Value.(receipt).token
	if q.index[token] != el {
		return
	}
	q.store.Take(token)
	q.remove(el)
	q.prune()
}

// A host may expose a generation check without a cancellable context.
// Reclaim those dead documents before they can displace a live response.
// No native callback may run under the queue lock.
func (q *responseQueue) discardDead() {
	q.mu.Lock()
	entries := make([]*list.Element, 0, len(q.index))
	for _, el := range q.index {
		entries = append(entries, el)
	}
	q.mu.Unlock()
	for _, el := range entries {
		if !el.Value.(receipt).doc.live() {
			q.discard(el)
		}
	}
}
func (q *responseQueue) canUseResponseScheme(origin string, https bool) bool {
	if !q.useTauriOrigin {
		return ipc.CanUseIPCResponseScheme(origin, "")
	}
	if _, err := parseStrictOrigin(origin); err != nil {
		return false
	}
	return origin == TauriOrigin(q.goos, https)
}

func (q *responseQueue) put(d document, e ipc.ResponseEntry) (string, bool) {
	if d.current == nil || !d.live() || !q.canUseResponseScheme(d.origin, viewHTTPS(d.view)) || (!e.IsBinary && len(e.Data) <= q.store.Threshold()) {
		return "", false
	}
	q.discardDead()
	d.window = d.view.WindowLabel() // where the page is now, and where it asks for the reply
	e.Data = slices.Clone(e.Data)
	q.mu.Lock()
	token, ok := q.store.Put(e)
	if !ok {
		q.mu.Unlock()
		return "", false
	}
	// Both callbacks are disarmed on consumption or eviction. Identity of
	// the list element keeps a delayed callback from deleting a later receipt.
	var timer *time.Timer
	var stop func() bool
	el := q.fifo.PushBack(receipt{token: token, doc: d, stop: func() {
		stop()
		if timer != nil {
			timer.Stop()
		}
	}})
	discard := func() { q.discard(el) }
	stop = context.AfterFunc(d.ctx, discard)
	if q.ttl > 0 {
		timer = time.AfterFunc(q.ttl, discard)
	}
	q.index[token] = el
	q.prune()
	q.mu.Unlock()
	// A commit can race the first liveness check and insertion.
	if !d.live() {
		q.discard(el)
		return "", false
	}
	return token, true
}

// DocumentEnd runs before the next document can issue requests.
// Compare view identity so a new view reusing the label keeps its replies.
func (b *Bindings) DocumentEnd(view *tauri.Webview) {
	if h, ok := b.handoffs.LoadAndDelete(view); ok {
		b.inflight.CancelWindow(h.(*handoff).key)
	}
	q := b.responses
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, el := range q.index {
		r := el.Value.(receipt)
		if r.doc.view == view {
			q.store.Take(r.token)
			q.remove(el)
		}
	}
	q.prune()
}
func (q *responseQueue) lookup(token string) *list.Element {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.store.EvictExpired()
	q.prune()
	return q.index[token]
}

// Use an empty store for the public miss response. No unverified token
// is ever passed to the live store.
func missingReceipt(method string, headers map[string]string) http.Response[[]byte] {
	_, h, data := ipc.FormatDirectIPCError(method, ipc.RequestHeader(headers, "Origin"), "ipc response not found")
	res := schemeResponse(404, h, data)
	res.Status, _ = http.StatusCodeFromUint16(404)
	return res
}
func (q *responseQueue) read(el *list.Element, now document, method string, headers map[string]string) http.Response[[]byte] {
	entry, status := q.take(el, now)
	switch status {
	case 403:
		return ipcFailure(403)
	case 404:
		return missingReceipt(method, headers)
	}
	return schemeResponse(ipc.FormatDirectIPCResponse(method, ipc.RequestHeader(headers, "Origin"), entry))
}

func (q *responseQueue) take(el *list.Element, now document) (ipc.ResponseEntry, int) {
	if el == nil {
		return ipc.ResponseEntry{}, 404
	}
	saved := el.Value.(receipt)
	old := saved.doc
	// Live generation callbacks are native code. Never call them under mu.
	if old.command != now.command || old.view != now.view || old.window != now.window || old.origin != now.origin || now.current == nil || !old.live() || !now.live() {
		return ipc.ResponseEntry{}, 403
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.index[saved.token] != el {
		return ipc.ResponseEntry{}, 404
	}
	entry, found := q.store.Take(saved.token)
	if !found {
		q.remove(el)
		q.prune()
		return ipc.ResponseEntry{}, 404
	}
	q.remove(el)
	q.prune()
	return entry, 200
}

func uniqueHeaders(h *http.HeaderMap) (map[string]string, bool) {
	result := make(map[string]string, h.KeysLen())
	for name, value := range h.All() {
		k := stdhttp.CanonicalHeaderKey(name.String())
		if _, exists := result[k]; exists {
			return nil, false
		}
		result[k] = value.RawString()
	}
	return result, true
}

func publicHeaders(h *http.HeaderMap) (map[string]string, bool) {
	result, ok := uniqueHeaders(h)
	if !ok {
		return nil, false
	}
	delete(result, "Tauri-Invoke-Key")
	delete(result, port.DocumentHeader)
	return result, true
}

func schemeResponse(status int, h map[string]string, data []byte) http.Response[[]byte] {
	b := http.NewResponseBuilder().Status(uint16(status))
	for name, value := range h {
		b.Header(name, value)
	}
	out, err := http.BuildResponse(b, slices.Clone(data))
	if err != nil {
		return failure(500)
	}
	return out
}

func ipcFailure(status int) http.Response[[]byte] {
	return schemeResponse(status, map[string]string{"Vary": "Origin", "Cache-Control": "no-store"}, nil)
}

func ipcFailureOrigin(status int, allowOrigin string) http.Response[[]byte] {
	h := map[string]string{"Cache-Control": "no-store"}
	if allowOrigin != "" {
		h["Access-Control-Allow-Origin"] = allowOrigin
	}
	return schemeResponse(status, h, nil)
}

func withAllowOrigin(h map[string]string, useTauriOrigin bool, allowOrigin string) map[string]string {
	if !useTauriOrigin {
		return h
	}
	out := make(map[string]string, len(h)+1)
	for k, v := range h {
		out[k] = v
	}
	out["Access-Control-Allow-Origin"] = allowOrigin
	return out
}

func viewHTTPS(v commandView) bool {
	if h, ok := v.(interface{ UseHTTPSScheme() bool }); ok {
		return h.UseHTTPSScheme()
	}
	return false
}

func endpoint(uri string) (direct, stored bool) {
	u, e := url.Parse(uri)
	if e != nil {
		return false, false
	}
	return strings.EqualFold(u.Hostname(), ipc.DirectIPCHost) || strings.HasPrefix(u.Path, ipc.DirectIPCPathPrefix),
		strings.EqualFold(u.Hostname(), ipc.IPCResponseHost) || strings.HasPrefix(u.Path, ipc.IPCResponsePathPrefix)
}

func parseTauriDirectOrResponse(uri, goos string, https bool) (direct, stored bool, token string, ok bool) {
	var pathPart string
	switch {
	case strings.HasPrefix(uri, "tauri://localhost/"):
		// On Windows and Android, wry.RevertURIWorkAround rewrites
		// http(s)://tauri.localhost/... back to tauri://localhost/... before
		// calling the scheme handler. Reject any other scheme, host, port, or
		// userinfo.
		pathPart = strings.TrimPrefix(uri, "tauri://localhost")
	case isWindowsOrAndroid(goos):
		expected := TauriOrigin(goos, https)
		if !strings.HasPrefix(uri, expected+"/") {
			return false, false, "", false
		}
		pathPart = strings.TrimPrefix(uri, expected)
	default:
		return false, false, "", false
	}
	if idx := strings.IndexAny(pathPart, "?#"); idx >= 0 {
		pathPart = pathPart[:idx]
	}
	switch {
	case strings.HasPrefix(pathPart, ipc.DirectIPCPathPrefix):
		return true, false, "", true
	case strings.HasPrefix(pathPart, ipc.IPCResponsePathPrefix):
		tok := strings.TrimPrefix(pathPart, ipc.IPCResponsePathPrefix)
		return false, true, tok, tok != "" && !strings.ContainsAny(tok, "/\\?#")
	default:
		return false, false, "", false
	}
}

func canonicalTauriURIOrigin(rawURL, goos string, https bool) string {
	origin := rawOriginOfURL(rawURL)
	if isWindowsOrAndroid(goos) && origin == "tauri://localhost" {
		return TauriOrigin(goos, https)
	}
	return origin
}

// Scheme reserves both IPC paths before the public router sees the URL.
// OPTIONS describes the transport only and never executes or consumes.

// checkDirectOrigin mirrors pkg/ipc.CheckDirectIPCCaller's Origin and body
// checks for both default (gouri://) and app.useTauriOrigin modes.
func checkDirectOrigin(useTauriOrigin bool, rawURL string, headers map[string]string, body []byte, isJSONCheck bool) (origin string, status int, msg string) {
	return checkDirectOriginForRequest(useTauriOrigin, "", false, "", rawURL, headers, body, isJSONCheck, port.CommittedSender{})
}

func checkDirectOriginForRequest(useTauriOrigin bool, goos string, https bool, label, rawURL string, headers map[string]string, body []byte, isJSONCheck bool, sender port.CommittedSender) (origin string, status int, msg string) {
	rawVal, hasOrigin := headers["Origin"]
	raw := strings.TrimSpace(rawVal)
	if !hasOrigin {
		if !useTauriOrigin {
			if u, err := url.Parse(rawURL); err == nil && strings.EqualFold(u.Scheme, "gouri") && strings.EqualFold(u.Host, "localhost") {
				if referer := strings.TrimSpace(ipc.RequestHeader(headers, "Referer")); referer == "" || ipc.OriginFromURL(referer) == "gouri://localhost" {
					raw = "gouri://localhost"
				}
			}
		} else if !isWindowsOrAndroid(goos) && sender.Label == label && (label != "" || port.IsSchemeSender(sender, label)) && sender.MainFrame && !sender.FrameUnknown && sender.URL != "" {
			// WebKit omits Origin on same-origin fetches to a custom scheme.
			// Accept an absent Origin only when the live main-frame document's
			// attested URL shares the exact origin of the request URI; never
			// consult Referer.
			senderOrigin := rawOriginOfURL(sender.URL)
			reqOrigin := canonicalTauriURIOrigin(rawURL, goos, https)
			if _, serr := parseStrictOrigin(senderOrigin); serr == nil {
				if _, rerr := parseStrictOrigin(reqOrigin); rerr == nil && senderOrigin == reqOrigin && reqOrigin == TauriOrigin(goos, https) {
					raw = senderOrigin
				}
			}
		}
	}
	if hasOrigin && raw == "" {
		return "", 403, ipc.ErrCodePermissionDenied + ": the request has no Origin header"
	}
	if raw == "" {
		return "", 403, ipc.ErrCodePermissionDenied + ": the request has no Origin header"
	}
	if strings.EqualFold(raw, "null") {
		return "", 403, ipc.ErrCodePermissionDenied + ": a page without an origin of its own cannot use direct requests"
	}
	origin = ipc.OriginFromURL(raw)
	if origin == "" {
		return "", 403, ipc.ErrCodePermissionDenied + ": the Origin header is not an address"
	}
	if useTauriOrigin {
		if _, err := parseStrictOrigin(raw); err != nil {
			return "", 403, ipc.ErrCodePermissionDenied + ": " + err.Error()
		}
		if raw != TauriOrigin(goos, https) && goos != "" {
			return "", 403, ipc.ErrCodePermissionDenied + ": Origin does not match the application origin"
		}
		if sender.URL != "" && canonicalTauriURIOrigin(sender.URL, goos, https) != raw {
			return "", 403, ipc.ErrCodePermissionDenied + ": Origin does not match the document origin"
		}
	}
	if isJSONCheck && len(bytes.TrimSpace(body)) == 0 && strings.HasPrefix(strings.ToLower(ipc.RequestHeader(headers, "Content-Type")), "application/json") {
		return "", 403, ipc.ErrCodePermissionDenied + ": the webview did not pass on the body of the request"
	}
	return origin, 0, ""
}

func (b *Bindings) Scheme(p port.Protocol, next rt.UriSchemeProtocolHandler) rt.UriSchemeProtocolHandler {
	return func(label string, r http.Request[[]byte], reply func(http.Response[[]byte])) {
		uri, method := r.URI.String(), strings.ToUpper(r.Method.String())
		v, hasView := p.Lookup(label).(commandView)
		https := viewHTTPS(v)
		var direct, stored bool
		var tauriToken string
		var tauriTokenOK bool
		if b.useTauriOrigin {
			direct, stored, tauriToken, tauriTokenOK = parseTauriDirectOrResponse(uri, b.effectiveGOOS(), https)
		} else {
			direct, stored = endpoint(uri)
		}
		if !direct && !stored {
			if next == nil {
				reply(failure(404))
			} else {
				next(label, r, reply)
			}
			return
		}
		allowOrigin := "*"
		if b.useTauriOrigin {
			allowOrigin = TauriOrigin(b.effectiveGOOS(), https)
		}
		fail := func(status int) http.Response[[]byte] {
			if b.useTauriOrigin {
				return ipcFailureOrigin(status, allowOrigin)
			}
			return ipcFailure(status)
		}
		if method == "OPTIONS" {
			reqOrigin := ""
			if headers, ok := publicHeaders(r.Headers); ok {
				reqOrigin = ipc.RequestHeader(headers, "Origin")
			}
			status, h, data := ipc.FormatDirectIPCOptions(reqOrigin)
			h = withAllowOrigin(h, b.useTauriOrigin, allowOrigin)
			h["Access-Control-Allow-Headers"] = "Tauri-Invoke-Key, X-Gouri-Response-Method, X-Gouri-Args, " + port.DocumentHeader + ", " + h["Access-Control-Allow-Headers"]
			reply(schemeResponse(status, h, data))
			return
		}
		headers, ok := publicHeaders(r.Headers)
		if !ok {
			reply(fail(400))
			return
		}
		origin := ipc.RequestHeader(headers, "Origin")
		if (!stored && method != "POST") || (stored && method != "GET" && method != "HEAD" && !(method == "POST" && headers["X-Gouri-Response-Method"] == "GET")) {
			_, h, data := ipc.FormatDirectIPCError(method, origin, ipc.ErrCodePermissionDenied+": only POST and OPTIONS are allowed, not "+method)
			res := schemeResponse(405, withAllowOrigin(h, b.useTauriOrigin, allowOrigin), data)
			res.Status, _ = http.StatusCodeFromUint16(405)
			reply(res)
			return
		}
		if !hasView || v.Label() != label {
			reply(fail(403))
			return
		}
		p.SchemeSender(v, r, func(sender port.CommittedSender) {
			if !port.IsSchemeSender(sender, label) { // nothing has run, so the key script sends it once more
				reply(fail(int(port.DocumentRefused.Uint16())))
				return
			}
			var parsed ipc.DirectIPCRequest
			var el *list.Element
			var cmd string
			if stored {
				// Same-origin fetch sends Origin on POST. GET and HEAD remain
				// available to clients supplying the same credentials.
				if method == "POST" && headers["X-Gouri-Response-Method"] == "GET" {
					method = "GET"
				}
				var token string
				var tokOK bool
				if b.useTauriOrigin {
					token, tokOK = tauriToken, tauriTokenOK
				} else {
					token, tokOK = ipc.ParseIPCResponseToken(uri)
				}
				if !tokOK || direct {
					reply(fail(400))
					return
				}
				el = b.responses.lookup(token)
				if el == nil {
					res := missingReceipt(method, headers)
					if b.useTauriOrigin {
						res.Headers.Insert(http.MustParseHeaderName("Access-Control-Allow-Origin"), http.MustHeaderValue(allowOrigin))
					}
					reply(res)
					return
				}
				cmd = el.Value.(receipt).doc.command
			} else {
				var err error
				parseURI := uri
				if b.useTauriOrigin {
					if u, pe := url.Parse(uri); pe == nil {
						parseURI = u.EscapedPath()
						if u.RawQuery != "" {
							parseURI += "?" + u.RawQuery
						}
					}
				}
				parsed, ok, err = ipc.ParseDirectIPCRequest(parseURI, headers, r.Body)
				if err != nil {
					status, h, data := ipc.FormatDirectIPCError(method, origin, err.Error())
					reply(schemeResponse(status, withAllowOrigin(h, b.useTauriOrigin, allowOrigin), data))
					return
				}
				if !ok {
					reply(fail(400))
					return
				}
				cmd = parsed.Cmd
			}
			if checkedOrigin, refuseStatus, refuseMsg := checkDirectOriginForRequest(b.useTauriOrigin, b.effectiveGOOS(), https, label, uri, headers, r.Body, !stored, sender); refuseStatus != 0 {
				_, h, data := ipc.FormatDirectIPCError(method, origin, refuseMsg)
				res := schemeResponse(refuseStatus, withAllowOrigin(h, b.useTauriOrigin, allowOrigin), data)
				res.Status, _ = http.StatusCodeFromUint16(uint16(refuseStatus))
				reply(res)
				return
			} else if origin == "" {
				origin = checkedOrigin
			}
			authorized, denial := p.AuthorizeScheme(v, cmd, r, sender)
			req, _, ok := authorized.For(v)
			if !ok {
				if !stored && denial != "" {
					status, h, data := ipc.FormatDirectIPCError(method, origin, denial)
					reply(schemeResponse(status, withAllowOrigin(h, b.useTauriOrigin, allowOrigin), data))
				} else {
					reply(fail(403))
				}
				return
			}
			d := bindingDocument(v, req)
			if stored {
				res := b.responses.read(el, d, method, headers)
				if b.useTauriOrigin {
					res.Headers.Insert(http.MustParseHeaderName("Access-Control-Allow-Origin"), http.MustHeaderValue(allowOrigin))
				}
				reply(res)
				return
			}
			d.ctx = ipc.WithHeaders(d.ctx, headers)
			ctx, cancel := context.WithCancel(d.ctx)
			d.ctx = ctx
			var inflightCall *ipc.DirectInflightCall
			if b.inflight != nil && parsed.ID != "" {
				if inflightCall = b.beginHandoff(d, parsed.ID, cancel); inflightCall.Overtaken() {
					cancel()
					reply(fail(403)) // the page has given up this request before it sent the message
					return
				}
			}
			b.dispatchOwned(d, core.InvokeRequest{ID: parsed.ID, Cmd: cmd, Args: slices.Clone(parsed.Args)}, func(entry ipc.ResponseEntry) {
				defer cancel()
				if inflightCall != nil && !b.inflight.Complete(inflightCall, entry) {
					reply(fail(403))
					return
				}
				status, h, data := ipc.FormatDirectIPCResponse(method, origin, entry)
				reply(schemeResponse(status, withAllowOrigin(h, b.useTauriOrigin, allowOrigin), data))
			}, func() {
				defer cancel()
				if inflightCall != nil {
					b.inflight.Complete(inflightCall, entryError("the page that sent the request is gone, or it moved before the command ran"))
				}
				reply(fail(403))
			})
		})
	}
}
