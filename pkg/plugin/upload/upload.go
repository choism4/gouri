// Package upload implements a file transfer plugin compatible with
// @tauri-apps/plugin-upload (tauri-plugin-upload): upload sends a file from
// disk as an HTTP request body and download writes a response body to disk,
// both reporting progress through an IPC Channel.
package upload

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	nethttp "net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/httpsecret"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

const (
	// PluginName is the upstream plugin identifier.
	PluginName = "upload"

	CmdUpload   = "plugin:upload|upload"
	CmdDownload = "plugin:upload|download"

	// statsGranularity is upstream TransferStats::default (500 ms).
	statsGranularity = 500 * time.Millisecond
)

// ProgressPayload is the upstream progress message.
type ProgressPayload struct {
	Progress      uint64 `json:"progress"`
	ProgressTotal uint64 `json:"progressTotal"`
	Total         uint64 `json:"total"`
	TransferSpeed uint64 `json:"transferSpeed"`
}

// ChannelSenderResolver returns the sender that evaluates channel messages in
// the window that invoked the command.
type ChannelSenderResolver func(ctx context.Context) ipc.ChannelSender

// Option configures a Plugin.
type Option func(*Plugin)

// WithChannelSenderResolver sets how commands reach the calling window.
func WithChannelSenderResolver(r ChannelSenderResolver) Option {
	return func(p *Plugin) { p.resolve = r }
}

// WithWindowEval resolves the calling window by its label (from the IPC
// context) and evaluates progress messages there.
func WithWindowEval(eval func(label, js string) error) Option {
	return func(p *Plugin) {
		if eval == nil {
			return
		}
		p.resolve = func(ctx context.Context) ipc.ChannelSender {
			label := ipc.NativeWindowLabelFromContext(ctx)
			if label == "" {
				label = ipc.WindowLabelFromContext(ctx)
			}
			return ipc.ChannelSenderFunc(func(js string) error { return eval(label, js) })
		}
	}
}

// WithHTTPClient sets the client used for transfers. The default is a client
// with no timeout that follows up to 10 redirects and leaves bodies
// undecoded, like reqwest::Client::new without the gzip feature.
func WithHTTPClient(c *nethttp.Client) Option {
	return func(p *Plugin) {
		if c != nil {
			p.client = c
		}
	}
}

// Plugin is the upload plugin.
type Plugin struct {
	resolve ChannelSenderResolver
	client  *nethttp.Client
	now     func() time.Time
}

// New creates the upload plugin.
func New(opts ...Option) *Plugin {
	tr := nethttp.DefaultTransport.(*nethttp.Transport).Clone()
	// Upstream builds reqwest without gzip: no Accept-Encoding is added and
	// download writes the body bytes exactly as sent.
	tr.DisableCompression = true
	p := &Plugin{client: &nethttp.Client{Transport: tr}, now: time.Now}
	for _, o := range opts {
		if o != nil {
			o(p)
		}
	}
	return p
}

// Name returns "upload".
func (p *Plugin) Name() string { return PluginName }

// Register binds the plugin:upload|* commands on app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.registerOn(app)
	return nil
}

// RegisterOnRouter binds the plugin:upload|* commands on r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.registerOn(r)
	return nil
}

func (p *Plugin) registerOn(b plugin.CommandBinder) {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdUpload, p.handleUpload)
	b.Bind(CmdDownload, p.handleDownload)
}

// httpError is upstream Error::HttpErrorCode.
func httpError(resp *nethttp.Response) error {
	body, _ := io.ReadAll(resp.Body)
	return fmt.Errorf("request failed with status code %d: %s", resp.StatusCode, body)
}

func success(code int) bool { return code >= 200 && code < 300 }

// progress mirrors upstream TransferStats plus the channel it reports to.
type progress struct {
	mu    sync.Mutex
	ch    *ipc.Channel[ProgressPayload]
	now   func() time.Time
	total uint64

	accumulatedLen  uint64
	accumulatedTime int64 // milliseconds
	speed           uint64
	transferred     uint64
	start           time.Time
}

func newProgress(ch *ipc.Channel[ProgressPayload], now func() time.Time, total uint64) *progress {
	return &progress{ch: ch, now: now, total: total, start: now()}
}

// record is TransferStats::record_chunk_transfer followed by a channel send.
// Send errors are ignored, as upstream does.
func (s *progress) record(n int) {
	s.mu.Lock()
	t := s.now()
	took := t.Sub(s.start).Milliseconds()
	s.accumulatedLen += uint64(n)
	s.transferred += uint64(n)
	s.accumulatedTime += took
	if s.accumulatedTime >= statsGranularity.Milliseconds() {
		// Same integer arithmetic as upstream: len / ms * 1024.
		s.speed = s.accumulatedLen / uint64(s.accumulatedTime) * 1024
		s.accumulatedLen = 0
		s.accumulatedTime = 0
	}
	s.start = t
	msg := ProgressPayload{Progress: uint64(n), ProgressTotal: s.transferred, Total: s.total, TransferSpeed: s.speed}
	s.mu.Unlock()
	if s.ch != nil {
		_ = s.ch.Send(msg)
	}
}

type progressReader struct {
	r io.Reader
	s *progress
}

func (pr *progressReader) Read(b []byte) (int, error) {
	n, err := pr.r.Read(b)
	if n > 0 {
		pr.s.record(n)
	}
	return n, err
}

type transferArgs struct {
	URL        *string                       `json:"url"`
	FilePath   *string                       `json:"filePath"`
	Headers    map[string]string             `json:"headers"`
	Method     *string                       `json:"method"`
	Body       *string                       `json:"body"`
	OnProgress *ipc.Channel[ProgressPayload] `json:"onProgress"`
}

func (p *Plugin) parseArgs(ctx context.Context, raw json.RawMessage) (*transferArgs, error) {
	var a transferArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("%s: %v", plugin.ErrCodeInvalidArgs, err)
	}
	for key, v := range map[string]bool{"url": a.URL != nil, "filePath": a.FilePath != nil, "onProgress": a.OnProgress != nil} {
		if !v {
			return nil, fmt.Errorf("%s: missing required key %s", plugin.ErrCodeInvalidArgs, key)
		}
	}
	if !hasKey(raw, "headers") {
		return nil, fmt.Errorf("%s: missing required key headers", plugin.ErrCodeInvalidArgs)
	}
	// Progress is best effort upstream (send errors are ignored), so a host
	// without a channel sender still transfers.
	var sender ipc.ChannelSender
	if p.resolve != nil {
		sender = p.resolve(ctx)
	}
	if sender != nil {
		a.OnProgress.Bind(sender)
	} else {
		a.OnProgress = nil
	}
	return &a, nil
}

func hasKey(raw json.RawMessage, key string) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	_, ok := m[key]
	return ok
}

// finish ends the progress channel, as dropping the Rust Channel does.
func finish(ch *ipc.Channel[ProgressPayload]) {
	if ch != nil {
		_ = ch.Close()
	}
}

// setHeaders appends like reqwest RequestBuilder::header.
func setHeaders(req *nethttp.Request, headers map[string]string) {
	for k, v := range headers {
		req.Header.Add(k, v)
	}
}

func (p *Plugin) handleUpload(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := p.parseArgs(ctx, raw)
	if err != nil {
		return nil, err
	}
	defer finish(a.OnProgress)

	method := nethttp.MethodPost
	if a.Method != nil {
		switch *a.Method {
		case "POST", "PUT", "PATCH":
			method = *a.Method
		default:
			return nil, fmt.Errorf("%s: unknown variant `%s`, expected one of `POST`, `PUT`, `PATCH`", plugin.ErrCodeInvalidArgs, *a.Method)
		}
	}

	f, err := os.Open(*a.FilePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("%s is a directory", *a.FilePath)
	}
	size := uint64(fi.Size())

	stats := newProgress(a.OnProgress, p.now, size)
	req, err := nethttp.NewRequestWithContext(ctx, method, *a.URL, io.NopCloser(&progressReader{r: f, s: stats}))
	if err != nil {
		return nil, httpsecret.Error(err)
	}
	setHeaders(req, a.Headers)
	req.ContentLength = fi.Size()
	if fi.Size() == 0 {
		req.Body = nethttp.NoBody
	}
	resp, err := httpsecret.Client(p.client).Do(req)
	if err != nil {
		return nil, httpsecret.Error(err)
	}
	defer resp.Body.Close()
	if !success(resp.StatusCode) {
		return nil, httpError(resp)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return decodeText(resp, body), nil
}

// decodeText is reqwest Response::text: the charset of Content-Type decides
// the encoding (UTF-8 by default) and invalid sequences become U+FFFD.
func decodeText(resp *nethttp.Response, body []byte) string {
	charset := ""
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		for _, part := range strings.Split(ct, ";")[1:] {
			k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "charset") {
				charset = strings.ToLower(strings.Trim(strings.TrimSpace(v), `"`))
			}
		}
	}
	switch charset {
	case "iso-8859-1", "latin1", "us-ascii", "ascii":
		// encoding_rs maps these labels to windows-1252; the Latin-1 range is
		// what servers send in practice.
		r := make([]rune, len(body))
		for i, b := range body {
			r[i] = rune(b)
		}
		return string(r)
	}
	return strings.ToValidUTF8(string(body), "�")
}

func (p *Plugin) handleDownload(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := p.parseArgs(ctx, raw)
	if err != nil {
		return nil, err
	}
	defer finish(a.OnProgress)

	method := nethttp.MethodGet
	var body io.Reader
	if a.Body != nil {
		method = nethttp.MethodPost
		body = strings.NewReader(*a.Body)
	}
	req, err := nethttp.NewRequestWithContext(ctx, method, *a.URL, body)
	if err != nil {
		return nil, httpsecret.Error(err)
	}
	setHeaders(req, a.Headers)
	resp, err := httpsecret.Client(p.client).Do(req)
	if err != nil {
		return nil, httpsecret.Error(err)
	}
	defer resp.Body.Close()
	if !success(resp.StatusCode) {
		return nil, httpError(resp)
	}
	// Content-Length, or 0 when absent or when the body was decompressed.
	var total uint64
	if resp.ContentLength > 0 && !resp.Uncompressed {
		total = uint64(resp.ContentLength)
	}

	out, err := os.Create(*a.FilePath)
	if err != nil {
		return nil, err
	}
	stats := newProgress(a.OnProgress, p.now, total)
	buf := make([]byte, 32*1024)
	var werr error
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr = out.Write(buf[:n]); werr != nil {
				break
			}
			stats.record(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			werr = rerr
			break
		}
	}
	if cerr := out.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, werr
	}
	return nil, nil
}
