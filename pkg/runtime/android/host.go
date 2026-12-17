package android

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// Origin is the origin the Kotlin host serves frontend assets from. It is
// already in pkg/ipc's local-origin list, so IPC policy treats it like the
// desktop gouri://localhost origin.
const Origin = "https://gouri.localhost"

// Wire protocol between the Kotlin host and this Go core process:
// newline-delimited JSON on stdin (host -> core) and stdout (core -> host).
// One JSON object per line; the bridge payload is carried verbatim so
// pkg/ipc/bridge.js needs no Android-specific changes.
//
// Host -> core:
//
//	{"type":"invoke","payload":{...bridge.js message...}}
//	{"type":"lifecycle","event":"pause"|"resume"|"destroy"}
//	{"type":"ping"}
//
// Core -> host:
//
//	{"type":"ready","initScripts":[...]}   sent once, before reading input
//	{"type":"eval","js":"..."}             evaluate in the WebView
//	{"type":"window","action":"setTitle","title":"..."}
//	{"type":"window","action":"loadUrl","url":"..."}
//	{"type":"window","action":"close"}
//	{"type":"pong"}
type inbound struct {
	Type    string          `json:"type"`
	Event   string          `json:"event,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type outbound struct {
	Type        string   `json:"type"`
	JS          string   `json:"js,omitempty"`
	Action      string   `json:"action,omitempty"`
	Title       string   `json:"title,omitempty"`
	URL         string   `json:"url,omitempty"`
	InitScripts []string `json:"initScripts,omitempty"`
}

// Options configures a Host. The zero value is usable: input/output default
// to os.Stdin/os.Stdout, which is how the Kotlin host launches the core.
type Options struct {
	Logger      *slog.Logger
	InitScripts []string
	IPCPolicy   *ipc.IPCPolicy
	// OnLifecycle receives "pause", "resume" and "destroy" from the host
	// Activity. "destroy" also ends Run.
	OnLifecycle func(event string)
	Input       io.Reader
	Output      io.Writer
}

// Option configures a Host created via NewHost.
type Option func(*Options)

// WithLogger sets the structured logger. Logs must go to stderr (or a file):
// stdout is the wire protocol.
func WithLogger(l *slog.Logger) Option {
	return func(o *Options) {
		if l != nil {
			o.Logger = l
		}
	}
}

// WithInitScript appends a JS snippet the host evaluates at page start,
// after the bridge script.
func WithInitScript(js string) Option {
	return func(o *Options) {
		if js != "" {
			o.InitScripts = append(o.InitScripts, js)
		}
	}
}

// WithIPCPolicy configures per-window/per-origin IPC capabilities.
func WithIPCPolicy(policy *ipc.IPCPolicy) Option {
	return func(o *Options) { o.IPCPolicy = policy.Clone() }
}

// WithLifecycleHandler registers the Activity lifecycle callback.
func WithLifecycleHandler(fn func(event string)) Option {
	return func(o *Options) { o.OnLifecycle = fn }
}

// WithIO overrides the wire streams. Intended for tests; production uses
// stdin/stdout.
func WithIO(in io.Reader, out io.Writer) Option {
	return func(o *Options) {
		o.Input = in
		o.Output = out
	}
}

// Host is the Android core.App: an ipc.Router plus the NDJSON serve loop.
// It is platform-neutral Go (no build tag) so the protocol is host-testable;
// app_android.go adds the GOOS=android entry point.
type Host struct {
	opts   Options
	router *ipc.Router
	logger *slog.Logger

	mu     sync.Mutex // guards cfg, window, write side of the wire
	cfg    core.Config
	window *window

	quitOnce sync.Once
	quitCh   chan struct{}
	inflight sync.WaitGroup // invokes currently being handled
}

var _ core.App = (*Host)(nil)

// NewHost constructs a Host. Bind commands, then call Run.
func NewHost(opts ...Option) *Host {
	var o Options
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	logger := o.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	router := ipc.NewRouter()
	if o.IPCPolicy != nil {
		router.SetPolicy(o.IPCPolicy)
	}
	return &Host{
		opts:   o,
		router: router,
		logger: logger,
		quitCh: make(chan struct{}),
	}
}

// Router exposes the underlying IPC router for plugin registration.
func (h *Host) Router() *ipc.Router { return h.router }

// Configure stores the app config. The Kotlin host owns the actual window,
// so only the first configured window's label/title are used (see
// CreateWindow).
func (h *Host) Configure(cfg core.Config) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cfg = cfg
	return nil
}

// Bind registers an invoke command handler.
func (h *Host) Bind(command string, handler core.InvokeHandler) {
	h.router.Bind(command, handler)
}

// BindStruct reflects exported methods on receiver into invoke commands,
// exactly as on desktop.
func (h *Host) BindStruct(receiver any) error {
	return h.router.BindStruct(receiver)
}

// Emit dispatches an event to frontend listeners.
func (h *Host) Emit(event string, payload any) error {
	js, err := ipc.FormatEmitJS(event, payload)
	if err != nil {
		return err
	}
	return h.send(outbound{Type: "eval", JS: js})
}

// CreateWindow returns the single Android window. Android has one Activity
// and one WebView in this scaffold: a second window with a different label
// is an error rather than a silent no-op.
func (h *Host) CreateWindow(opts core.WindowOptions) (core.Window, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	label := opts.Label
	if label == "" {
		label = "main"
	}
	if h.window != nil {
		if h.window.id == label {
			return h.window, nil
		}
		return nil, fmt.Errorf("android: multiple windows not supported yet (have %q, asked %q)", h.window.id, label)
	}
	w := &window{host: h, id: label}
	h.window = w
	if opts.Title != "" {
		_ = h.sendLocked(outbound{Type: "window", Action: "setTitle", Title: opts.Title})
	}
	return w, nil
}

// Quit ends Run. The host Activity is expected to finish itself; Quit only
// stops the core's serve loop.
func (h *Host) Quit() {
	h.quitOnce.Do(func() { close(h.quitCh) })
}

// Run serves the wire protocol until stdin closes, the host sends
// lifecycle/destroy, or Quit is called. It first sends the ready message
// carrying the bridge + user init scripts, so the host can delay loading
// the frontend until injection is possible.
func (h *Host) Run() error {
	in := h.opts.Input
	if in == nil {
		in = os.Stdin
	}
	scripts := make([]string, 0, len(h.opts.InitScripts)+1)
	scripts = append(scripts, ipc.BridgeScript())
	scripts = append(scripts, h.opts.InitScripts...)
	if err := h.send(outbound{Type: "ready", InitScripts: scripts}); err != nil {
		return fmt.Errorf("android: sending ready: %w", err)
	}

	lines := make(chan []byte)
	readErr := make(chan error, 1)
	go func() {
		reader := bufio.NewReaderSize(in, 64*1024)
		for {
			line, err := reader.ReadBytes('\n')
			if len(line) > 0 {
				lines <- line
			}
			if err != nil {
				readErr <- err
				return
			}
		}
	}()

	for {
		select {
		case <-h.quitCh:
			h.drainInflight()
			return nil
		case err := <-readErr:
			if errors.Is(err, io.EOF) {
				h.drainInflight()
				return nil
			}
			return fmt.Errorf("android: reading host input: %w", err)
		case line := <-lines:
			if h.dispatch(line) {
				h.drainInflight()
				return nil // lifecycle/destroy
			}
		}
	}
}

// drainInflight gives in-flight invoke handlers a bounded chance to write
// their replies before Run returns and the process exits. Without it, an
// EOF or destroy racing a just-dispatched invoke would silently drop the
// reply.
func (h *Host) drainInflight() {
	done := make(chan struct{})
	go func() {
		h.inflight.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		h.logger.Warn("android: exiting with invoke handlers still in flight")
	}
}

// dispatch handles one inbound line. It reports whether Run should return.
// Invokes run on their own goroutine so a slow handler cannot block
// lifecycle events or other invokes; replies are serialized by send.
func (h *Host) dispatch(line []byte) (stop bool) {
	line = []byte(strings.TrimSpace(string(line)))
	if len(line) == 0 {
		return false
	}
	var msg inbound
	if err := json.Unmarshal(line, &msg); err != nil {
		h.logger.Warn("android: undecodable host message", "err", err)
		return false
	}
	switch msg.Type {
	case "invoke":
		payload := append(json.RawMessage(nil), msg.Payload...)
		h.inflight.Add(1)
		go func() {
			defer h.inflight.Done()
			h.handleInvoke(payload)
		}()
	case "lifecycle":
		if h.opts.OnLifecycle != nil {
			h.opts.OnLifecycle(msg.Event)
		}
		return msg.Event == "destroy"
	case "ping":
		_ = h.send(outbound{Type: "pong"})
	default:
		h.logger.Warn("android: unknown host message type", "type", msg.Type)
	}
	return false
}

func (h *Host) handleInvoke(payload json.RawMessage) {
	ctx := ipc.WithOrigin(context.Background(), Origin)
	ctx = ipc.WithPageURL(ctx, Origin+"/")
	resp := h.router.HandleRaw(ctx, payload)
	js, err := ipc.FormatResolveJS(resp)
	if err != nil {
		h.logger.Error("android: formatting resolve JS", "err", err)
		return
	}
	if err := h.send(outbound{Type: "eval", JS: js}); err != nil {
		h.logger.Error("android: sending resolve JS", "err", err)
	}
}

func (h *Host) send(msg outbound) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sendLocked(msg)
}

// sendLocked writes one NDJSON line. Callers must hold h.mu; the mutex also
// keeps concurrent invoke replies from interleaving on the wire.
func (h *Host) sendLocked(msg outbound) error {
	out := h.opts.Output
	if out == nil {
		out = os.Stdout
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = out.Write(data)
	return err
}

// window is the single core.Window backed by the host Activity's WebView.
type window struct {
	host *Host
	id   string
}

var _ core.Window = (*window)(nil)

func (w *window) ID() string { return w.id }

// SetTitle asks the host to set the Activity title.
func (w *window) SetTitle(title string) {
	_ = w.host.send(outbound{Type: "window", Action: "setTitle", Title: title})
}

// SetSize is a no-op: the WebView fills the Activity. Logged so callers
// porting desktop code notice instead of assuming it worked.
func (w *window) SetSize(width, height int) {
	w.host.logger.Debug("android: SetSize ignored (WebView fills the Activity)", "width", width, "height", height)
}

// Eval evaluates JS in the WebView via the host.
func (w *window) Eval(js string) error {
	return w.host.send(outbound{Type: "eval", JS: js})
}

// LoadURL asks the host to navigate the WebView.
func (w *window) LoadURL(url string) error {
	return w.host.send(outbound{Type: "window", Action: "loadUrl", URL: url})
}

// Close asks the host to finish the Activity.
func (w *window) Close() error {
	return w.host.send(outbound{Type: "window", Action: "close"})
}
