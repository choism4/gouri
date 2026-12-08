package plugin

import (
	"context"
	"encoding/json"
	"strings"
)

// CmdWindowRequestUserAttention is Window.requestUserAttention.
const CmdWindowRequestUserAttention = "plugin:window|request_user_attention"

// User attention kinds passed to WindowAttentionController. An empty kind
// cancels a pending request, as Tauri does for a null request type.
const (
	UserAttentionCritical      = "critical"
	UserAttentionInformational = "informational"
)

// WindowAttentionController is an optional extension that asks the desktop to
// draw the user's attention to a window (dock bounce, taskbar flash or urgency
// hint). Kinds are plain strings so runtimes need not import this package.
type WindowAttentionController interface {
	RequestWindowAttention(label, kind string) error
}

type windowAttentionArgs struct {
	Label string `json:"label"`
	Value *struct {
		Type string `json:"type"`
	} `json:"value"`
}

func (p *WindowPlugin) registerAttentionCommands(b CommandBinder) {
	b.Bind(CmdWindowRequestUserAttention, p.handleRequestUserAttention)
}

// handleRequestUserAttention takes {label, value: {type: "Critical" |
// "Informational"} | null}, as @tauri-apps/api serialises it.
func (p *WindowPlugin) handleRequestUserAttention(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "request_user_attention"
	var args windowAttentionArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s options: %v", op, err)
	}
	kind := ""
	if args.Value != nil {
		switch args.Value.Type {
		case "Critical":
			kind = UserAttentionCritical
		case "Informational":
			kind = UserAttentionInformational
		default:
			return nil, codedErrf(ErrCodeInvalidArgs, "window %s: unknown attention type %q (want \"Critical\" or \"Informational\")", op, args.Value.Type)
		}
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowAttentionController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := ctrl.RequestWindowAttention(label, kind); err != nil {
		return nil, p.windowFlagErr(op, label, err)
	}
	return nil, nil
}
