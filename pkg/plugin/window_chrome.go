package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// CmdWindowSetShadow is Window.setShadow: {label, value: bool}.
	CmdWindowSetShadow = "plugin:window|set_shadow"
	// CmdWindowSetTitleBarStyle is Window.setTitleBarStyle: {label, value}.
	CmdWindowSetTitleBarStyle = "plugin:window|set_title_bar_style"
	// CmdWindowSetSimpleFullscreen is Window.setSimpleFullscreen: {label, value: bool}.
	CmdWindowSetSimpleFullscreen = "plugin:window|set_simple_fullscreen"
)

// WindowShadowController sets the native window shadow (Window.setShadow).
type WindowShadowController interface {
	SetWindowShadow(label string, enable bool) error
}

// WindowTitleBarStyleController sets the title bar style
// (Window.setTitleBarStyle): "visible", "transparent" or "overlay".
type WindowTitleBarStyleController interface {
	SetWindowTitleBarStyle(label, style string) error
}

// WindowSimpleFullscreenController toggles simple fullscreen
// (Window.setSimpleFullscreen); outside macOS it is regular fullscreen.
type WindowSimpleFullscreenController interface {
	SetWindowSimpleFullscreen(label string, enable bool) error
}

// TitleBarStyle normalises a Tauri TitleBarStyle the way tauri-utils
// deserialises it: case-insensitive, and anything unknown is "visible".
func TitleBarStyle(raw string) string {
	switch strings.ToLower(raw) {
	case "transparent":
		return "transparent"
	case "overlay":
		return "overlay"
	default:
		return "visible"
	}
}

func (p *WindowPlugin) registerChromeCommands(b CommandBinder) {
	b.Bind(CmdWindowSetShadow, p.handleSetShadow)
	b.Bind(CmdWindowSetTitleBarStyle, p.handleSetTitleBarStyle)
	b.Bind(CmdWindowSetSimpleFullscreen, p.handleSetSimpleFullscreen)
}

type windowChromeBoolArgs struct {
	Label string `json:"label"`
	Value *bool  `json:"value"`
}

type windowChromeStringArgs struct {
	Label string  `json:"label"`
	Value *string `json:"value"`
}

// chromeLabel is the target window: the label argument, else the calling
// window, else the default window.
func chromeLabel(ctx context.Context, label string) string {
	if label = strings.TrimSpace(label); label != "" {
		return label
	}
	if label = strings.TrimSpace(ipc.WindowLabelFromContext(ctx)); label != "" {
		return label
	}
	return core.DefaultWindowLabel
}

// chromeErr maps a backend error: platform gaps are ERR_UNSUPPORTED, a
// missing window ERR_NOT_FOUND, anything else ERR_INTERNAL.
func (p *WindowPlugin) chromeErr(op, label string, err error) error {
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		return codedErrf(ErrCodeUnsupported, "%s %q: %v", op, label, err)
	case !p.controller.WindowExists(label):
		return codedErrf(ErrCodeNotFound, "%s %q: %v", op, label, err)
	default:
		return codedErrf(ErrCodeInternal, "%s %q: %v", op, label, err)
	}
}

func (p *WindowPlugin) decodeChromeBool(ctx context.Context, op string, payload json.RawMessage) (string, bool, error) {
	var args windowChromeBoolArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return "", false, codedErrf(ErrCodeInvalidArgs, "window %s options: %v", op, err)
	}
	if args.Value == nil {
		return "", false, codedErrf(ErrCodeInvalidArgs, "window %s requires a boolean \"value\"", op)
	}
	if p.controller == nil {
		return "", false, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	return chromeLabel(ctx, args.Label), *args.Value, nil
}

func (p *WindowPlugin) handleSetShadow(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "set_shadow"
	label, enable, err := p.decodeChromeBool(ctx, op, payload)
	if err != nil {
		return nil, err
	}
	ctrl, ok := p.controller.(WindowShadowController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	if err := ctrl.SetWindowShadow(label, enable); err != nil {
		return nil, p.chromeErr(op, label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleSetSimpleFullscreen(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "set_simple_fullscreen"
	label, enable, err := p.decodeChromeBool(ctx, op, payload)
	if err != nil {
		return nil, err
	}
	ctrl, ok := p.controller.(WindowSimpleFullscreenController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	if err := ctrl.SetWindowSimpleFullscreen(label, enable); err != nil {
		return nil, p.chromeErr(op, label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleSetTitleBarStyle(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "set_title_bar_style"
	var args windowChromeStringArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s options: %v", op, err)
	}
	if args.Value == nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s requires a string \"value\"", op)
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowTitleBarStyleController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	label := chromeLabel(ctx, args.Label)
	if err := ctrl.SetWindowTitleBarStyle(label, TitleBarStyle(*args.Value)); err != nil {
		return nil, p.chromeErr(op, label, err)
	}
	return nil, nil
}
