package plugin

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// DialogPluginName is the identifier of the built-in dialog plugin.
	DialogPluginName = "dialog"
	// CmdDialogOpen is the IPC command name for opening a file/directory picker.
	CmdDialogOpen = "plugin:dialog|open"
	// CmdDialogSave is the IPC command name for opening a save-file dialog.
	CmdDialogSave = "plugin:dialog|save"
	// CmdDialogAsk is the IPC command name for presenting a native OK/Cancel confirmation alert.
	CmdDialogAsk = "plugin:dialog|ask"
	// CmdDialogConfirm aliases CmdDialogAsk for Tauri dialog compatibility.
	CmdDialogConfirm = "plugin:dialog|confirm"
	// CmdDialogMessage is the IPC command name for presenting a native informational/alert message.
	CmdDialogMessage = "plugin:dialog|message"
)

// FileFilter describes an allowed file extension group in a native file dialog.
type FileFilter struct {
	Name       string   `json:"name"`
	Extensions []string `json:"extensions"`
}

// OpenDialogOptions configures plugin:dialog|open, matching @gouri-apps/tauri-compat.
type OpenDialogOptions struct {
	Title                string       `json:"title,omitempty"`
	DefaultPath          string       `json:"defaultPath,omitempty"`
	Directory            bool         `json:"directory,omitempty"`
	Multiple             bool         `json:"multiple,omitempty"`
	Recursive            bool         `json:"recursive,omitempty"`
	CanCreateDirectories *bool        `json:"canCreateDirectories,omitempty"`
	Filters              []FileFilter `json:"filters,omitempty"`
}

// SaveDialogOptions configures plugin:dialog|save, matching @gouri-apps/tauri-compat.
type SaveDialogOptions struct {
	Title                string       `json:"title,omitempty"`
	DefaultPath          string       `json:"defaultPath,omitempty"`
	CanCreateDirectories *bool        `json:"canCreateDirectories,omitempty"`
	Filters              []FileFilter `json:"filters,omitempty"`
}

// AskDialogOptions configures plugin:dialog|ask and plugin:dialog|confirm.
type AskDialogOptions struct {
	Message     string `json:"message"`
	Title       string `json:"title,omitempty"`
	Kind        string `json:"kind,omitempty"`
	OKLabel     string `json:"okLabel,omitempty"`
	CancelLabel string `json:"cancelLabel,omitempty"`
}

// MessageDialogOptions configures plugin:dialog|message.
type MessageDialogOptions struct {
	Message string          `json:"message"`
	Title   string          `json:"title,omitempty"`
	Kind    string          `json:"kind,omitempty"`
	OKLabel string          `json:"okLabel,omitempty"`
	Buttons json.RawMessage `json:"buttons,omitempty"`
}

// ResolveButtons returns the ordered button labels requested by MessageDialogOptions.
func (o MessageDialogOptions) ResolveButtons() []string {
	trimmed := bytes.TrimSpace(o.Buttons)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if trimmed[0] == '"' {
			var preset string
			if json.Unmarshal(trimmed, &preset) == nil {
				switch preset {
				case "Ok":
					return []string{"Ok"}
				case "OkCancel":
					return []string{"Ok", "Cancel"}
				case "YesNo":
					return []string{"Yes", "No"}
				case "YesNoCancel":
					return []string{"Yes", "No", "Cancel"}
				}
			}
		} else if trimmed[0] == '{' {
			// What @tauri-apps/plugin-dialog makes of custom labels.
			var custom struct {
				One   *string  `json:"OkCustom"`
				Two   []string `json:"OkCancelCustom"`
				Three []string `json:"YesNoCancelCustom"`
			}
			if json.Unmarshal(trimmed, &custom) == nil {
				switch {
				case custom.One != nil:
					return []string{*custom.One}
				case len(custom.Two) == 2:
					return custom.Two
				case len(custom.Three) == 3:
					return custom.Three
				}
			}
			var obj struct {
				OK     string `json:"ok"`
				Yes    string `json:"yes"`
				No     string `json:"no"`
				Cancel string `json:"cancel"`
			}
			if json.Unmarshal(trimmed, &obj) == nil {
				var out []string
				if obj.OK != "" {
					out = append(out, obj.OK)
				}
				if obj.Yes != "" {
					out = append(out, obj.Yes)
				}
				if obj.No != "" {
					out = append(out, obj.No)
				}
				if obj.Cancel != "" {
					out = append(out, obj.Cancel)
				}
				if len(out) > 0 {
					return out
				}
			}
		}
	}
	if o.OKLabel != "" {
		return []string{o.OKLabel}
	}
	return []string{"Ok"}
}

// ButtonsDialogBackend is an optional extension of AlertDialogBackend that returns the clicked button label.
type ButtonsDialogBackend interface {
	MessageWithButtons(ctx context.Context, opts MessageDialogOptions) (string, error)
}

// DialogBackend abstracts OS-native open/save dialog presentation for testing and platform isolation.
type DialogBackend interface {
	Open(ctx context.Context, opts OpenDialogOptions) (paths []string, ok bool, err error)
	Save(ctx context.Context, opts SaveDialogOptions) (path string, ok bool, err error)
}

// AlertDialogBackend is an optional extension of DialogBackend for native ask/confirm/message alerts.
type AlertDialogBackend interface {
	Ask(ctx context.Context, opts AskDialogOptions) (bool, error)
	Message(ctx context.Context, opts MessageDialogOptions) error
}

// DialogOption configures a DialogPlugin instance.
type DialogOption func(*DialogPlugin)

// WithDialogPluginBackend sets a custom DialogBackend on a DialogPlugin.
func WithDialogPluginBackend(backend DialogBackend) DialogOption {
	return func(p *DialogPlugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// DialogPlugin exposes native open and save file dialogs over Gouri IPC.
type DialogPlugin struct {
	backend DialogBackend
}

// NewDialogPlugin creates a DialogPlugin using the platform native backend by default.
func NewDialogPlugin(opts ...DialogOption) *DialogPlugin {
	p := &DialogPlugin{
		backend: newDefaultDialogBackend(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("dialog").
func (p *DialogPlugin) Name() string {
	return DialogPluginName
}

// Register binds plugin:dialog|open and plugin:dialog|save onto app.
func (p *DialogPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds plugin:dialog|open and plugin:dialog|save onto r.
func (p *DialogPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *DialogPlugin) registerOn(b CommandBinder) error {
	if p.backend == nil {
		return codedErr(ErrCodeInternal, "dialog backend is nil")
	}
	b.Bind(CmdDialogOpen, p.handleOpen)
	b.Bind(CmdDialogSave, p.handleSave)
	b.Bind(CmdDialogAsk, p.handleAsk)
	b.Bind(CmdDialogConfirm, p.handleAsk)
	b.Bind(CmdDialogMessage, p.handleMessage)
	return nil
}

func (p *DialogPlugin) handleOpen(ctx context.Context, payload json.RawMessage) (any, error) {
	var opts OpenDialogOptions
	if err := unmarshalOptionalJSON(payload, &opts); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "dialog open options: %v", err)
	}

	paths, ok, err := p.backend.Open(ctx, opts)
	if err != nil {
		return nil, err
	}
	if !ok || len(paths) == 0 {
		return nil, nil
	}
	if opts.Multiple {
		return paths, nil
	}
	return paths[0], nil
}

func (p *DialogPlugin) handleSave(ctx context.Context, payload json.RawMessage) (any, error) {
	var opts SaveDialogOptions
	if err := unmarshalOptionalJSON(payload, &opts); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "dialog save options: %v", err)
	}

	path, ok, err := p.backend.Save(ctx, opts)
	if err != nil {
		return nil, err
	}
	if !ok || path == "" {
		return nil, nil
	}
	return path, nil
}

func (p *DialogPlugin) handleAsk(ctx context.Context, payload json.RawMessage) (any, error) {
	var opts AskDialogOptions
	if err := decodeAlertPayload(payload, &opts, func(s string) { opts.Message = s }); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "dialog ask options: %v", err)
	}
	ab, ok := p.backend.(AlertDialogBackend)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "dialog backend does not support ask/confirm alerts")
	}
	return ab.Ask(ctx, opts)
}

func (p *DialogPlugin) handleMessage(ctx context.Context, payload json.RawMessage) (any, error) {
	var opts MessageDialogOptions
	if err := decodeAlertPayload(payload, &opts, func(s string) { opts.Message = s }); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "dialog message options: %v", err)
	}
	hasButtons := len(bytes.TrimSpace(opts.Buttons)) > 0 && !bytes.Equal(bytes.TrimSpace(opts.Buttons), []byte("null"))
	if hasButtons {
		if bb, ok := p.backend.(ButtonsDialogBackend); ok {
			return bb.MessageWithButtons(ctx, opts)
		}
	}
	ab, ok := p.backend.(AlertDialogBackend)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "dialog backend does not support message alerts")
	}
	if err := ab.Message(ctx, opts); err != nil {
		return nil, err
	}
	if hasButtons {
		buttons := opts.ResolveButtons()
		if len(buttons) > 0 {
			return buttons[0], nil
		}
		return "Ok", nil
	}
	return nil, nil
}

func decodeAlertPayload(payload json.RawMessage, dst any, setMessage func(string)) error {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var msg string
		if err := json.Unmarshal(trimmed, &msg); err != nil {
			return err
		}
		setMessage(msg)
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}

func unmarshalOptionalJSON(payload json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}
