package plugin

import (
	"context"
	"encoding/json"
	"strings"
)

// Cursor commands of Tauri's window plugin.
const (
	CmdWindowSetCursorGrab     = "plugin:window|set_cursor_grab"
	CmdWindowSetCursorVisible  = "plugin:window|set_cursor_visible"
	CmdWindowSetCursorIcon     = "plugin:window|set_cursor_icon"
	CmdWindowSetCursorPosition = "plugin:window|set_cursor_position"
)

// CursorIcons lists Tauri's CursorIcon values, as @tauri-apps/api sends them.
var CursorIcons = []string{
	"default", "crosshair", "hand", "arrow", "move", "text", "wait", "help", "progress",
	"notAllowed", "contextMenu", "cell", "verticalText", "alias", "copy", "noDrop",
	"grab", "grabbing", "allScroll", "zoomIn", "zoomOut",
	"eResize", "nResize", "neResize", "nwResize", "sResize", "seResize", "swResize", "wResize",
	"ewResize", "nsResize", "neswResize", "nwseResize", "colResize", "rowResize",
}

// WindowCursorController is an optional extension for the cursor setters of
// Tauri's Window. Icons are CursorIcon names from CursorIcons. Cursor
// positions are physical pixels relative to the window's inner (client)
// top-left corner, as tao takes them.
type WindowCursorController interface {
	SetCursorGrab(label string, grab bool) error
	SetCursorVisible(label string, visible bool) error
	SetCursorIcon(label, icon string) error
	SetCursorPosition(label string, x, y int) error
}

func (p *WindowPlugin) registerCursorCommands(b CommandBinder) {
	b.Bind(CmdWindowSetCursorGrab, p.cursorBoolSetter("set_cursor_grab", WindowCursorController.SetCursorGrab))
	b.Bind(CmdWindowSetCursorVisible, p.cursorBoolSetter("set_cursor_visible", WindowCursorController.SetCursorVisible))
	b.Bind(CmdWindowSetCursorIcon, p.handleSetCursorIcon)
	b.Bind(CmdWindowSetCursorPosition, p.handleSetCursorPosition)
}

func (p *WindowPlugin) requireCursorController(op string) (WindowCursorController, error) {
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowCursorController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	return ctrl, nil
}

func (p *WindowPlugin) cursorBoolSetter(op string, set func(WindowCursorController, string, bool) error) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, payload json.RawMessage) (any, error) {
		var args windowFlagArgs
		if err := unmarshalOptionalJSON(payload, &args); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "window %s options: %v", op, err)
		}
		if args.Value == nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "window %s requires boolean \"value\"", op)
		}
		ctrl, err := p.requireCursorController(op)
		if err != nil {
			return nil, err
		}
		label := strings.TrimSpace(args.Label)
		if label == "" {
			label = callerWindowLabel(ctx)
		}
		if err := set(ctrl, label, *args.Value); err != nil {
			return nil, p.windowFlagErr(op, label, err)
		}
		return nil, nil
	}
}

func (p *WindowPlugin) handleSetCursorIcon(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "set_cursor_icon"
	var args struct {
		Label string  `json:"label"`
		Value *string `json:"value"`
	}
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s options: %v", op, err)
	}
	if args.Value == nil || !isCursorIcon(*args.Value) {
		got := "missing"
		if args.Value != nil {
			got = *args.Value
		}
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s: %q is not a CursorIcon", op, got)
	}
	ctrl, err := p.requireCursorController(op)
	if err != nil {
		return nil, err
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := ctrl.SetCursorIcon(label, *args.Value); err != nil {
		return nil, p.windowFlagErr(op, label, err)
	}
	return nil, nil
}

func isCursorIcon(name string) bool {
	for _, icon := range CursorIcons {
		if icon == name {
			return true
		}
	}
	return false
}

// handleSetCursorPosition is Window.setCursorPosition: {label, value:
// Position}, relative to the window's client area.
func (p *WindowPlugin) handleSetCursorPosition(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "set_cursor_position"
	var args windowDPIArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s options: %v", op, err)
	}
	pos, ok, err := args.pair(true)
	if err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s: %v", op, err)
	}
	if !ok {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s requires a position \"value\"", op)
	}
	ctrl, err := p.requireCursorController(op)
	if err != nil {
		return nil, err
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	x, y, err := p.toPhysical(op, label, pos)
	if err != nil {
		return nil, err
	}
	if err := ctrl.SetCursorPosition(label, x, y); err != nil {
		return nil, p.windowFlagErr(op, label, err)
	}
	return nil, nil
}
