package plugin

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// ClipboardPluginName is the identifier of the built-in clipboard plugin.
	ClipboardPluginName = "clipboard"
	// CmdClipboardWriteText is the IPC command name for writing UTF-8 text to the clipboard.
	CmdClipboardWriteText = "plugin:clipboard|writeText"
	// CmdClipboardReadText is the IPC command name for reading UTF-8 text from the clipboard.
	CmdClipboardReadText = "plugin:clipboard|readText"
	// CmdClipboardWriteHTML is the IPC command name for writing HTML (and optional fallback text) to the clipboard.
	CmdClipboardWriteHTML = "plugin:clipboard|writeHtml"
	// CmdClipboardClear empties the clipboard (upstream clear).
	CmdClipboardClear = "plugin:clipboard-manager|clear"
	// CmdClipboardWriteSecret writes text marked as a secret, which clipboard
	// managers and history keep out of their records (upstream write_secret).
	CmdClipboardWriteSecret = "plugin:clipboard-manager|write_secret"
)

// ClipboardClearBackend is an optional extension of ClipboardBackend that
// empties the clipboard.
type ClipboardClearBackend interface {
	Clear(ctx context.Context) error
}

// ClipboardSecretBackend is an optional extension of ClipboardBackend that
// writes text excluded from clipboard history and monitoring, as arboard's
// exclude_from_history (macOS, Linux) and exclude_from_monitoring (Windows).
type ClipboardSecretBackend interface {
	WriteSecret(ctx context.Context, text string) error
}

// ClipboardContentNotAvailableMessage is the error text tauri-plugin-clipboard-manager
// surfaces (from arboard's ContentNotAvailable) when the clipboard holds no text.
const ClipboardContentNotAvailableMessage = "The clipboard contents were not available in the requested format or the clipboard is empty."

// errClipboardContentNotAvailable is returned by ReadText when the clipboard holds no
// text, so the JS readText() promise rejects as it does in Tauri instead of resolving "".
func errClipboardContentNotAvailable() error {
	return codedErr(ErrCodeNotFound, ClipboardContentNotAvailableMessage)
}

// ClipboardHTMLBackend is an optional extension of ClipboardBackend for writing HTML pasteboard data.
type ClipboardHTMLBackend interface {
	WriteHTML(ctx context.Context, html, altText string) error
}

// ClipboardBackend abstracts system pasteboard text operations.
type ClipboardBackend interface {
	WriteText(ctx context.Context, text string) error
	ReadText(ctx context.Context) (string, error)
}

// ClipboardOption configures a ClipboardPlugin instance.
type ClipboardOption func(*ClipboardPlugin)

// WithClipboardPluginBackend sets a custom ClipboardBackend on a ClipboardPlugin.
func WithClipboardPluginBackend(backend ClipboardBackend) ClipboardOption {
	return func(p *ClipboardPlugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// ClipboardPlugin exposes native clipboard read/write commands over Gouri IPC.
type ClipboardPlugin struct {
	backend ClipboardBackend
}

// NewClipboardPlugin creates a ClipboardPlugin using the platform native backend by default.
func NewClipboardPlugin(opts ...ClipboardOption) *ClipboardPlugin {
	p := &ClipboardPlugin{
		backend: newDefaultClipboardBackend(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("clipboard").
func (p *ClipboardPlugin) Name() string {
	return ClipboardPluginName
}

// Register binds plugin:clipboard|writeText and plugin:clipboard|readText onto app.
func (p *ClipboardPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds plugin:clipboard|writeText and plugin:clipboard|readText onto r.
func (p *ClipboardPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *ClipboardPlugin) registerOn(b CommandBinder) error {
	b = portcommand.Plugin{To: b}
	if p.backend == nil {
		return codedErr(ErrCodeInternal, "clipboard backend is nil")
	}
	b.Bind(CmdClipboardWriteText, p.handleWriteText)
	b.Bind("plugin:clipboard-manager|write_text", p.handleWriteText)
	b.Bind(CmdClipboardReadText, p.handleReadText)
	b.Bind("plugin:clipboard-manager|read_text", p.handleReadText)
	b.Bind(CmdClipboardWriteHTML, p.handleWriteHTML)
	b.Bind("plugin:clipboard|write_html", p.handleWriteHTML)
	b.Bind("plugin:clipboard-manager|write_html", p.handleWriteHTML)
	b.Bind(CmdClipboardClear, p.handleClear)
	b.Bind(CmdClipboardWriteSecret, p.handleWriteSecret)
	return nil
}

func (p *ClipboardPlugin) handleClear(ctx context.Context, _ json.RawMessage) (any, error) {
	cb, ok := p.backend.(ClipboardClearBackend)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "clipboard clear is not supported by this backend")
	}
	return nil, cb.Clear(ctx)
}

func (p *ClipboardPlugin) handleWriteSecret(ctx context.Context, payload json.RawMessage) (any, error) {
	text, err := decodeWriteTextPayload(payload)
	if err != nil {
		return nil, err
	}
	sb, ok := p.backend.(ClipboardSecretBackend)
	if !ok {
		// Writing it as plain text would let clipboard history keep it.
		return nil, codedErr(ErrCodeUnsupported, "clipboard writeSecret is not supported by this backend")
	}
	return nil, sb.WriteSecret(ctx, text)
}

type writeTextArgs struct {
	Text *string `json:"text"`
}

func (p *ClipboardPlugin) handleWriteText(ctx context.Context, payload json.RawMessage) (any, error) {
	text, err := decodeWriteTextPayload(payload)
	if err != nil {
		return nil, err
	}
	if err := p.backend.WriteText(ctx, text); err != nil {
		return nil, err
	}
	return nil, nil
}

func (p *ClipboardPlugin) handleReadText(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "clipboard readText options: %v", err)
		}
	}
	return p.backend.ReadText(ctx)
}

type writeHTMLArgs struct {
	HTML    *string `json:"html"`
	AltText string  `json:"altText,omitempty"`
}

func (p *ClipboardPlugin) handleWriteHTML(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "clipboard writeHtml requires html")
	}
	var args writeHTMLArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "clipboard writeHtml payload: %v", err)
	}
	if args.HTML == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "clipboard writeHtml requires \"html\" field")
	}
	if hb, ok := p.backend.(ClipboardHTMLBackend); ok {
		if err := hb.WriteHTML(ctx, *args.HTML, args.AltText); err != nil {
			return nil, err
		}
		return nil, nil
	}
	fallback := args.AltText
	if fallback == "" {
		fallback = *args.HTML
	}
	if err := p.backend.WriteText(ctx, fallback); err != nil {
		return nil, err
	}
	return nil, nil
}

func decodeWriteTextPayload(payload json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", codedErr(ErrCodeInvalidArgs, "clipboard writeText requires text")
	}

	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return "", codedErrf(ErrCodeInvalidArgs, "clipboard writeText string: %v", err)
		}
		return s, nil
	}

	var args writeTextArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return "", codedErrf(ErrCodeInvalidArgs, "clipboard writeText payload: %v", err)
	}
	if args.Text == nil {
		return "", codedErr(ErrCodeInvalidArgs, "clipboard writeText requires \"text\" field")
	}
	return *args.Text, nil
}
