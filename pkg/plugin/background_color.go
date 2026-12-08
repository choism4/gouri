package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// Background colour commands of Tauri's window and webview plugins.
const (
	CmdWindowSetBackgroundColor  = "plugin:window|set_background_color"
	CmdWebviewSetBackgroundColor = "plugin:webview|set_webview_background_color"
)

// WindowBackgroundController is an optional extension that sets a window's
// background colour (RGBA). set is false to restore the default.
type WindowBackgroundController interface {
	SetWindowBackgroundColor(label string, rgba [4]uint8, set bool) error
}

// WebviewBackgroundController is an optional extension that sets the colour
// a webview draws behind its page (RGBA).
type WebviewBackgroundController interface {
	SetWebviewBackgroundColor(label string, rgba [4]uint8) error
}

// ParseTauriColor decodes Tauri's Color: "#rgb", "#rrggbb" or "#rrggbbaa"
// (the "#" optional), [r, g, b], [r, g, b, a] or {red, green, blue, alpha?}.
// null reports set == false.
func ParseTauriColor(raw json.RawMessage) (rgba [4]uint8, set bool, err error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return rgba, false, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		rgba, err = parseHexColor(s)
		return rgba, err == nil, err
	}
	var arr []uint8
	if json.Unmarshal(raw, &arr) == nil {
		switch len(arr) {
		case 3:
			return [4]uint8{arr[0], arr[1], arr[2], 255}, true, nil
		case 4:
			return [4]uint8{arr[0], arr[1], arr[2], arr[3]}, true, nil
		}
		return rgba, false, fmt.Errorf("color array needs 3 or 4 values, got %d", len(arr))
	}
	var obj struct {
		Red, Green, Blue *uint8
		Alpha            *uint8
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&obj) == nil && obj.Red != nil && obj.Green != nil && obj.Blue != nil {
		a := uint8(255)
		if obj.Alpha != nil {
			a = *obj.Alpha
		}
		return [4]uint8{*obj.Red, *obj.Green, *obj.Blue, a}, true, nil
	}
	return rgba, false, fmt.Errorf("color must be a hex string, [r, g, b(, a)] with 0-255 values, or {red, green, blue, alpha?}: %s", raw)
}

func parseHexColor(s string) ([4]uint8, error) {
	hex := strings.TrimPrefix(strings.TrimSpace(s), "#")
	switch len(hex) {
	case 3:
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]}) + "ff"
	case 6:
		hex += "ff"
	case 8:
	default:
		return [4]uint8{}, fmt.Errorf("invalid hex color %q: length must be 3, 6 or 8", s)
	}
	var out [4]uint8
	for i := range out {
		v, err := strconv.ParseUint(hex[2*i:2*i+2], 16, 8)
		if err != nil {
			return [4]uint8{}, fmt.Errorf("invalid hex color %q: only hexadecimal digits are allowed", s)
		}
		out[i] = uint8(v)
	}
	return out, nil
}

type colorArgs struct {
	Label string          `json:"label"`
	Value json.RawMessage `json:"value"`
}

func (p *WindowPlugin) registerBackgroundColorCommands(b CommandBinder) {
	b.Bind(CmdWindowSetBackgroundColor, p.handleSetBackgroundColor)
	b.Bind(CmdWebviewSetBackgroundColor, p.handleSetWebviewBackgroundColor)
}

func (p *WindowPlugin) decodeColorArgs(ctx context.Context, op string, payload json.RawMessage) (string, [4]uint8, bool, error) {
	var args colorArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return "", [4]uint8{}, false, codedErrf(ErrCodeInvalidArgs, "%s options: %v", op, err)
	}
	rgba, set, err := ParseTauriColor(args.Value)
	if err != nil {
		return "", rgba, false, codedErrf(ErrCodeInvalidArgs, "%s: %v", op, err)
	}
	return backgroundLabel(ctx, args.Label), rgba, set, nil
}

// backgroundLabel defaults an empty label to the calling window, then main.
func backgroundLabel(ctx context.Context, label string) string {
	if label = strings.TrimSpace(label); label != "" {
		return label
	}
	if label = strings.TrimSpace(ipc.WindowLabelFromContext(ctx)); label != "" {
		return label
	}
	return core.DefaultWindowLabel
}

// backgroundErr maps a backend error: platform gaps are ERR_UNSUPPORTED, a
// missing window ERR_NOT_FOUND, anything else ERR_INTERNAL.
func (p *WindowPlugin) backgroundErr(op, label string, err error) error {
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		return codedErrf(ErrCodeUnsupported, "%s %q: %v", op, label, err)
	case !p.controller.WindowExists(label):
		return codedErrf(ErrCodeNotFound, "%s %q: %v", op, label, err)
	default:
		return codedErrf(ErrCodeInternal, "%s %q: %v", op, label, err)
	}
}

// handleSetBackgroundColor is Window.setBackgroundColor: {label, value:
// Color | null}; null restores the default background.
func (p *WindowPlugin) handleSetBackgroundColor(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "set_background_color"
	label, rgba, set, err := p.decodeColorArgs(ctx, "window "+op, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowBackgroundController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	if err := ctrl.SetWindowBackgroundColor(label, rgba, set); err != nil {
		return nil, p.backgroundErr(op, label, err)
	}
	return nil, nil
}

// handleSetWebviewBackgroundColor is Webview.setBackgroundColor: null is
// white, as tauri-runtime-wry applies it.
func (p *WindowPlugin) handleSetWebviewBackgroundColor(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "set_webview_background_color"
	label, rgba, set, err := p.decodeColorArgs(ctx, "webview "+op, payload)
	if err != nil {
		return nil, err
	}
	if !set {
		rgba = [4]uint8{255, 255, 255, 255}
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WebviewBackgroundController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	if err := ctrl.SetWebviewBackgroundColor(label, rgba); err != nil {
		return nil, p.backgroundErr(op, label, err)
	}
	return nil, nil
}
