package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// Window flag names passed to WindowFlagsController. Each names a boolean
// window property read by an is_* command or written by a set_* command.
// They are plain strings so runtimes implement the interface without
// importing this package.
const (
	WindowFlagResizable   = "resizable"
	WindowFlagDecorated   = "decorated"
	WindowFlagAlwaysOnTop = "alwaysOnTop"
	WindowFlagMaximizable = "maximizable"
	WindowFlagMinimizable = "minimizable"
	WindowFlagClosable    = "closable"

	WindowFlagEnabled                = "enabled"
	WindowFlagFocusable              = "focusable"
	WindowFlagAlwaysOnBottom         = "alwaysOnBottom"
	WindowFlagIgnoreCursorEvents     = "ignoreCursorEvents"
	WindowFlagContentProtected       = "contentProtected"
	WindowFlagSkipTaskbar            = "skipTaskbar"
	WindowFlagVisibleOnAllWorkspaces = "visibleOnAllWorkspaces"
)

// Window flag commands, matching Tauri's window plugin.
const (
	CmdWindowIsResizable    = "plugin:window|is_resizable"
	CmdWindowIsDecorated    = "plugin:window|is_decorated"
	CmdWindowIsAlwaysOnTop  = "plugin:window|is_always_on_top"
	CmdWindowIsMaximizable  = "plugin:window|is_maximizable"
	CmdWindowIsMinimizable  = "plugin:window|is_minimizable"
	CmdWindowIsClosable     = "plugin:window|is_closable"
	CmdWindowSetMaximizable = "plugin:window|set_maximizable"
	CmdWindowSetMinimizable = "plugin:window|set_minimizable"
	CmdWindowSetClosable    = "plugin:window|set_closable"

	CmdWindowIsEnabled                 = "plugin:window|is_enabled"
	CmdWindowSetEnabled                = "plugin:window|set_enabled"
	CmdWindowSetFocusable              = "plugin:window|set_focusable"
	CmdWindowSetAlwaysOnBottom         = "plugin:window|set_always_on_bottom"
	CmdWindowSetIgnoreCursorEvents     = "plugin:window|set_ignore_cursor_events"
	CmdWindowSetContentProtected       = "plugin:window|set_content_protected"
	CmdWindowSetSkipTaskbar            = "plugin:window|set_skip_taskbar"
	CmdWindowSetVisibleOnAllWorkspaces = "plugin:window|set_visible_on_all_workspaces"
)

// WindowFlagsController is an optional extension that reads and writes
// boolean window flags. A backend returns an error wrapping
// errors.ErrUnsupported when the platform has no way to apply a flag; the
// plugin reports that as ERR_UNSUPPORTED instead of pretending it worked.
type WindowFlagsController interface {
	WindowFlag(label string, flag string) (bool, error)
	SetWindowFlag(label string, flag string, value bool) error
}

var windowFlagGetters = []struct {
	cmd  string
	op   string
	flag string
}{
	{CmdWindowIsResizable, "is_resizable", WindowFlagResizable},
	{CmdWindowIsDecorated, "is_decorated", WindowFlagDecorated},
	{CmdWindowIsAlwaysOnTop, "is_always_on_top", WindowFlagAlwaysOnTop},
	{CmdWindowIsMaximizable, "is_maximizable", WindowFlagMaximizable},
	{CmdWindowIsMinimizable, "is_minimizable", WindowFlagMinimizable},
	{CmdWindowIsClosable, "is_closable", WindowFlagClosable},
	{CmdWindowIsEnabled, "is_enabled", WindowFlagEnabled},
}

var windowFlagSetters = []struct {
	cmd  string
	op   string
	flag string
}{
	{CmdWindowSetMaximizable, "set_maximizable", WindowFlagMaximizable},
	{CmdWindowSetMinimizable, "set_minimizable", WindowFlagMinimizable},
	{CmdWindowSetClosable, "set_closable", WindowFlagClosable},
	{CmdWindowSetEnabled, "set_enabled", WindowFlagEnabled},
	{CmdWindowSetFocusable, "set_focusable", WindowFlagFocusable},
	{CmdWindowSetAlwaysOnBottom, "set_always_on_bottom", WindowFlagAlwaysOnBottom},
	{CmdWindowSetIgnoreCursorEvents, "set_ignore_cursor_events", WindowFlagIgnoreCursorEvents},
	{CmdWindowSetContentProtected, "set_content_protected", WindowFlagContentProtected},
	{CmdWindowSetSkipTaskbar, "set_skip_taskbar", WindowFlagSkipTaskbar},
	{CmdWindowSetVisibleOnAllWorkspaces, "set_visible_on_all_workspaces", WindowFlagVisibleOnAllWorkspaces},
}

func (p *WindowPlugin) registerFlagCommands(b CommandBinder) {
	for _, g := range windowFlagGetters {
		b.Bind(g.cmd, p.flagGetter(g.op, g.flag))
	}
	for _, s := range windowFlagSetters {
		b.Bind(s.cmd, p.flagSetter(s.op, s.flag))
	}
}

func (p *WindowPlugin) requireFlagsController(op string) (WindowFlagsController, error) {
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowFlagsController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	return ctrl, nil
}

// windowFlagErr maps a backend error: platform gaps are ERR_UNSUPPORTED, a
// missing window is ERR_NOT_FOUND, anything else is ERR_INTERNAL.
func (p *WindowPlugin) windowFlagErr(op, label string, err error) error {
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		return codedErrf(ErrCodeUnsupported, "window %s %q: %v", op, label, err)
	case !p.controller.WindowExists(label):
		return codedErrf(ErrCodeNotFound, "window %s %q: %v", op, label, err)
	default:
		return codedErrf(ErrCodeInternal, "window %s %q: %v", op, label, err)
	}
}

func (p *WindowPlugin) flagGetter(op string, flag string) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, payload json.RawMessage) (any, error) {
		label, err := decodeWindowLabel(ctx, payload)
		if err != nil {
			return nil, err
		}
		ctrl, err := p.requireFlagsController(op)
		if err != nil {
			return nil, err
		}
		v, err := ctrl.WindowFlag(label, flag)
		if err != nil {
			return nil, p.windowFlagErr(op, label, err)
		}
		return v, nil
	}
}

type windowFlagArgs struct {
	Label string `json:"label"`
	Value *bool  `json:"value"`
}

func (p *WindowPlugin) flagSetter(op string, flag string) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, payload json.RawMessage) (any, error) {
		var args windowFlagArgs
		if err := unmarshalOptionalJSON(payload, &args); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "window %s options: %v", op, err)
		}
		if args.Value == nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "window %s requires boolean \"value\"", op)
		}
		ctrl, err := p.requireFlagsController(op)
		if err != nil {
			return nil, err
		}
		label := strings.TrimSpace(args.Label)
		if label == "" {
			label = callerWindowLabel(ctx)
		}
		if err := ctrl.SetWindowFlag(label, flag, *args.Value); err != nil {
			return nil, p.windowFlagErr(op, label, err)
		}
		return nil, nil
	}
}
