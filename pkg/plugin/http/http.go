// Package http implements an HTTP client plugin compatible with
// @tauri-apps/plugin-http (tauri-plugin-http): the webview's fetch() runs in
// Go, limited to the URLs the capability scope allows.
package http

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	nethttp "net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/internal/urlpattern"
)

const (
	// PluginName is the upstream plugin identifier.
	PluginName = "http"

	CmdFetch           = "plugin:http|fetch"
	CmdFetchSend       = "plugin:http|fetch_send"
	CmdFetchReadBody   = "plugin:http|fetch_read_body"
	CmdFetchCancel     = "plugin:http|fetch_cancel"
	CmdFetchCancelBody = "plugin:http|fetch_cancel_body"

	// UserAgent is sent when the request has no User-Agent header (the
	// upstream crate name and version).
	UserAgent = "tauri-plugin-http/2.10.0"

	clientConfigHeader      = "client-config"
	defaultMaxRedirections  = 10
	readChunkSize           = 64 * 1024
	errRequestCanceled      = "Request canceled"
	errDangerousNotEnabled  = "dangerous settings used but are not enabled"
	errURLNotAllowedPattern = "url not allowed on the configured scope: %s"
)

// Option configures a Plugin.
type Option func(*Plugin)

// WithScope sets the URL scope used when no Tauri capability ACL is active
// (with a capability policy, the capability scope is used instead, exactly
// like upstream). Entries are URLPattern strings such as
// "https://api.example.com/*". With neither, every URL is denied.
func WithScope(allow []string, deny []string) Option {
	return func(p *Plugin) {
		p.defaultAllow = append(p.defaultAllow, allow...)
		p.defaultDeny = append(p.defaultDeny, deny...)
	}
}

// WithScopeRedirects checks every redirect against the scope
// (plugins.http.scopeRedirects in tauri.conf.json).
func WithScopeRedirects(on bool) Option {
	return func(p *Plugin) { p.scopeRedirects = on }
}

// WithDangerousSettings accepts the danger client option (upstream's
// dangerous-settings cargo feature). Off by default.
func WithDangerousSettings(on bool) Option {
	return func(p *Plugin) { p.dangerous = on }
}

// WithUnsafeHeaders sends forbidden request headers (upstream's
// unsafe-headers cargo feature). Off by default.
func WithUnsafeHeaders(on bool) Option {
	return func(p *Plugin) { p.unsafeHeaders = on }
}

// WithBaseTransport sets the transport requests are built on (tests).
func WithBaseTransport(t *nethttp.Transport) Option {
	return func(p *Plugin) {
		if t != nil {
			p.baseTransport = t
		}
	}
}

// Plugin is the http plugin.
type Plugin struct {
	defaultAllow   []string
	defaultDeny    []string
	scopeRedirects bool
	dangerous      bool
	unsafeHeaders  bool
	baseTransport  *nethttp.Transport

	mu        sync.Mutex
	nextRID   uint32
	resources map[ridKey]*resource
}

// ridKey scopes a resource id to the webview that created it, like the
// per-webview ResourceTable upstream: another window cannot use the rid.
type ridKey struct {
	webview string
	rid     uint32
}

// webviewLabel is the verified label of the calling webview.
func webviewLabel(ctx context.Context) string {
	if l := ipc.NativeWindowLabelFromContext(ctx); l != "" {
		return l
	}
	return ipc.WindowLabelFromContext(ctx)
}

// New creates the http plugin.
func New(opts ...Option) *Plugin {
	p := &Plugin{resources: map[ridKey]*resource{}}
	for _, o := range opts {
		if o != nil {
			o(p)
		}
	}
	if p.baseTransport == nil {
		p.baseTransport = nethttp.DefaultTransport.(*nethttp.Transport)
	}
	return p
}

// Name returns "http".
func (p *Plugin) Name() string { return PluginName }

// Register binds the plugin:http|* commands on app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.registerOn(app)
	// Gouri runtimes report page loads and destroyed windows, so rids follow
	// the webview lifecycle like upstream's per-webview resource table.
	if reg, ok := app.(ipc.WebviewResetRegistrar); ok {
		reg.AddWebviewResetListener(p.CloseWebview)
	}
	return nil
}

// RegisterOnRouter binds the plugin:http|* commands on r. A router has no
// webview lifecycle: call HandlePageLoad from the app's OnPageLoad and
// CloseWebview when a window closes, or rids outlive their page.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.registerOn(r)
	return nil
}

func (p *Plugin) registerOn(b plugin.CommandBinder) {
	b.Bind(CmdFetch, p.handleFetch)
	b.Bind(CmdFetchSend, p.handleFetchSend)
	b.Bind(CmdFetchReadBody, p.handleFetchReadBody)
	b.Bind(CmdFetchCancel, p.handleFetchCancel)
	b.Bind(CmdFetchCancelBody, p.handleFetchCancelBody)
}

// resource is a request until fetch_send completes, then its response; the
// response reuses the request's rid like upstream.
type resource struct {
	mu       sync.Mutex
	method   string
	pending  func(context.Context) (*nethttp.Response, error)
	cancel   context.CancelFunc
	ctx      context.Context
	sent     bool
	response *nethttp.Response
	closed   bool
}

func (r *resource) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = true
	r.pending = nil
	r.cancel()
	if r.response != nil {
		_ = r.response.Body.Close()
	}
}

func (p *Plugin) add(ctx context.Context, r *resource) uint32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextRID++
	p.resources[ridKey{webviewLabel(ctx), p.nextRID}] = r
	return p.nextRID
}

func (p *Plugin) get(ctx context.Context, rid uint32) (*resource, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.resources[ridKey{webviewLabel(ctx), rid}]
	if r == nil {
		return nil, fmt.Errorf("resource id %d is invalid", rid)
	}
	return r, nil
}

func (p *Plugin) remove(ctx context.Context, rid uint32, r *resource) {
	k := ridKey{webviewLabel(ctx), rid}
	p.mu.Lock()
	if p.resources[k] == r {
		delete(p.resources, k)
	}
	p.mu.Unlock()
	r.close()
}

// CloseWebview cancels and drops every request and response of the webview
// label. Upstream clears a webview's resource table when it navigates or is
// destroyed. Register(app) on a Gouri runtime calls it for both; with
// RegisterOnRouter the host must call it (and HandlePageLoad) itself.
func (p *Plugin) CloseWebview(label string) {
	var closing []*resource
	p.mu.Lock()
	for k, r := range p.resources {
		if k.webview == label {
			closing = append(closing, r)
			delete(p.resources, k)
		}
	}
	p.mu.Unlock()
	for _, r := range closing {
		r.close()
	}
}

// HandlePageLoad is a core.PageLoadHandler: when a webview starts loading a
// page, the rids of the previous page stop being valid. Chain it into
// core.WindowOptions.OnPageLoad.
func (p *Plugin) HandlePageLoad(ev core.PageLoadEvent) {
	if ev.Event == core.PageLoadStarted {
		p.CloseWebview(ev.WindowLabel)
	}
}

// ClientConfig is the client-config header of plugin:http|fetch.
type ClientConfig struct {
	Method          string      `json:"method"`
	URL             string      `json:"url"`
	Headers         [][2]string `json:"headers"`
	ConnectTimeout  *uint64     `json:"connectTimeout"`
	MaxRedirections *int        `json:"maxRedirections"`
	Proxy           *Proxy      `json:"proxy"`
	Danger          *struct {
		AcceptInvalidCerts     bool `json:"acceptInvalidCerts"`
		AcceptInvalidHostnames bool `json:"acceptInvalidHostnames"`
	} `json:"danger"`
}

// Proxy mirrors the upstream proxy client option.
type Proxy struct {
	All   *ProxyEntry `json:"all"`
	HTTP  *ProxyEntry `json:"http"`
	HTTPS *ProxyEntry `json:"https"`
}

// ProxyEntry is a proxy URL string or a ProxyConfig object.
type ProxyEntry struct {
	URL       string `json:"url"`
	BasicAuth *struct {
		Username string `json:"username"`
		Password string `json:"password"`
	} `json:"basicAuth"`
	NoProxy string `json:"noProxy"`
}

// UnmarshalJSON accepts a string or an object, like upstream UrlOrConfig.
func (e *ProxyEntry) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		e.URL = s
		return nil
	}
	type raw ProxyEntry
	return json.Unmarshal(b, (*raw)(e))
}

func readClientConfig(ctx context.Context) (*ClientConfig, error) {
	h, ok := ipc.HeaderFromContext(ctx, clientConfigHeader)
	if !ok {
		return nil, errors.New("missing client-config header")
	}
	decoded, err := url.PathUnescape(h)
	if err != nil {
		decoded = h
	}
	var cfg ClientConfig
	if err := json.Unmarshal([]byte(decoded), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func requestBody(raw json.RawMessage) ([]byte, error) {
	if b, ok := ipc.DecodeRawBody(raw); ok {
		return b, nil
	}
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) || bytes.Equal(t, []byte("{}")) {
		return nil, nil
	}
	var arr []byte
	var nums []int
	if err := json.Unmarshal(t, &nums); err != nil {
		return nil, fmt.Errorf("%s: fetch body must be raw bytes: %v", plugin.ErrCodeInvalidArgs, err)
	}
	for _, n := range nums {
		if n < 0 || n > 255 {
			return nil, fmt.Errorf("%s: fetch body byte %d out of range", plugin.ErrCodeInvalidArgs, n)
		}
		arr = append(arr, byte(n))
	}
	return arr, nil
}

// scope is the merged allow/deny URL patterns of one call.
type scope struct {
	allow, deny []*urlpattern.Pattern
}

func (s *scope) allowed(u *url.URL) bool {
	for _, d := range s.deny {
		if d.Match(u) {
			return false
		}
	}
	for _, a := range s.allow {
		if a.Match(u) {
			return true
		}
	}
	return false
}

func parseEntries(raw []json.RawMessage) ([]*urlpattern.Pattern, error) {
	out := make([]*urlpattern.Pattern, 0, len(raw))
	for _, r := range raw {
		var s string
		if err := json.Unmarshal(r, &s); err != nil {
			var obj struct {
				URL *string `json:"url"`
			}
			if err := json.Unmarshal(r, &obj); err != nil || obj.URL == nil {
				return nil, fmt.Errorf("invalid http scope entry %s: expected a URL string or {\"url\": ...}", r)
			}
			s = *obj.URL
		}
		pat, err := urlpattern.ParseScopeEntry(s)
		if err != nil {
			return nil, fmt.Errorf("`%s` is not a valid URL pattern: %v", s, err)
		}
		out = append(out, pat)
	}
	return out, nil
}

func (p *Plugin) scopeFor(ctx context.Context) (*scope, error) {
	var allowRaw, denyRaw []json.RawMessage
	if cs, ok := ipc.CommandScopeFromContext(ctx); ok {
		allowRaw, denyRaw = cs.Allow, cs.Deny
	} else {
		for _, a := range p.defaultAllow {
			b, _ := json.Marshal(a)
			allowRaw = append(allowRaw, b)
		}
		for _, d := range p.defaultDeny {
			b, _ := json.Marshal(d)
			denyRaw = append(denyRaw, b)
		}
	}
	allow, err := parseEntries(allowRaw)
	if err != nil {
		return nil, err
	}
	deny, err := parseEntries(denyRaw)
	if err != nil {
		return nil, err
	}
	return &scope{allow: allow, deny: deny}, nil
}

type urlNotAllowedError struct{ u *url.URL }

func (e *urlNotAllowedError) Error() string {
	return fmt.Sprintf(errURLNotAllowedPattern, e.u.String())
}

func (p *Plugin) handleFetch(ctx context.Context, raw json.RawMessage) (any, error) {
	cfg, err := readClientConfig(ctx)
	if err != nil {
		return nil, err
	}
	body, err := requestBody(raw)
	if err != nil {
		return nil, err
	}
	method := cfg.Method
	if method == "" || !validToken(method) {
		return nil, fmt.Errorf("invalid HTTP method %q", method)
	}
	parsed, err := url.Parse(cfg.URL)
	if err != nil || !parsed.IsAbs() {
		return nil, fmt.Errorf("relative URL without a base: %q", cfg.URL)
	}
	headers := nethttp.Header{}
	for _, kv := range cfg.Headers {
		name := kv[0]
		if !validToken(name) {
			return nil, fmt.Errorf("invalid HTTP header name %q", name)
		}
		if !p.unsafeHeaders && isUnsafeHeader(name) {
			continue
		}
		v, err := byteStringToHeaderValue(kv[1])
		if err != nil {
			return nil, err
		}
		headers.Add(name, v)
	}

	var run func(context.Context) (*nethttp.Response, error)
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		u, err := urlpattern.CanonicalURL(cfg.URL)
		if err != nil {
			return nil, err
		}
		sc, err := p.scopeFor(ctx)
		if err != nil {
			return nil, err
		}
		if !sc.allowed(u) {
			return nil, &urlNotAllowedError{u}
		}
		if cfg.Danger != nil && !p.dangerous {
			return nil, errors.New(errDangerousNotEnabled)
		}
		client, err := p.client(cfg, sc)
		if err != nil {
			return nil, err
		}
		if len(body) == 0 && (method == nethttp.MethodPost || method == nethttp.MethodPut) {
			headers.Set("Content-Length", "0")
		}
		if headers.Get("Range") != "" {
			headers.Add("Accept-Encoding", "identity")
		}
		if headers.Get("User-Agent") == "" {
			headers.Set("User-Agent", UserAgent)
		}
		if !p.unsafeHeaders || headers.Get("Origin") == "" {
			if origin := ipc.OriginFromContext(ctx); origin != "" {
				headers.Add("Origin", origin)
			}
		}
		if p.unsafeHeaders {
			if vs, ok := headers["Origin"]; ok && len(vs) == 1 && vs[0] == "" {
				headers.Del("Origin")
			}
		}
		run = func(rctx context.Context) (*nethttp.Response, error) {
			var rb io.Reader = nethttp.NoBody
			if len(body) > 0 {
				rb = bytes.NewReader(body)
			}
			req, err := nethttp.NewRequestWithContext(rctx, method, u.String(), rb)
			if err != nil {
				return nil, err
			}
			// Request exactly the URL the scope matched.
			cu := *u
			req.URL, req.Host = &cu, cu.Host
			for k, vs := range headers {
				if strings.EqualFold(k, "Content-Length") {
					continue
				}
				req.Header[k] = vs
			}
			if len(body) > 0 {
				req.ContentLength = int64(len(body))
			}
			resp, err := client.Do(req)
			if err != nil {
				var na *urlNotAllowedError
				if errors.As(err, &na) {
					return nil, na
				}
				if rctx.Err() != nil {
					return nil, errors.New(errRequestCanceled)
				}
				return nil, err
			}
			return resp, nil
		}
	case "data":
		data, mediaType, err := decodeDataURL(cfg.URL)
		if err != nil {
			return nil, err
		}
		run = func(context.Context) (*nethttp.Response, error) {
			return &nethttp.Response{
				StatusCode: nethttp.StatusOK,
				Header:     nethttp.Header{"Content-Type": {mediaType}},
				Body:       io.NopCloser(bytes.NewReader(data)),
				Request:    &nethttp.Request{URL: parsed},
			}, nil
		}
	default:
		return nil, fmt.Errorf("scheme %s not supported", parsed.Scheme)
	}

	rctx, cancel := context.WithCancel(context.Background())
	rid := p.add(ctx, &resource{method: method, pending: run, ctx: rctx, cancel: cancel})
	return rid, nil
}

func (p *Plugin) client(cfg *ClientConfig, sc *scope) (*nethttp.Client, error) {
	tr := p.baseTransport.Clone()
	if cfg.ConnectTimeout != nil {
		d := &net.Dialer{Timeout: time.Duration(*cfg.ConnectTimeout) * time.Millisecond, KeepAlive: 30 * time.Second}
		tr.DialContext = d.DialContext
	}
	if cfg.Danger != nil && (cfg.Danger.AcceptInvalidCerts || cfg.Danger.AcceptInvalidHostnames) {
		tlsCfg := tr.TLSClientConfig
		if tlsCfg == nil {
			tlsCfg = newTLSConfig()
		} else {
			tlsCfg = tlsCfg.Clone()
		}
		tlsCfg.InsecureSkipVerify = true
		tr.TLSClientConfig = tlsCfg
	}
	if cfg.Proxy != nil {
		fn, err := proxyFunc(cfg.Proxy)
		if err != nil {
			return nil, err
		}
		tr.Proxy = fn
	}
	maxRedir := defaultMaxRedirections
	if cfg.MaxRedirections != nil {
		maxRedir = *cfg.MaxRedirections
	}
	checkScope := p.scopeRedirects
	return &nethttp.Client{
		Transport: tr,
		CheckRedirect: func(req *nethttp.Request, via []*nethttp.Request) error {
			if maxRedir == 0 {
				return nethttp.ErrUseLastResponse
			}
			if len(via) > maxRedir {
				return errors.New("too many redirects")
			}
			// Each hop is requested at its canonical URL, the one the scope
			// check sees, so a host such as 0x7f.1 cannot pass a deny on
			// 127.0.0.1 and then be dialled as written.
			u, err := urlpattern.CanonicalURL(req.URL.String())
			if err != nil {
				if checkScope {
					return &urlNotAllowedError{req.URL}
				}
				return err
			}
			if checkScope && !sc.allowed(u) {
				return &urlNotAllowedError{u}
			}
			req.URL = u
			req.Host = ""
			return nil
		},
	}, nil
}

func (p *Plugin) handleFetchSend(ctx context.Context, raw json.RawMessage) (any, error) {
	rid, err := ridArg(raw)
	if err != nil {
		return nil, err
	}
	r, err := p.get(ctx, rid)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	run := r.pending
	r.pending = nil
	rctx := r.ctx
	r.mu.Unlock()
	if run == nil {
		return nil, errors.New(errRequestCanceled)
	}
	resp, err := run(rctx)
	if err == nil && rctx.Err() != nil {
		_ = resp.Body.Close()
		err = errors.New(errRequestCanceled)
	}
	if err != nil {
		p.remove(ctx, rid, r)
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 599 {
		_ = resp.Body.Close()
		p.remove(ctx, rid, r)
		return nil, fmt.Errorf("response status %d is not supported by the Fetch API", resp.StatusCode)
	}
	headers := make([][2]string, 0, len(resp.Header))
	for k, vs := range resp.Header {
		for _, v := range vs {
			headers = append(headers, [2]string{strings.ToLower(k), headerValueToByteString(v)})
		}
	}
	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	out := map[string]any{
		"status":     resp.StatusCode,
		"statusText": nethttp.StatusText(resp.StatusCode),
		"headers":    headers,
		"url":        finalURL,
		"rid":        rid,
	}
	if r.method == nethttp.MethodHead || resp.StatusCode == 204 || resp.StatusCode == 205 || resp.StatusCode == 304 {
		_ = resp.Body.Close()
		p.remove(ctx, rid, r)
		return out, nil
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		_ = resp.Body.Close()
		return nil, errors.New(errRequestCanceled)
	}
	r.response = resp
	r.sent = true
	r.mu.Unlock()
	return out, nil
}

func (p *Plugin) handleFetchReadBody(ctx context.Context, raw json.RawMessage) (any, error) {
	rid, err := ridArg(raw)
	if err != nil {
		return nil, err
	}
	r, err := p.get(ctx, rid)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	resp := r.response
	r.mu.Unlock()
	if resp == nil {
		return nil, fmt.Errorf("resource id %d is invalid", rid)
	}
	buf := make([]byte, readChunkSize+1)
	n, rerr := resp.Body.Read(buf[:readChunkSize])
	for n == 0 && rerr == nil {
		n, rerr = resp.Body.Read(buf[:readChunkSize])
	}
	if n > 0 {
		// A trailing 0 marks a chunk (the guest-js strips it). A read error
		// that came with data is reported by the next read.
		buf[n] = 0
		return ipc.BinaryResponse(buf[:n+1]), nil
	}
	p.remove(ctx, rid, r)
	if rerr == io.EOF {
		// A single 1 byte marks the end of the body.
		return ipc.BinaryResponse([]byte{1}), nil
	}
	if r.ctx.Err() != nil {
		return nil, errors.New(errRequestCanceled)
	}
	return nil, rerr
}

func (p *Plugin) handleFetchCancel(ctx context.Context, raw json.RawMessage) (any, error) {
	rid, err := ridArg(raw)
	if err != nil {
		return nil, err
	}
	r, err := p.get(ctx, rid)
	if err != nil {
		return nil, err
	}
	p.remove(ctx, rid, r)
	return nil, nil
}

func (p *Plugin) handleFetchCancelBody(ctx context.Context, raw json.RawMessage) (any, error) {
	rid, err := ridArg(raw)
	if err != nil {
		return nil, err
	}
	r, err := p.get(ctx, rid)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	isResponse := r.response != nil
	r.mu.Unlock()
	if !isResponse {
		return nil, fmt.Errorf("resource id %d is invalid", rid)
	}
	p.remove(ctx, rid, r)
	return nil, nil
}

func ridArg(raw json.RawMessage) (uint32, error) {
	var a struct {
		RID *uint32 `json:"rid"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return 0, fmt.Errorf("%s: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if a.RID == nil {
		return 0, fmt.Errorf("%s: missing required key rid", plugin.ErrCodeInvalidArgs)
	}
	return *a.RID, nil
}

// isUnsafeHeader is the forbidden request header list of the Fetch spec.
func isUnsafeHeader(name string) bool {
	switch strings.ToLower(name) {
	case "accept-charset", "accept-encoding", "access-control-request-headers", "access-control-request-method",
		"connection", "content-length", "cookie", "date", "dnt", "expect", "host", "origin", "referer",
		"set-cookie", "te", "trailer", "transfer-encoding", "upgrade", "via":
		return true
	}
	l := strings.ToLower(name)
	return strings.HasPrefix(l, "proxy-") || strings.HasPrefix(l, "sec-")
}

// byteStringToHeaderValue sends a JS ByteString (one byte per char) as raw
// bytes; values with chars above U+00FF are sent as UTF-8.
func byteStringToHeaderValue(v string) (string, error) {
	out := make([]byte, 0, len(v))
	byteString := true
	for _, r := range v {
		if r > 0xff {
			byteString = false
			break
		}
		out = append(out, byte(r))
	}
	if !byteString {
		out = []byte(v)
	}
	for _, b := range out {
		if (b < 0x20 && b != '\t') || b == 0x7f {
			return "", fmt.Errorf("failed to parse header value")
		}
	}
	return string(out), nil
}

// headerValueToByteString decodes header bytes as ISO-8859-1 so they survive
// as a ByteString for new Headers() in the webview.
func headerValueToByteString(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		b.WriteRune(rune(v[i]))
	}
	return b.String()
}

func validToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= 0x20 || c >= 0x7f || strings.IndexByte("\"(),/:;<=>?@[\\]{}", c) >= 0 {
			return false
		}
	}
	return true
}

func decodeDataURL(raw string) ([]byte, string, error) {
	rest := raw[strings.IndexByte(raw, ':')+1:]
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		rest = rest[:i]
	}
	meta, data, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, "", errors.New("failed to process data url")
	}
	meta = strings.TrimSpace(meta)
	isBase64 := false
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		isBase64 = true
		meta = strings.TrimSpace(meta[:len(meta)-len(";base64")])
	}
	mediaType := "text/plain;charset=US-ASCII"
	if meta != "" {
		if mt, params, err := mime.ParseMediaType(meta); err == nil {
			mediaType = mime.FormatMediaType(mt, params)
		} else if strings.HasPrefix(meta, ";") {
			if _, params, err := mime.ParseMediaType("text/plain" + meta); err == nil {
				mediaType = mime.FormatMediaType("text/plain", params)
			}
		}
	}
	decoded, err := url.PathUnescape(data)
	if err != nil {
		return nil, "", errors.New("failed to decode data url into bytes")
	}
	if !isBase64 {
		return []byte(decoded), mediaType, nil
	}
	clean := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			return -1
		}
		return r
	}, decoded)
	clean = strings.TrimRight(clean, "=")
	b, err := base64.RawStdEncoding.DecodeString(clean)
	if err != nil {
		return nil, "", errors.New("failed to decode data url into bytes")
	}
	return b, mediaType, nil
}
