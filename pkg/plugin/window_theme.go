package plugin

import (
	"context"
	"encoding/json"
)

// CmdWindowTheme is Window.theme.
const CmdWindowTheme = "plugin:window|theme"

// WindowThemeGetter is an optional extension that reports a window's
// effective theme, "light" or "dark": the one set_theme chose, else the
// system's, as tao's Window::theme.
type WindowThemeGetter interface {
	WindowTheme(label string) (string, error)
}

func (p *WindowPlugin) registerThemeCommands(b CommandBinder) {
	b.Bind(CmdWindowTheme, p.handleTheme)
}

func (p *WindowPlugin) handleTheme(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "theme"
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowThemeGetter)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	theme, err := ctrl.WindowTheme(label)
	if err != nil {
		return nil, p.windowFlagErr(op, label, err)
	}
	if theme != "light" && theme != "dark" {
		return nil, codedErrf(ErrCodeInternal, "window theme %q: backend reported %q", label, theme)
	}
	return theme, nil
}
