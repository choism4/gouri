// Package websocket implements a WebSocket client plugin compatible with
// @tauri-apps/plugin-websocket (tauri-plugin-websocket): the connection runs
// in Go and messages reach the webview through an IPC Channel.
package websocket

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/internal/urlpattern"
)

const (
	// PluginName is the upstream plugin identifier.
	PluginName = "websocket"

	CmdConnect = "plugin:websocket|connect"
	CmdSend    = "plugin:websocket|send"

	connectTimeout = 30 * time.Second
)

// ChannelSenderResolver returns the sender that evaluates channel messages in
// the window that invoked connect.
type ChannelSenderResolver func(ctx context.Context) ipc.ChannelSender

// Option configures a Plugin.
type Option func(*Plugin)

// WithChannelSenderResolver sets how connect reaches the calling window.
func WithChannelSenderResolver(r ChannelSenderResolver) Option {
	return func(p *Plugin) { p.resolve = r }
}

// WithWindowEval resolves the calling window by its label (from the IPC
// context) and evaluates channel messages there.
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

// WithTLSConfig sets the TLS configuration of wss:// connections (upstream
// Builder::tls_connector).
func WithTLSConfig(c *tls.Config) Option {
	return func(p *Plugin) { p.tlsConfig = c }
}

// Plugin is the websocket plugin.
type Plugin struct {
	resolve   ChannelSenderResolver
	tlsConfig *tls.Config

	mu    sync.Mutex
	conns map[uint32]*conn
}

// New creates the websocket plugin.
func New(opts ...Option) *Plugin {
	p := &Plugin{conns: map[uint32]*conn{}}
	for _, o := range opts {
		if o != nil {
			o(p)
		}
	}
	return p
}

// Name returns "websocket".
func (p *Plugin) Name() string { return PluginName }

// Register binds the plugin:websocket|* commands on app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.registerOn(app)
	return nil
}

// RegisterOnRouter binds the plugin:websocket|* commands on r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.registerOn(r)
	return nil
}

func (p *Plugin) registerOn(b plugin.CommandBinder) {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdConnect, p.handleConnect)
	b.Bind(CmdSend, p.handleSend)
}

// sizeLimit is upstream's Max: a number, or "none" (no limit).
type sizeLimit struct {
	set  bool
	none bool
	n    int64
}

func (s *sizeLimit) UnmarshalJSON(b []byte) error {
	s.set = true
	var str string
	if json.Unmarshal(b, &str) == nil {
		if str != "none" {
			return fmt.Errorf("expected a number or \"none\", got %q", str)
		}
		s.none = true
		return nil
	}
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		s.none = true
		return nil
	}
	return json.Unmarshal(b, &s.n)
}

func (s sizeLimit) value(def int64) int64 {
	switch {
	case !s.set:
		return def
	case s.none:
		return 0
	default:
		return s.n
	}
}

// ConnectionConfig mirrors the upstream connect options.
type ConnectionConfig struct {
	ReadBufferSize       *int        `json:"readBufferSize"`
	WriteBufferSize      *int        `json:"writeBufferSize"`
	MaxWriteBufferSize   *int        `json:"maxWriteBufferSize"`
	MaxMessageSize       sizeLimit   `json:"maxMessageSize"`
	MaxFrameSize         sizeLimit   `json:"maxFrameSize"`
	AcceptUnmaskedFrames bool        `json:"acceptUnmaskedFrames"`
	Headers              [][2]string `json:"headers"`
}

// Message is the upstream WebSocketMessage ({type, data}).
type Message struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type closeFrame struct {
	Code   uint16 `json:"code"`
	Reason string `json:"reason"`
}

func bytesJSON(b []byte) json.RawMessage {
	nums := make([]int, len(b))
	for i, v := range b {
		nums[i] = int(v)
	}
	out, _ := json.Marshal(nums)
	return out
}

func (p *Plugin) scopeAllows(ctx context.Context, rawURL string) (*url.URL, error) {
	u, err := urlpattern.CanonicalURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("URL error: %v", err)
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return nil, errors.New("URL error: URL scheme not supported")
	}
	if u.Host == "" {
		return nil, errors.New("URL error: No host name in the URL")
	}
	// Upstream has no URL scope for this plugin. Gouri additionally honours
	// allow/deny URL entries a capability attaches to websocket permissions:
	// deny entries always apply, and allow entries, when present, are the
	// only URLs that may be opened.
	if cs, ok := ipc.CommandScopeFromContext(ctx); ok && !cs.IsEmpty() {
		allow, err := parsePatterns(cs.Allow)
		if err != nil {
			return nil, err
		}
		deny, err := parsePatterns(cs.Deny)
		if err != nil {
			return nil, err
		}
		for _, d := range deny {
			if d.Match(u) {
				return nil, fmt.Errorf("url not allowed on the configured scope: %s", u)
			}
		}
		if len(allow) > 0 {
			ok := false
			for _, a := range allow {
				if a.Match(u) {
					ok = true
					break
				}
			}
			if !ok {
				return nil, fmt.Errorf("url not allowed on the configured scope: %s", u)
			}
		}
	}
	return u, nil
}

func parsePatterns(raw []json.RawMessage) ([]*urlpattern.Pattern, error) {
	var out []*urlpattern.Pattern
	for _, r := range raw {
		var s string
		if json.Unmarshal(r, &s) != nil {
			var obj struct {
				URL *string `json:"url"`
			}
			if json.Unmarshal(r, &obj) != nil || obj.URL == nil {
				return nil, fmt.Errorf("invalid websocket scope entry %s: expected a URL string or {\"url\": ...}", r)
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

func (p *Plugin) handleConnect(ctx context.Context, raw json.RawMessage) (any, error) {
	var a struct {
		URL       *string                       `json:"url"`
		OnMessage *ipc.Channel[json.RawMessage] `json:"onMessage"`
		Config    *ConnectionConfig             `json:"config"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("%s: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if a.URL == nil {
		return nil, fmt.Errorf("%s: missing required key url", plugin.ErrCodeInvalidArgs)
	}
	if a.OnMessage == nil {
		return nil, fmt.Errorf("%s: missing required key onMessage", plugin.ErrCodeInvalidArgs)
	}
	target, err := p.scopeAllows(ctx, *a.URL)
	if err != nil {
		return nil, err
	}
	var sender ipc.ChannelSender
	if p.resolve != nil {
		sender = p.resolve(ctx)
	}
	if sender == nil {
		return nil, fmt.Errorf("%s: websocket plugin has no channel sender (use WithWindowEval or WithChannelSenderResolver)", plugin.ErrCodeUnsupported)
	}
	a.OnMessage.Bind(sender)

	headers := nethttp.Header{}
	lim := limits{maxMessage: defaultMaxMessageSize, maxFrame: defaultMaxFrameSize}
	if c := a.Config; c != nil {
		for _, kv := range c.Headers {
			if !validHeaderName(kv[0]) {
				return nil, errors.New("invalid HTTP header name")
			}
			if !validHeaderValue(kv[1]) {
				return nil, errors.New("failed to parse header value")
			}
			headers.Set(kv[0], kv[1])
		}
		lim.maxMessage = c.MaxMessageSize.value(defaultMaxMessageSize)
		lim.maxFrame = c.MaxFrameSize.value(defaultMaxFrameSize)
	}

	dctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	c, _, err := dial(dctx, target, headers, lim, p.tlsConfig)
	if err != nil {
		return nil, err
	}
	id := p.add(c)
	go p.readLoop(id, c, a.OnMessage)
	return id, nil
}

func (p *Plugin) add(c *conn) uint32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		var b [4]byte
		_, _ = rand.Read(b[:])
		id := binary.LittleEndian.Uint32(b[:])
		if _, used := p.conns[id]; !used {
			p.conns[id] = c
			return id
		}
	}
}

func (p *Plugin) removeConn(id uint32, c *conn) {
	p.mu.Lock()
	if p.conns[id] == c {
		delete(p.conns, id)
	}
	p.mu.Unlock()
}

func (p *Plugin) readLoop(id uint32, c *conn, ch *ipc.Channel[json.RawMessage]) {
	defer func() {
		p.removeConn(id, c)
		_ = c.close()
		_ = ch.Close()
	}()
	for {
		m, err := c.readMessage()
		if err != nil {
			if errors.Is(err, errConnectionClosed) {
				return
			}
			// Upstream sends the error's text as the channel message.
			b, _ := json.Marshal(err.Error())
			_ = ch.Send(b)
			return
		}
		var out Message
		switch m.op {
		case opText:
			out.Type = "Text"
			out.Data, _ = json.Marshal(string(m.data))
		case opBinary:
			out.Type, out.Data = "Binary", bytesJSON(m.data)
		case opPing:
			out.Type, out.Data = "Ping", bytesJSON(m.data)
		case opPong:
			out.Type, out.Data = "Pong", bytesJSON(m.data)
		case opClose:
			p.removeConn(id, c)
			out.Type = "Close"
			if len(m.data) >= 2 {
				out.Data, _ = json.Marshal(closeFrame{Code: binary.BigEndian.Uint16(m.data), Reason: string(m.data[2:])})
			} else {
				out.Data = json.RawMessage("null")
			}
		}
		b, _ := json.Marshal(out)
		_ = ch.Send(b)
	}
}

func (p *Plugin) handleSend(_ context.Context, raw json.RawMessage) (any, error) {
	var a struct {
		ID      *uint32  `json:"id"`
		Message *Message `json:"message"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("%s: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if a.ID == nil || a.Message == nil {
		return nil, fmt.Errorf("%s: missing required key id or message", plugin.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	c := p.conns[*a.ID]
	p.mu.Unlock()
	if c == nil {
		return nil, fmt.Errorf("connection not found for the given id: %d", *a.ID)
	}
	op, payload, err := encodeMessage(a.Message)
	if err != nil {
		return nil, err
	}
	return nil, c.writeFrame(op, payload)
}

func encodeMessage(m *Message) (byte, []byte, error) {
	bytesArg := func() ([]byte, error) {
		var nums []int
		if err := json.Unmarshal(m.Data, &nums); err != nil {
			return nil, fmt.Errorf("%s: %s data must be an array of bytes", plugin.ErrCodeInvalidArgs, m.Type)
		}
		out := make([]byte, len(nums))
		for i, n := range nums {
			if n < 0 || n > 255 {
				return nil, fmt.Errorf("%s: byte %d out of range", plugin.ErrCodeInvalidArgs, n)
			}
			out[i] = byte(n)
		}
		return out, nil
	}
	switch m.Type {
	case "Text":
		var s string
		if err := json.Unmarshal(m.Data, &s); err != nil {
			return 0, nil, fmt.Errorf("%s: Text data must be a string", plugin.ErrCodeInvalidArgs)
		}
		return opText, []byte(s), nil
	case "Binary", "Ping", "Pong":
		b, err := bytesArg()
		if err != nil {
			return 0, nil, err
		}
		op := map[string]byte{"Binary": opBinary, "Ping": opPing, "Pong": opPong}[m.Type]
		if op != opBinary && len(b) > 125 {
			return 0, nil, errors.New("WebSocket protocol error: Control frame too big (payload must be 125 bytes or less)")
		}
		return op, b, nil
	case "Close":
		if len(m.Data) == 0 || bytes.Equal(bytes.TrimSpace(m.Data), []byte("null")) {
			return opClose, nil, nil
		}
		var cf closeFrame
		if err := json.Unmarshal(m.Data, &cf); err != nil {
			return 0, nil, fmt.Errorf("%s: Close data must be {code, reason} or null", plugin.ErrCodeInvalidArgs)
		}
		if len(cf.Reason) > 123 {
			return 0, nil, errors.New("WebSocket protocol error: Control frame too big (payload must be 125 bytes or less)")
		}
		return opClose, closePayload(cf.Code, cf.Reason), nil
	}
	return 0, nil, fmt.Errorf("%s: unknown variant `%s`, expected one of `Text`, `Binary`, `Ping`, `Pong`, `Close`", plugin.ErrCodeInvalidArgs, m.Type)
}

func validHeaderName(s string) bool {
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

func validHeaderValue(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 0x20 && c != '\t') || c >= 0x7f {
			return false
		}
	}
	return true
}
